package genrepo

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/genrepo/schema"
)

// updateGolden 为真时把生成结果写回快照文件（go test -args -update-golden），
// 否则逐字节比对。
var updateGolden = flag.Bool("update-golden", false, "把生成结果写回 testdata/golden 下的快照文件")

// goldenDir 生成结果快照目录（绝对路径：用例会切换工作目录）。
var goldenDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return filepath.Join(dir, "testdata", "golden")
}()

// ensureModule 预建目标模块树（I3 校验要求 modules/<m> 存在）+ migrate.go
// （A3 登记前置：new-module 产物形态含此文件）。
func ensureModule(t *testing.T, root, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "modules", name), 0o755); err != nil {
		t.Fatal(err)
	}
	migrateSrc := strings.ReplaceAll(freshMigrate, "order", name)
	if err := os.WriteFile(filepath.Join(root, "modules", name, "migrate.go"), []byte(migrateSrc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGenerateRepositoryTargetsModuleLayout repogen 五件套必须落 modules/<m>/internal/
// （model/dao/cache/attr/filter，去 p 前缀与 repository 分层）。
func TestGenerateRepositoryTargetsModuleLayout(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := `
CREATE TABLE ` + "`users`" + ` (
  ` + "`id`" + ` bigint unsigned NOT NULL AUTO_INCREMENT,
  ` + "`nickname`" + ` varchar(64) NOT NULL DEFAULT '' COMMENT '昵称',
  ` + "`role`" + ` tinyint(2) NOT NULL DEFAULT '0' COMMENT '状态: 0-正常, 1-锁定',
  ` + "`user_id`" + ` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',
  PRIMARY KEY (` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户表';
`
	config := MultiDBGeneratorConfig{
		SQLContent:     sql,
		SelectedDB:     "platform",
		SelectedTables: []string{"users"},
		Module:         "order",
	}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("GenerateRepositoryMultiDB 失败: %v", err)
	}

	// 落点断言
	for _, rel := range []string{
		filepath.Join("modules", "order", "internal", "model", "user.go"),
		filepath.Join("modules", "order", "internal", "dao", "user.go"),
		filepath.Join("modules", "order", "internal", "attr", "user.go"),
		filepath.Join("modules", "order", "internal", "filter", "user.go"),
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("repogen 应生成 %s: %v", rel, err)
		}
	}
	// 旧结构不得出现
	if _, err := os.Stat(filepath.Join(root, "repository")); err == nil {
		t.Error("旧 repository/ 目录不应出现")
	}

	// 内容锚点：包名去 p 前缀
	model, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "model", "user.go"))
	if err == nil {
		if !strings.Contains(string(model), "package model") {
			t.Errorf("model 包名应为 model（去 p 前缀）:\n%s", model)
		}
	} else {
		t.Errorf("读 model 失败: %v", err)
	}

	dao, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "dao", "user.go"))
	if err == nil {
		src := string(dao)
		if !strings.Contains(src, "package dao") {
			t.Errorf("dao 包名应为 dao:\n%s", src)
		}
		if !strings.Contains(src, `"server-api/modules/order/internal/model"`) {
			t.Errorf("dao 应 import 模块内 model:\n%s", src)
		}
	} else {
		t.Errorf("读 dao 失败: %v", err)
	}
}

// TestRepogenNoFilterTable 无过滤字段（无索引、无 xx_id）的表：
// dao 产物不得无条件写入 filter/dbquery import 与未用的 result 声明（C3）。
func TestRepogenNoFilterTable(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := "CREATE TABLE `notes` (\n  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n  `content` text COMMENT '内容',\n  PRIMARY KEY (`id`)\n) COMMENT='备注表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"notes"}, Module: "order"}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("生成失败: %v", err)
	}

	dao, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "dao", "note.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(dao)
	for _, bad := range []string{
		`"server-api/modules/order/internal/filter"`,
		`"github.com/gomooth/framework/dbquery"`,
	} {
		if strings.Contains(src, bad) {
			t.Errorf("无过滤字段的 dao 产物不应 import %s:\n%s", bad, src)
		}
	}
	if strings.Contains(src, "result :=") {
		t.Errorf("无过滤字段的 dao 产物不应声明未用的 result:\n%s", src)
	}
}

// TestRepogenModelSpecialColumnImports decimal/json 列必须带对应 import（C2）。
func TestRepogenModelSpecialColumnImports(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := "CREATE TABLE `wallets` (\n  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n  `amount` decimal(10,2) NOT NULL DEFAULT '0' COMMENT '金额',\n  `extra` json COMMENT '扩展',\n  PRIMARY KEY (`id`)\n) COMMENT='钱包表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"wallets"}, Module: "order"}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("生成失败: %v", err)
	}

	model, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "model", "wallet.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(model)
	for _, want := range []string{
		`"github.com/shopspring/decimal"`,
		`"gorm.io/datatypes"`,
		`"time"`,
		`"gorm.io/gorm"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("含特殊列的 model 产物应 import %s:\n%s", want, src)
		}
	}
}

