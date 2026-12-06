package genrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
// 语句、表名筛选不命中三种零产物形态都不得打印完成返回 nil——假成功
// 会把零产物包装成完成。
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
