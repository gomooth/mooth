package genrepo

import (
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// freshMigrate 照 newmod migrate.go.tmpl 渲染产物形态（注释 model import +
// tables 锚 + 空 map）——gen-repo 登记的主旅程起点。
const freshMigrate = `package order

import (
	"context"
	"fmt"

	"server-api/internal/database"
	"server-api/internal/global"
	"server-api/internal/registry"
	"server-api/modules/order/internal/dao"
	// "server-api/modules/order/internal/model" // NOTE: 登记首个表后解开此 import
)

// registerMigration 登记模块迁移：表所有权归模块（spec §9.9 分布式迁移），
// 操作模型即 DDL 权威；迁移禁建外键，索引一律 gorm 自动命名。
func registerMigration() {
	registry.RegisterMigration(migrate)
}

// migrate AutoMigrate 本模块全部表（幂等）。
func migrate(ctx context.Context) error {
	db, err := global.Database().Get(dao.DBName())
	if err != nil {
		return fmt.Errorf("order migrate: get db failed: %w", err)
	}

	tables := map[any]string{
		// NOTE: 新表在此登记（模型声明在 internal/model 后追加）
	}
	for table, comment := range tables {
		if err := database.AutoMigrateWithComment(db, table, comment); err != nil {
			return fmt.Errorf("order migrate %T failed: %w", table, err)
		}
	}
	return nil
}
`

const usersSQL = `
CREATE TABLE ` + "`users`" + ` (
  ` + "`id`" + ` bigint unsigned NOT NULL AUTO_INCREMENT,
  ` + "`nickname`" + ` varchar(64) NOT NULL DEFAULT '' COMMENT '昵称',
  ` + "`user_id`" + ` bigint unsigned NOT NULL DEFAULT '0' COMMENT '所属用户',
  PRIMARY KEY (` + "`id`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户表';
`

func setupMigrateProject(t *testing.T, migrateContent string) string {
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
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if migrateContent != "" {
		if err := os.WriteFile(filepath.Join(root, "modules", "order", "migrate.go"), []byte(migrateContent), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		// ensureModule 已按产物形态写入；用例显式要求无 migrate.go 时移除
		if err := os.Remove(filepath.Join(root, "modules", "order", "migrate.go")); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func genRepo(overwrite bool) error {
	return GenerateRepositoryMultiDB(MultiDBGeneratorConfig{
		SQLContent:     usersSQL,
		SelectedDB:     "platform",
		SelectedTables: []string{"users"},
		Module:         "order",
		Overwrite:      overwrite,
	})
}

// TestRegisterMigrations gen-repo 后迁移自动登记（A3）——model import 解注释、
// tables 锚前追加模型行、锚保留（后续表继续登记）、产物 gofmt 规范形态。
func TestRegisterMigrations(t *testing.T) {
	root := setupMigrateProject(t, freshMigrate)
	if err := genRepo(false); err != nil {
		t.Fatalf("GenerateRepositoryMultiDB 失败: %v", err)
	}

	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "migrate.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)

	// model import 解开（裸行、无 // 前缀、无尾注）
	if !strings.Contains(s, "\n\t\"server-api/modules/order/internal/model\"\n") {
		t.Errorf("model import 应解开为裸行:\n%s", s)
	}
	if strings.Contains(s, "// \"server-api/modules/order/internal/model\"") {
		t.Errorf("model import 注释行应已解开:\n%s", s)
	}
	// tables 登记
	if !strings.Contains(s, "&model.User{}: \"用户表\",") {
		t.Errorf("tables 应登记 &model.User{}（表注释来自 DDL COMMENT）:\n%s", s)
	}
	// 锚保留（后续表继续登记）
	if !strings.Contains(s, "// NOTE: 新表在此登记") {
		t.Errorf("tables 锚应保留:\n%s", s)
	}
	// gofmt 规范形态
	formatted, err := format.Source(src)
	if err != nil {
		t.Fatalf("migrate.go 语法破坏: %v", err)
	}
	if string(formatted) != s {
		t.Errorf("migrate.go 应为 gofmt 规范形态:\n%s", s)
	}
}

// TestRegisterMigrationsIdempotent --overwrite 二跑：同 StructName 跳过，字节不变。
func TestRegisterMigrationsIdempotent(t *testing.T) {
	root := setupMigrateProject(t, freshMigrate)
	if err := genRepo(false); err != nil {
		t.Fatalf("一跑失败: %v", err)
	}
	path := filepath.Join(root, "modules", "order", "migrate.go")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := genRepo(true); err != nil {
		t.Fatalf("二跑失败: %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("重跑后 migrate.go 应字节不变（幂等）:\n一跑:\n%s\n二跑:\n%s", first, second)
	}
}

// TestRegisterMigrationsMissingAnchor 锚缺失：报错给出应插入的行文本（复制即用）。
func TestRegisterMigrationsMissingAnchor(t *testing.T) {
	noAnchor := strings.Replace(freshMigrate,
		"		// NOTE: 新表在此登记（模型声明在 internal/model 后追加）\n", "", 1)
	if noAnchor == freshMigrate {
		t.Fatal("fixture 锚替换失败（测试自身缺陷）")
	}
	setupMigrateProject(t, noAnchor)
	err := genRepo(false)
	if err == nil {
		t.Fatal("锚缺失应报错")
	}
	if !strings.Contains(err.Error(), "手工登记") || !strings.Contains(err.Error(), "&model.User{}") {
		t.Errorf("错误应含手工登记指引与应插入行文本: %v", err)
	}
}

// TestRegisterMigrationsNoMigrateFile 模块无 migrate.go（非 new-module 产物）：报错指路。
func TestRegisterMigrationsNoMigrateFile(t *testing.T) {
	setupMigrateProject(t, "")
	err := genRepo(false)
	if err == nil {
		t.Fatal("模块无 migrate.go 应报错")
	}
	if !strings.Contains(err.Error(), "migrate.go") {
		t.Errorf("错误应指路 migrate.go: %v", err)
	}
}

// TestRegisterMigrationsImportOnly 半手工状态（终审 Minor 4）：tables 已手工登记、
// model import 仍注释——gen-repo 只解开 import，不插入空块、不打印「0 表」。
func TestRegisterMigrationsImportOnly(t *testing.T) {
	half := strings.Replace(freshMigrate,
		"		// NOTE: 新表在此登记（模型声明在 internal/model 后追加）\n",
		"		&model.User{}: \"用户表\",\n", 1)
	if half == freshMigrate {
		t.Fatal("fixture 锚替换失败（测试自身缺陷）")
	}
	root := setupMigrateProject(t, half)
	if err := genRepo(false); err != nil {
		t.Fatalf("半手工状态应正常完成: %v", err)
	}

	src, err := os.ReadFile(filepath.Join(root, "modules", "order", "migrate.go"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(src)

	// 期望 = 原 half 仅解开 import 注释行，其余零变化（无空块/空行引入）
	want := strings.Replace(half,
		"	// \"server-api/modules/order/internal/model\" // NOTE: 登记首个表后解开此 import",
		"	\"server-api/modules/order/internal/model\"", 1)
	if got != want {
		t.Errorf("仅解开 import 路径，不得引入其他变化:\nwant:\n%s\ngot:\n%s", want, got)
	}
}