// TestRepogenCacheUsesRealAPIs --cache 产物必须引用真实 API（C1：
// global.Cache/dbcache.ICache 不存在，须为 StringCacheManager + dbcache.New）。
func TestRepogenCacheUsesRealAPIs(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := "CREATE TABLE `tags` (\n  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n  `user_id` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',\n  `name` varchar(64) NOT NULL DEFAULT '' COMMENT '名称',\n  PRIMARY KEY (`id`),\n  KEY `idx_user_id` (`user_id`)\n) COMMENT='标签表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"tags"}, Module: "order", GenerateCache: true}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("生成失败: %v", err)
	}

	cache, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "cache", "tag.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(cache)
	for _, bad := range []string{"global.Cache()", "dbcache.ICache\b"} {
		if strings.Contains(src, bad) {
			t.Errorf("cache 产物引用不存在的 API %q:\n%s", bad, src)
		}
	}
	for _, want := range []string{"global.StringCacheManager()", "dbcache.New["} {
		if !strings.Contains(src, want) {
			t.Errorf("cache 产物应使用真实 API %q:\n%s", want, src)
		}
	}
}

// TestRepogenRequiresModule 目标模块不存在必须拒绝（I3）。
func TestRepogenRequiresModule(t *testing.T) {
	root := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	sql := "CREATE TABLE `users` (`id` bigint unsigned NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`)) COMMENT='用户表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"users"}, Module: "ghost"}
	err = GenerateRepositoryMultiDB(config)
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestGenRepoNoTablesErrors 零输入表显式报错：无 SQL 输入、SQL 无建表
// 语句、表名筛选不命中三种零产物形态都不得返回 nil——假成功会把零产物
// 包装成完成。
func TestGenRepoNoTablesErrors(t *testing.T) {
	const sql = "CREATE TABLE `users` (`id` bigint unsigned NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`)) COMMENT='用户表';"
	cases := []struct {
		name   string
		config GeneratorConfig
	}{
		{"无任何输入", GeneratorConfig{DBName: "platform", OutputDir: t.TempDir()}},
		{"SQL 无建表语句", GeneratorConfig{DBName: "platform", OutputDir: t.TempDir(), SQLContent: "-- 仅注释\n"}},
		{"表名筛选不命中", GeneratorConfig{DBName: "platform", OutputDir: t.TempDir(), SQLContent: sql, Tables: []string{"nope"}}},
	}
	for _, c := range cases {
		if err := GenerateRepository(c.config); err == nil {
			t.Errorf("%s: 无表可生成应显式报错（不得打印完成返回 nil）", c.name)
		}
	}

	// 既有报错分支口径保留：指定表名而无 SQL 仍报错指路 SQL 输入
	//（从数据库获取表结构的功能尚未实现，如实告知）
	err := GenerateRepository(GeneratorConfig{DBName: "platform", OutputDir: t.TempDir(), Tables: []string{"users"}})
	if err == nil || !strings.Contains(err.Error(), "SQL") {
		t.Errorf("指定表名而无 SQL 应报错并指路 SQL 输入: %v", err)
	}
}

// generateOne 生成一张表的产物，返回模型与 attr 文件的内容（表无枚举时
// 不生成 attr，返回空串）。
func generateOne(t *testing.T, table, sql string) (model, attr string) {
	t.Helper()
	root := t.TempDir()
	ensureModule(t, root, "order")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{table}, Module: "order"}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	internal := filepath.Join(root, "modules", "order", "internal")
	file := schema.TableNameToSingular(table) + ".go"
	modelBytes, err := os.ReadFile(filepath.Join(internal, "model", file))
	if err != nil {
		t.Fatalf("读模型文件失败: %v", err)
	}
	attrBytes, err := os.ReadFile(filepath.Join(internal, "attr", file))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("读 attr 文件失败: %v", err)
	}
	return string(modelBytes), string(attrBytes)
}

// modelFieldTags 按编译器的方式解析模型文件，返回「字段名 → gorm 标签内容」。
func modelFieldTags(t *testing.T, modelSrc string) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "model.go", modelSrc, 0)
	if err != nil {
		t.Fatalf("模型文件不是合法的 Go 源码: %v\n%s", err, modelSrc)
	}
	tags := map[string]string{}
	for _, decl := range f.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range structType.Fields.List {
				if field.Tag == nil || len(field.Names) == 0 {
					continue
				}
				value, err := strconv.Unquote(field.Tag.Value)
				if err != nil {
					t.Fatalf("字段标签不是合法的 Go 字符串: %v", err)
				}
				tags[field.Names[0].Name] = reflect.StructTag(value).Get("gorm")
			}
		}
	}
	return tags
}

