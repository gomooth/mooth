package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newAddMigrationBase add-migration 测试基座：user 面单 demo 树（完整 V4 形态，
// 含 migrate.go）+ 项目根 registry.go（含 RegisterMigrationVersioned 登记位——
// 能力探针通过形态）。返回模块根与 modules 目录。
func newAddMigrationBase(t *testing.T) (root, modulesDir string) {
	t.Helper()
	modulesDir = filepath.Join(t.TempDir(), "modules")
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: modulesDir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}
	regDir := filepath.Join(filepath.Dir(modulesDir), "internal", "registry")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	registrySrc := "package registry\n\n" +
		"type Migration struct{ Name string }\n\n" +
		"func RegisterMigrationVersioned(m Migration) error { return nil }\n"
	if err := os.WriteFile(filepath.Join(regDir, "registry.go"), []byte(registrySrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(modulesDir, "demo"), modulesDir
}

// writeOldRegistry 项目根 registry.go 换成无 RegisterMigrationVersioned 的旧版
// 形态（能力探针拒绝形态）。
func writeOldRegistry(t *testing.T, modulesDir string) {
	t.Helper()
	regPath := filepath.Join(filepath.Dir(modulesDir), "internal", "registry", "registry.go")
	if err := os.WriteFile(regPath, []byte("package registry\n\ntype Migration struct{ Name string }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// declareModel 在 demo 模块模型包声明结构体（file 传 *_test.go 可构造
// 「仅测试文件声明」的拒绝形态）。
func declareModel(t *testing.T, modulesDir, structName, file string) {
	t.Helper()
	path := filepath.Join(modulesDir, "demo", "internal", "model", file)
	src := "package model\n\ntype " + structName + " struct { ID uint `gorm:\"primaryKey\"` }\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// appendMigrateLine 向 migrate.go 追加内容（构造已登记/已声明的文本形态，
// 只供扫描、不参与编译）。
func appendMigrateLine(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// assertMigrateUnchanged 拒绝路径零写盘：migrate.go 字节不变。
func assertMigrateUnchanged(t *testing.T, path string, before []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 migrate.go 失败: %v", err)
	}
	if string(before) != string(after) {
		t.Errorf("拒绝路径不得改写 migrate.go")
	}
}

// TestAddMigrationRejectsInvalidName 迁移说明段格式非法（空、大写、数字开头、
// 连字符、连续下划线）报错——首守卫，先于任何模块探测。
func TestAddMigrationRejectsInvalidName(t *testing.T) {
	for _, name := range []string{"", "Add", "1abc", "add-status", "add__x"} {
		_, err := AddMigration(AddMigrationOptions{Module: "demo", Name: name, Model: "Probe", ModulesDir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "非法") {
			t.Errorf("迁移名 %q 应报非法，实际: %v", name, err)
		}
	}
}

// TestAddMigrationRequiresModuleWithMigrateFile 模块目录不存在与 migrate.go
// 缺失（非 new-module 产物）分别点名拒绝。
func TestAddMigrationRequiresModuleWithMigrateFile(t *testing.T) {
	_, modulesDir := newAddMigrationBase(t)

	_, err := AddMigration(AddMigrationOptions{Module: "ghost", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "不存在于") {
		t.Errorf("模块不存在应报不存在于，实际: %v", err)
	}

	if err := os.Remove(filepath.Join(modulesDir, "demo", "migrate.go")); err != nil {
		t.Fatal(err)
	}
	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "缺少 migrate.go") {
		t.Errorf("缺 migrate.go 应点名拒绝，实际: %v", err)
	}
}

// TestAddMigrationRequiresModelStruct --model 须为 internal/model 已声明结构体：
// 模型包空拒绝；仅 *_test.go 声明同样拒绝（非测试文件才算声明）。
func TestAddMigrationRequiresModelStruct(t *testing.T) {
	_, modulesDir := newAddMigrationBase(t)

	_, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "Probe") || !strings.Contains(err.Error(), "internal/model") {
		t.Errorf("模型包空应报错点名模型与包落点，实际: %v", err)
	}

	declareModel(t, modulesDir, "Probe", "probe_test.go")
	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "Probe") {
		t.Errorf("仅测试文件声明仍应拒绝，实际: %v", err)
	}
}

// TestAddMigrationModelOptional --model 可选：不提供时模型声明守卫放行——
// 不报模型缺失文案，走完余下守卫落到「生成尚未实现」占位。
func TestAddMigrationModelOptional(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir})
	if err == nil {
		t.Fatal("当前生成占位应返回错误（占位替换后本断言随之调整）")
	}
	if msg := err.Error(); strings.Contains(msg, "模型") || strings.Contains(msg, "internal/model") {
		t.Errorf("不提供 --model 不应触发模型声明守卫，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "生成尚未实现") {
		t.Errorf("无 --model 应走完余下守卫落生成占位，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRequiresVersionedMigrationSupport 能力探针：模板 registry 无
// RegisterMigrationVersioned 登记位时拒绝并指路 upgrade-template。
func TestAddMigrationRequiresVersionedMigrationSupport(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	writeOldRegistry(t, modulesDir)

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "RegisterMigrationVersioned") || !strings.Contains(err.Error(), "upgrade-template") {
		t.Errorf("模板无版本化迁移登记位应拒绝并指路升级，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRejectsTemplateModuleWithoutFlag 模板自带模块（account/audit/
// system）无旗标拒绝并指路 --allow-template-module；带旗标不再报模板文案。
// --model 不提供（可选，模型守卫放行），走真实调用形态。
func TestAddMigrationRejectsTemplateModuleWithoutFlag(t *testing.T) {
	for _, m := range []string{"account", "audit", "system"} {
		root, modulesDir := newAddMigrationBase(t)
		// 整树改名成模板自带模块名（完整 V4 形态，先过 EnsureV4Module 门禁）
		if err := os.Rename(root, filepath.Join(modulesDir, m)); err != nil {
			t.Fatal(err)
		}
		migratePath := filepath.Join(modulesDir, m, "migrate.go")
		before, err := os.ReadFile(migratePath)
		if err != nil {
			t.Fatal(err)
		}

		_, err = AddMigration(AddMigrationOptions{Module: m, Name: "add_status_index", ModulesDir: modulesDir})
		if err == nil || !strings.Contains(err.Error(), "模板自带模块") || !strings.Contains(err.Error(), "--allow-template-module") {
			t.Errorf("模板自带模块 %s 无旗标应拒绝，实际: %v", m, err)
		}
		assertMigrateUnchanged(t, migratePath, before)
	}

	// 带旗标放行模板守卫（余下守卫全过后落到「生成尚未实现」占位错误）
	root, modulesDir := newAddMigrationBase(t)
	if err := os.Rename(root, filepath.Join(modulesDir, "audit")); err != nil {
		t.Fatal(err)
	}
	migratePath := filepath.Join(modulesDir, "audit", "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = AddMigration(AddMigrationOptions{Module: "audit", Name: "add_status_index", AllowTemplateModule: true, ModulesDir: modulesDir})
	if err == nil || strings.Contains(err.Error(), "模板自带模块") {
		t.Errorf("带旗标不应报模板自带模块，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRejectsMarketModule 市场成品模块（.mooth-install.toml /
// .mooth-module.toml 安装标记）拒绝——迁移由市场仓维护。
func TestAddMigrationRejectsMarketModule(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	opts := AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir}
	if err := os.WriteFile(filepath.Join(root, ".mooth-install.toml"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = AddMigration(opts)
	if err == nil || !strings.Contains(err.Error(), "市场模块") {
		t.Errorf(".mooth-install.toml 标记应报市场模块，实际: %v", err)
	}

	if err := os.Remove(filepath.Join(root, ".mooth-install.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".mooth-module.toml"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = AddMigration(opts)
	if err == nil || !strings.Contains(err.Error(), "市场模块") {
		t.Errorf(".mooth-module.toml 标记应报市场模块，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRejectsDuplicateDescription 同说明已登记（任意序号）拒绝——
// forward-only 不覆盖、不续号，报错点名既有登记全名。
func TestAddMigrationRejectsDuplicateDescription(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")
	appendMigrateLine(t, migratePath, "\nvar _probe = \"0003_demo_add_status_index\"\n")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "已登记为 0003_demo_add_status_index") || !strings.Contains(err.Error(), "不续号") {
		t.Errorf("同说明已登记应拒绝并点名既有登记，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRejectsGlobalDuplicateName 登记名全局唯一：其他模块文件已含
// 同名登记即拒绝并点名冲突文件。
func TestAddMigrationRejectsGlobalDuplicateName(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	otherDir := filepath.Join(modulesDir, "other")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	otherSrc := "package other\n\n// 登记名占用示意（文本扫描用，不参与编译）\nvar _ = 0\n\nName: \"0001_demo_add_status_index\"\n"
	if err := os.WriteFile(filepath.Join(otherDir, "migrate.go"), []byte(otherSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "全局唯一") || !strings.Contains(err.Error(), "modules/other/migrate.go") {
		t.Errorf("跨模块同名登记应拒绝并点名文件，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationRejectsUpFuncCollision Up 函数名冲突（migrate<Pascal> 已在
// 模块根包声明）拒绝——换说明即换函数名。
func TestAddMigrationRejectsUpFuncCollision(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")
	appendMigrateLine(t, migratePath, "\nfunc migrateAddStatusIndex(_ context.Context, db *gorm.DB) error { return nil }\n")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Model: "Probe", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "migrateAddStatusIndex") || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("Up 函数名冲突应拒绝，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationGuardOrder 守卫顺序：能力探针先于自带模块守卫——旧模板
// registry + 模块改名 audit，报探针文案、不报模板文案（--model 不提供，
// 模型守卫放行）。
func TestAddMigrationGuardOrder(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	writeOldRegistry(t, modulesDir)
	if err := os.Rename(root, filepath.Join(modulesDir, "audit")); err != nil {
		t.Fatal(err)
	}
	migratePath := filepath.Join(modulesDir, "audit", "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "audit", Name: "add_status_index", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "RegisterMigrationVersioned") {
		t.Errorf("能力探针应先拒绝，实际: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "模板自带模块") {
		t.Errorf("探针守卫先于自带模块守卫，不应出现模板文案: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}