// trailingComment 返回模型文件里某个字段声明行的行尾注释（没有则返回空串）。
func trailingComment(t *testing.T, modelSrc, fieldName string) string {
	t.Helper()
	for _, line := range strings.Split(modelSrc, "\n") {
		if !strings.HasPrefix(line, "\t"+fieldName+" ") {
			continue
		}
		// 行尾注释在行的最后；标签里的注释文本也可能含有 //
		if i := strings.LastIndex(line, "// "); i >= 0 {
			return strings.TrimSpace(line[i:])
		}
		return ""
	}
	t.Fatalf("模型文件里没有字段 %s:\n%s", fieldName, modelSrc)
	return ""
}

// TestGenerateRepositoryConstraints 建表语句里的长度、类型、非空、注释、索引
// 都要带进模型标签；默认值不进标签，写在行尾注释与文件头清单里。
func TestGenerateRepositoryConstraints(t *testing.T) {
	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `code` varchar(64) NOT NULL COMMENT '编码',\n" +
		"  `amount` decimal(10,2) NOT NULL DEFAULT 0 COMMENT '金额',\n" +
		"  `user_id` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',\n" +
		"  `remark` varchar(255) DEFAULT '' COMMENT '备注',\n" +
		"  `hint` varchar(255) DEFAULT '' COMMENT '提示: 甲; 他说\"好\"',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  UNIQUE KEY `uk_code` (`code`),\n" +
		"  KEY `idx_user_amount` (`user_id`, `amount`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	model, _ := generateOne(t, "wallets", sql)
	tags := modelFieldTags(t, model)

	// 长度 → size
	if tag := tags["Code"]; !strings.Contains(tag, "size:64") {
		t.Errorf("varchar(64) 的标签应含 size:64，实际 %q", tag)
	}
	if tag := tags["Remark"]; !strings.Contains(tag, "size:255") {
		t.Errorf("varchar(255) 的标签应含 size:255，实际 %q", tag)
	}
	// 非空 → not null；可空列不写
	if tag := tags["Code"]; !strings.Contains(tag, "not null") {
		t.Errorf("NOT NULL 列的标签应含 not null，实际 %q", tag)
	}
	if tag := tags["Remark"]; strings.Contains(tag, "not null") {
		t.Errorf("可空列的标签不应含 not null，实际 %q", tag)
	}
	// 注释 → comment
	if tag := tags["Amount"]; !strings.Contains(tag, `comment:金额`) {
		t.Errorf("列注释应写进标签 comment:金额，实际 %q", tag)
	}
	// 注释里的分号与双引号：标签文本按结构体标签的规则转义后，gorm 读取
	//（先按 Go 字符串字面量的规则还原）得到的是转义分号之前的原文
	if tag := tags["Hint"]; !strings.Contains(tag, `comment:提示: 甲\; 他说"好"`) {
		t.Errorf("含分号与双引号的注释应能从标签读回，实际 %q", tag)
	}
	// 单列唯一索引：模型带软删字段，生成为普通索引并说明原因
	if tag := tags["Code"]; !strings.Contains(tag, "index") {
		t.Errorf("唯一索引列的标签应含 index，实际 %q", tag)
	}
	if tag := tags["Code"]; strings.Contains(tag, "uniqueIndex") {
		t.Errorf("带软删字段的模型不应生成唯一索引，实际 %q", tag)
	}
	if !regexp.MustCompile(`(?m)^//[^\n]*唯一索引（code）[^\n]*软删`).MatchString(model) {
		t.Errorf("文件头应说明唯一索引（code）生成为普通索引的原因:\n%s", model)
	}
	// 两列组合索引：组名相同、以 idx_ 开头、由表名与列名派生
	amountIndex := regexp.MustCompile(`index:(idx_\w+)`).FindStringSubmatch(tags["Amount"])
	userIndex := regexp.MustCompile(`index:(idx_\w+)`).FindStringSubmatch(tags["UserID"])
	if amountIndex == nil || userIndex == nil {
		t.Fatalf("组合索引的两列都应带组名标签，实际 amount=%q user_id=%q", tags["Amount"], tags["UserID"])
	}
	if amountIndex[1] != userIndex[1] {
		t.Errorf("组合索引两列的组名应相同，实际 %q 与 %q", amountIndex[1], userIndex[1])
	}
	if want := "idx_wallets_user_id_amount"; amountIndex[1] != want {
		t.Errorf("组名应由表名与列名派生为 %s，实际 %s", want, amountIndex[1])
	}
	if strings.Contains(model, "idx_user_amount") {
		t.Errorf("不应沿用建表语句里的索引名:\n%s", model)
	}
	// 组合索引的列顺序（user_id, amount）与字段声明顺序不同，靠 priority 保持
	if !strings.Contains(tags["UserID"], "priority:1") || !strings.Contains(tags["Amount"], "priority:2") {
		t.Errorf("组合索引应按建表语句里的列顺序带 priority，实际 user_id=%q amount=%q", tags["UserID"], tags["Amount"])
	}
	// 默认值不进标签
	for _, name := range []string{"Code", "Amount", "UserID", "Remark", "Hint"} {
		if strings.Contains(tags[name], "default") {
			t.Errorf("默认值不应写进字段 %s 的标签，实际 %q", name, tags[name])
		}
	}
	// 默认值写在行尾注释与文件头清单里
	if got := trailingComment(t, model, "Amount"); !strings.Contains(got, "默认值: 0") {
		t.Errorf("amount 的行尾注释应写明默认值 0，实际 %q", got)
	}
	if got := trailingComment(t, model, "Remark"); !strings.Contains(got, "默认值: ''") {
		t.Errorf("remark 的行尾注释应写明默认值 ''，实际 %q", got)
	}
	if got := trailingComment(t, model, "Code"); got != "" {
		t.Errorf("没有默认值的列不应有默认值注释，实际 %q", got)
	}
	if !strings.Contains(model, "默认值") || !strings.Contains(model, "未写入") {
		t.Errorf("文件头应列出未写入标签的默认值:\n%s", model)
	}
	// DECIMAL 的精度与小数位写进 type 标签，文件头不再提示
	if tag := tags["Amount"]; !strings.Contains(tag, ";type:decimal(10,2);") {
		t.Errorf("decimal(10,2) 的标签应含 type:decimal(10,2)，实际 %q", tag)
	}
	for _, gone := range []string{"DECIMAL(10,2)", "精度"} {
		if strings.Contains(model, gone) {
			t.Errorf("DECIMAL 的精度已写入标签，文件头不应再提示，不应出现 %q:\n%s", gone, model)
		}
	}
	// 其它类型的列不写 type
	if tag := tags["Code"]; strings.Contains(tag, "type:") {
		t.Errorf("varchar(64) 的标签不应含 type，实际 %q", tag)
	}
}

// TestGenerateRepositorySoftDeleteDowngradesUnique 模型带软删字段时，建表语句
// 里的唯一索引（无论建表语句是否声明 deleted_at 列）一律生成为普通索引，
// 文件头说明原因。
func TestGenerateRepositorySoftDeleteDowngradesUnique(t *testing.T) {
	cases := []struct {
		name         string
		deletedAtRow string
	}{
		{"建表语句声明 deleted_at", "  `deleted_at` datetime DEFAULT NULL COMMENT '删除时间',\n"},
		{"建表语句未声明 deleted_at", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql := "CREATE TABLE `accounts` (\n" +
				"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
				"  `email` varchar(128) NOT NULL COMMENT '邮箱',\n" +
				"  `user_id` bigint unsigned NOT NULL COMMENT '所属用户',\n" +
				"  `site` varchar(32) NOT NULL COMMENT '站点',\n" +
				c.deletedAtRow +
				"  PRIMARY KEY (`id`),\n" +
				"  UNIQUE KEY `uk_email` (`email`),\n" +
				"  UNIQUE KEY `uk_user_site` (`user_id`, `site`)\n" +
				") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='账号表';"

			model, _ := generateOne(t, "accounts", sql)
			if !strings.Contains(model, "DeletedAt gorm.DeletedAt") {
				t.Fatalf("模型应带软删字段:\n%s", model)
			}
			tags := modelFieldTags(t, model)
			if tag := tags["Email"]; !strings.Contains(tag, ";index;") || strings.Contains(tag, "uniqueIndex") {
				t.Errorf("单列唯一索引应降为普通索引，实际 %q", tag)
			}
			for _, name := range []string{"UserID", "Site"} {
				if tag := tags[name]; !strings.Contains(tag, ";index:idx_accounts_user_id_site;") || strings.Contains(tag, "uniqueIndex") {
					t.Errorf("组合唯一索引应降为同组的普通索引，字段 %s 实际 %q", name, tag)
				}
			}
			if !strings.Contains(model, "唯一索引（email）") || !strings.Contains(model, "唯一索引（user_id, site）") {
				t.Errorf("文件头应逐个说明被降级的唯一索引:\n%s", model)
			}
			if !strings.Contains(model, "软删") {
				t.Errorf("文件头应说明降级原因:\n%s", model)
			}
		})
	}
}

// TestGenerateRepositoryFileHeadTodo 外键与 CHECK 约束没有对应的 gorm 标签，
// 文件头逐条列出定义原文；索引落在模型固定输出的列上时该列没有标签，文件头
// 提示需要补的标签；没有需要提示的事项时不出文件头说明。
func TestGenerateRepositoryFileHeadTodo(t *testing.T) {
	sql := "CREATE TABLE `orders` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `user_id` bigint unsigned NOT NULL COMMENT '所属用户',\n" +
		"  `owner_id` bigint unsigned NOT NULL COMMENT '所有者',\n" +
		"  `total` decimal(10,2) NOT NULL COMMENT '合计',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  KEY `idx_user_created` (`user_id`, `created_at`),\n" +
		"  KEY `idx_created` (`created_at`),\n" +
		"  CONSTRAINT `fk_order_owner` FOREIGN KEY (`owner_id`) REFERENCES `users` (`id`),\n" +
		"  CHECK (`total` >= 0)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单表';"

	model, _ := generateOne(t, "orders", sql)
	for _, want := range []string{
		"外键未写入模型标签，模型只保存关联列、不建外键：CONSTRAINT `fk_order_owner` FOREIGN KEY (`owner_id`) REFERENCES `users` (`id`)",
		"CHECK 约束未写入模型标签：CHECK (`total` >= 0)",
		"索引（user_id, created_at）的 created_at 是模型固定输出的列",
		"需要该索引时请给它们补上标签 index:idx_orders_user_id_created_at",
		"索引（created_at）的 created_at 是模型固定输出的列",
		"需要该索引时请给它们补上标签 index",
	} {
		if !regexp.MustCompile(`(?m)^//[^\n]*` + regexp.QuoteMeta(want)).MatchString(model) {
			t.Errorf("文件头应有注释行「%s」:\n%s", want, model)
		}
	}
	tags := modelFieldTags(t, model)
	// 组合索引里能生成字段的列照常带同组标签，组名含固定列，便于手工补齐
	if !strings.Contains(tags["UserID"], ";index:idx_orders_user_id_created_at;") {
		t.Errorf("组合索引中可生成的列应带组名标签，实际 %q", tags["UserID"])
	}
	if strings.Contains(tags["OwnerID"], "index") {
		t.Errorf("外键不应被当成索引写进标签，实际 %q", tags["OwnerID"])
	}
	if strings.Contains(tags["Total"], "index") {
		t.Errorf("没有索引的列不应带索引标签，实际 %q", tags["Total"])
	}

	plain := "CREATE TABLE `notes` (\n  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n  `content` text COMMENT '内容',\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='备注表';"
	model, _ = generateOne(t, "notes", plain)
	if strings.Contains(model, "请逐条确认") {
		t.Errorf("没有需要提示的事项时不应输出文件头说明:\n%s", model)
	}
}

// TestGenerateRepositoryKeywordPrefixedColumns 列名不带反引号、以表级定义的关键字
// 开头（unique_code、checked_at、key_name）时，这些列要出现在模型里，属性照常写进
// 标签。
func TestGenerateRepositoryKeywordPrefixedColumns(t *testing.T) {
	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  unique_code varchar(32) NOT NULL COMMENT '唯一编码',\n" +
		"  checked_at datetime NOT NULL COMMENT '核对时间',\n" +
		"  key_name varchar(32) NOT NULL COMMENT '键名',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  UNIQUE KEY `uk_unique_code` (`unique_code`),\n" +
		"  KEY `idx_key_name` (`key_name`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	model, _ := generateOne(t, "wallets", sql)
	want := map[string]string{
		"UniqueCode": "column:unique_code;size:32;not null;index;comment:唯一编码",
		"CheckedAt":  "column:checked_at;not null;comment:核对时间",
		"KeyName":    "column:key_name;size:32;not null;index;comment:键名",
	}
	tags := modelFieldTags(t, model)
	for name, tag := range want {
		if tags[name] != tag {
			t.Errorf("字段 %s 的标签应为 %s，实际 %q", name, tag, tags[name])
		}
	}
}

// TestGenerateRepositoryIndexLengthPrefix 建表语句里索引的长度前缀（如
// content(64)）写进标签的 length：整列索引与建表语句不等价，MySQL 对 TEXT 列
// 不能建整列索引。
func TestGenerateRepositoryIndexLengthPrefix(t *testing.T) {
	sql := "CREATE TABLE `articles` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `user_id` bigint unsigned NOT NULL COMMENT '所属用户',\n" +
		"  `title` varchar(200) NOT NULL COMMENT '标题',\n" +
		"  `content` text COMMENT '正文',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  KEY `idx_content` (`content`(64)),\n" +
		"  KEY `idx_title_user` (`title`(40), `user_id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='文章表';"

	model, _ := generateOne(t, "articles", sql)
	want := map[string]string{
		"Content": "column:content;index:idx_articles_content,length:64;comment:正文",
		"Title":   "column:title;size:200;not null;index:idx_articles_title_user_id,length:40,priority:1;comment:标题",
		"UserID":  "column:user_id;not null;index:idx_articles_title_user_id,priority:2;comment:所属用户",
	}
	tags := modelFieldTags(t, model)
	for name, tag := range want {
		if tags[name] != tag {
			t.Errorf("字段 %s 的标签应为 %s，实际 %q", name, tag, tags[name])
		}
	}
	if strings.Contains(tags["Content"], ";index;") {
		t.Errorf("带长度前缀的索引不应生成为整列索引，实际 %q", tags["Content"])
	}
}

// TestGenerateRepositoryDefaultNull 显式写出的 DEFAULT NULL 等于没有默认值：列的
// 行尾注释与文件头的默认值清单都不列它，有默认值的列照常列出。
func TestGenerateRepositoryDefaultNull(t *testing.T) {
	sql := "CREATE TABLE `notes` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `content` text COMMENT '内容',\n" +
		"  `remark` varchar(255) DEFAULT NULL COMMENT '备注',\n" +
		"  `state` tinyint(2) NOT NULL DEFAULT '0' COMMENT '状态',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='备注表';"

	model, _ := generateOne(t, "notes", sql)
	if got := trailingComment(t, model, "Remark"); got != "" {
		t.Errorf("DEFAULT NULL 的列不应有默认值注释，实际 %q", got)
	}
	if strings.Contains(model, "remark 默认值") {
		t.Errorf("文件头的默认值清单不应列出 DEFAULT NULL 的列:\n%s", model)
	}
	if !regexp.MustCompile(`(?m)^//[^\n]*state 默认值 '0'`).MatchString(model) {
		t.Errorf("文件头的默认值清单应列出有默认值的列:\n%s", model)
	}
	if got := trailingComment(t, model, "State"); !strings.Contains(got, "默认值: '0'") {
		t.Errorf("有默认值的列应在行尾注释里写明默认值，实际 %q", got)
	}
}

// TestGenerateRepositoryNumericColumn NUMERIC 列与 DECIMAL 列同样处理：Go 类型是
// decimal.Decimal，标签带 type:numeric(p,s)。
func TestGenerateRepositoryNumericColumn(t *testing.T) {
	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `rate` numeric(8,3) NOT NULL DEFAULT 0.000 COMMENT '汇率',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	model, _ := generateOne(t, "wallets", sql)
	if tag := modelFieldTags(t, model)["Rate"]; tag != "column:rate;type:numeric(8,3);not null;comment:汇率" {
		t.Errorf("numeric(8,3) 的标签应为 column:rate;type:numeric(8,3);not null;comment:汇率，实际 %q", tag)
	}
	if !regexp.MustCompile(`(?m)^\s+Rate\s+decimal\.Decimal\s`).MatchString(model) {
		t.Errorf("numeric 列的 Go 类型应为 decimal.Decimal:\n%s", model)
	}
}

// TestGenerateRepositoryUnexpressedColumnAttributes gorm 标签表达不了的列属性
// （字符集与排序规则、ON UPDATE、非主键列上的 AUTO_INCREMENT）在文件头逐条提示，
// 标签本身不受影响。
func TestGenerateRepositoryUnexpressedColumnAttributes(t *testing.T) {
	sql := "CREATE TABLE `accounts` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `email` varchar(190) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '邮箱',\n" +
		"  `last_login` datetime DEFAULT NULL ON UPDATE CURRENT_TIMESTAMP COMMENT '最后登录',\n" +
		"  `seq` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '序号',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  KEY `idx_email` (`email`),\n" +
		"  KEY `idx_seq` (`seq`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='账号表';"

	model, _ := generateOne(t, "accounts", sql)
	for _, want := range []string{
		"列 email 的字符集与排序规则（CHARACTER SET utf8mb4 COLLATE utf8mb4_bin）未写入模型标签：gorm 标签表达不了",
		"列 last_login 带 ON UPDATE CURRENT_TIMESTAMP，未写入模型标签：gorm 标签没有对应的建表写法，需要时可用 autoUpdateTime 标签让 gorm 在更新记录时赋值",
		"列 seq 带 AUTO_INCREMENT，未写入模型标签：模型的主键固定为 id，一张表只能有一个自增列且它必须是键",
	} {
		if !regexp.MustCompile(`(?m)^//[^\n]*` + regexp.QuoteMeta(want)).MatchString(model) {
			t.Errorf("文件头应有注释行「%s」:\n%s", want, model)
		}
	}
	want := map[string]string{
		"Email":     "column:email;size:190;not null;index;comment:邮箱",
		"LastLogin": "column:last_login;comment:最后登录",
		"Seq":       "column:seq;not null;index;comment:序号",
	}
	tags := modelFieldTags(t, model)
	for name, tag := range want {
		if tags[name] != tag {
			t.Errorf("字段 %s 的标签应为 %s，实际 %q", name, tag, tags[name])
		}
	}
}

// TestParseEnumValuesPreserveCase ENUM 的枚举值按建表语句原文生成常量，
// attr 文件为每个枚举提供 IsValid，文件头说明用法。
func TestParseEnumValuesPreserveCase(t *testing.T) {
	sql := "CREATE TABLE `menus` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `name` varchar(64) NOT NULL DEFAULT '' COMMENT '名称',\n" +
		"  `type` enum('app','h5') NOT NULL DEFAULT 'app' COMMENT '菜单类型',\n" +
		"  `state` tinyint(2) NOT NULL DEFAULT '0' COMMENT '状态: 0-禁用, 1-启用',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='菜单表';"

	_, attr := generateOne(t, "menus", sql)
	// 常量声明经 gofmt 列对齐，名称与类型之间的空格数不固定，用正则匹配
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`type MenuType string`),
		regexp.MustCompile(`MenuTypeApp\s+MenuType = "app"`),
		regexp.MustCompile(`MenuTypeH5\s+MenuType = "h5"`),
		regexp.MustCompile(`func \(t MenuType\) IsValid\(\) bool`),
		regexp.MustCompile(`func \(t MenuState\) IsValid\(\) bool`),
		// 全部枚举值放进同一个 case：空 case 体接下一个 case 的写法过不了编译
		regexp.MustCompile(`case MenuTypeApp, MenuTypeH5:`),
	} {
		if !want.MatchString(attr) {
			t.Errorf("attr 文件应含 %s:\n%s", want, attr)
		}
	}
	if strings.Contains(attr, `"APP"`) || strings.Contains(attr, `"H5"`) {
		t.Errorf("枚举常量值应保持建表语句原文的小写:\n%s", attr)
	}
	if !strings.Contains(attr, "IsValid") || !strings.Contains(attr, "Validate") {
		t.Errorf("attr 文件头应说明 IsValid 的用法:\n%s", attr)
	}
	// 文件头的用法说明与第一个枚举类型的注释之间有一个空行，两者不连成同一段注释
	if want := "即为非法。\n\n// MenuType 菜单类型\ntype MenuType string"; !strings.Contains(attr, want) {
		t.Errorf("attr 文件头与第一个枚举类型的注释之间应有一个空行:\n%s", attr)
	}

	if testing.Short() {
		t.Skip("short 模式跳过产物编译验证")
	}
	checkEnumIsValid(t, attr)
}

// checkEnumIsValid 把生成的 attr 文件放进临时模块实跑：合法取值 IsValid
// 返回真，未定义的取值返回假。
func checkEnumIsValid(t *testing.T, attr string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "attr")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":                         "module probe\n\ngo 1.21\n",
		filepath.Join("attr", "menu.go"): attr,
		filepath.Join("attr", "probe_test.go"): `package attr

import "testing"

func TestGeneratedEnumIsValid(t *testing.T) {
	for _, v := range []MenuType{"app", "h5"} {
		if !v.IsValid() {
			t.Errorf("MenuType(%q) 应为合法取值", v)
		}
	}
	if MenuType("xx").IsValid() {
		t.Error("MenuType(\"xx\") 应为非法取值")
	}
	if MenuTypeApp.String() != "app" || MenuTypeH5.String() != "h5" {
		t.Error("String 应返回建表语句里的枚举原文")
	}
	if !MenuState(0).IsValid() || !MenuState(1).IsValid() || MenuState(9).IsValid() {
		t.Error("tinyint 枚举的 IsValid 判定有误")
	}
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "./attr/")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("attr 产物的行为验证失败: %v\n%s", err, out)
	}
}

// generateCache 生成缓存文件并返回内容（表含过滤字段）。
func generateCache(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	ensureModule(t, root, "order")
	t.Chdir(root)

	sql := "CREATE TABLE `tags` (\n  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n  `user_id` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',\n  `name` varchar(64) NOT NULL DEFAULT '' COMMENT '名称',\n  PRIMARY KEY (`id`),\n  KEY `idx_user_id` (`user_id`)\n) COMMENT='标签表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"tags"}, Module: "order", GenerateCache: true}
	if err := GenerateRepositoryMultiDB(config); err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "internal", "cache", "tag.go"))
	if err != nil {
		t.Fatalf("读缓存文件失败: %v", err)
	}
	return string(src)
}

// assertGolden 生成结果与快照逐字节一致；-update-golden 时改写快照。
func assertGolden(t *testing.T, path, got string) {
	t.Helper()

	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("已更新快照 %s", path)
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读快照失败 %s: %v", path, err)
	}
	if string(want) != got {
		t.Errorf("生成结果与快照不一致: %s\n--- 快照 ---\n%s\n--- 生成 ---\n%s", path, want, got)
	}
}

// isDBCacheNew 判断被调用方是否为 dbcache.New[…]。
func isDBCacheNew(fun ast.Expr) bool {
	var x ast.Expr
	switch e := fun.(type) {
	case *ast.IndexExpr:
		x = e.X
	case *ast.IndexListExpr:
		x = e.X
	}
	sel, ok := x.(*ast.SelectorExpr)
	return ok && types.ExprString(sel.X) == "dbcache" && sel.Sel.Name == "New"
}

// TestCacheReusesCacher 生成的缓存层按（命名空间，缓存管理器）记住缓存实例：
// 缓存实例只在 cacherFor 的重建分支里构造，getCacher 取实例经 cacherFor。
func TestCacheReusesCacher(t *testing.T) {
	src := generateCache(t)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "cache.go", src, 0)
	if err != nil {
		t.Fatalf("生成的缓存文件不是合法的 Go 源码: %v\n%s", err, src)
	}

	// 逐个方法统计：构造缓存实例的调用数、其中不在任何 if 语句里的调用数、是否调用 cacherFor
	type usage struct {
		newCalls       int
		newOutOfIf     int
		callsCacherFor bool
	}
	usages := map[string]*usage{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil {
			continue
		}
		u := &usage{}
		var ifs []*ast.IfStmt
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch e := n.(type) {
			case *ast.IfStmt:
				ifs = append(ifs, e)
			case *ast.CallExpr:
				if isDBCacheNew(e.Fun) {
					u.newCalls++
					inIf := false
					for _, stmt := range ifs {
						if stmt.Pos() <= e.Pos() && e.End() <= stmt.End() {
							inIf = true
						}
					}
					if !inIf {
						u.newOutOfIf++
					}
				}
				if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "cacherFor" {
					u.callsCacherFor = true
				}
			}
			return true
		})
		usages[fn.Name.Name] = u
	}

	var problems []string
	if cacherFor, ok := usages["cacherFor"]; !ok {
		problems = append(problems, "生成的缓存文件应有 cacherFor（按命名空间与缓存管理器记住缓存实例）")
	} else {
		if cacherFor.newCalls == 0 {
			problems = append(problems, "cacherFor 应在记忆未命中时构造缓存实例")
		}
		if cacherFor.newOutOfIf > 0 {
			problems = append(problems, "cacherFor 只应在记忆未命中的分支里构造缓存实例")
		}
	}
	for name, u := range usages {
		if name != "cacherFor" && u.newCalls > 0 {
			problems = append(problems, fmt.Sprintf("%s 不应构造缓存实例（缓存实例只在 cacherFor 里构造，其余方法取记忆里的实例）", name))
		}
	}
	if getCacher, ok := usages["getCacher"]; !ok || !getCacher.callsCacherFor {
		problems = append(problems, "getCacher 应经 cacherFor 取缓存实例")
	}
	if len(problems) > 0 {
		t.Errorf("%s\n生成的缓存文件:\n%s", strings.Join(problems, "\n"), src)
	}
}

// TestGenerateRepositoryCacheGolden 缓存文件的生成结果与快照逐字节一致。
func TestGenerateRepositoryCacheGolden(t *testing.T) {
	assertGolden(t, filepath.Join(goldenDir, "cache.go"), generateCache(t))
}

// captureStdout 在 fn 执行期间捕获标准输出。
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	saved := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = saved }()
	fn()
	_ = w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestGenerateRepositoryNoDoneBanner 生成器不打印「生成完成」：完成提示归命令层，
// 在依赖补齐与收尾自检都通过之后打印一次（生成器与命令层各打印一次时，同一条
// 命令的输出里会出现两遍）。
func TestGenerateRepositoryNoDoneBanner(t *testing.T) {
	root := t.TempDir()
	ensureModule(t, root, "order")
	t.Chdir(root)

	const sql = "CREATE TABLE `users` (`id` bigint unsigned NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`)) COMMENT='用户表';"
	config := MultiDBGeneratorConfig{SQLContent: sql, SelectedDB: "platform", SelectedTables: []string{"users"}, Module: "order"}
	out := captureStdout(t, func() {
		if err := GenerateRepositoryMultiDB(config); err != nil {
			t.Errorf("GenerateRepositoryMultiDB 失败: %v", err)
		}
	})
	if got := strings.Count(out, "生成完成"); got != 0 {
		t.Errorf("生成器输出不应含「生成完成」，实际 %d 处:\n%s", got, out)
	}
}
