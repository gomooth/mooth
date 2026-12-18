package newmod

import (
	"os"
	"path/filepath"
	"regexp"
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
// 不报模型缺失文案，走完余下守卫落到成功路径（首条双轨改造）。
func TestAddMigrationModelOptional(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("不提供 --model 应走完余下守卫成功，实际: %v", err)
	}
	if res.Name != "0001_demo_add_status_index" || res.BaselineNotice {
		t.Errorf("结果不符: %+v", res)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "for _, m := range []registry.Migration{") {
		t.Errorf("无 --model 应完成双轨改造:\n%s", data)
	}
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

	// 带旗标放行模板守卫（余下守卫全过后落到成功路径——首条双轨改造）
	root, modulesDir := newAddMigrationBase(t)
	if err := os.Rename(root, filepath.Join(modulesDir, "audit")); err != nil {
		t.Fatal(err)
	}
	migratePath := filepath.Join(modulesDir, "audit", "migrate.go")
	res, err := AddMigration(AddMigrationOptions{Module: "audit", Name: "add_status_index", AllowTemplateModule: true, ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("带旗标应放行成功，实际: %v", err)
	}
	if res.Name != "0001_audit_add_status_index" {
		t.Errorf("登记名不符: %+v", res)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "for _, m := range []registry.Migration{") {
		t.Errorf("带旗标应完成双轨改造:\n%s", data)
	}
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

// goldenAddMigrationDir add-migration 定稿快照根（先例：goldenAddJobDir）。
var goldenAddMigrationDir = filepath.Join("..", "..", "testdata", "golden", "addmigration")

// assertMigrationGolden 单文件对拍（落点仅 migrate.go 一个文件——模块树其余为
// 渲染基座，render_test 已覆盖）：MOOTH_UPDATE_GOLDEN=1 时先拷贝产物到 golden
// 路径再对拍（重生成 golden 用）。
func assertMigrationGolden(t *testing.T, caseName, migratePath string) {
	t.Helper()
	goldenPath := filepath.Join(goldenAddMigrationDir, caseName, "migrate.go")
	if os.Getenv("MOOTH_UPDATE_GOLDEN") == "1" {
		data, err := os.ReadFile(migratePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("读 golden %s 失败: %v", goldenPath, err)
	}
	got, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("产物与 golden 不一致:\n--- golden ---\n%s\n--- 产物 ---\n%s", want, got)
	}
}

// TestAddMigrationFirstConvertsToTwoTrack 首条迁移双轨改造：基线闭包保留 +
// 具名切片循环（登记项与 NOTE 追加锚）+ Up 骨架文件尾追加；log/slog 与
// gorm.io/gorm 补齐（插在 model 注释行之前，importfmt 归段后注释行仍夹在
// registry 与 dao 之间、std 段含 log/slog、三方段只有 gorm.io/gorm）。
func TestAddMigrationFirstConvertsToTwoTrack(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Checksum: "20260102", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	if res.Name != "0001_demo_add_status_index" || res.Seq != 1 || res.UpFunc != "migrateAddStatusIndex" || res.BaselineNotice {
		t.Errorf("结果不符: %+v", res)
	}
	if res.MigratePath != "modules/demo/migrate.go" {
		t.Errorf("落点应项目根相对 modules/demo/migrate.go，实际: %s", res.MigratePath)
	}

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, want := range []string{
		"registry.RegisterMigration(migrate)",
		"for _, m := range []registry.Migration{",
		`Name:      "0001_demo_add_status_index",`,
		"Up:        migrateAddStatusIndex,",
		"DBConnect: dao.DBName,",
		`Checksum:  "20260102",`,
		"// NOTE: 新迁移在此登记（新表/索引一律追加新编号，不回填既有迁移）",
		`slog.Warn("demo migration registration failed", "migration", m.Name, "err", err)`,
		`"log/slog"`,
		`"gorm.io/gorm"`,
		"func migrateAddStatusIndex(_ context.Context, db *gorm.DB) error {",
		"// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）",
		"return nil",
		// 基线闭包不得丢失
		"func migrate(ctx context.Context) error {",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("migrate.go 应含 %q:\n%s", want, src)
		}
	}
	// 几何：NOTE 行紧贴登记项收尾（块尾无空行）
	if strings.Index(src, "\t\t},\n\t\t// NOTE: 新迁移在此登记") < 0 {
		t.Errorf("NOTE 行应紧贴登记项收尾:\n%s", src)
	}
	// import 顺序：log/slog 与 registry 在 model 注释行之前、dao 在其后
	modelComment := strings.Index(src, `// "server-api/modules/demo/internal/model"`)
	if modelComment < 0 {
		t.Fatalf("model 注释行应保留:\n%s", src)
	}
	if slogIdx := strings.Index(src, `"log/slog"`); slogIdx < 0 || slogIdx > modelComment {
		t.Errorf("log/slog 应在 model 注释行之前（slog=%d 注释=%d）:\n%s", slogIdx, modelComment, src)
	}
	if regIdx := strings.Index(src, `"server-api/internal/registry"`); regIdx < 0 || regIdx > modelComment {
		t.Errorf("registry 应在 model 注释行之前（registry=%d 注释=%d）:\n%s", regIdx, modelComment, src)
	}
	if daoIdx := strings.Index(src, `"server-api/modules/demo/internal/dao"`); daoIdx < 0 || daoIdx < modelComment {
		t.Errorf("dao 应在 model 注释行之后（dao=%d 注释=%d）:\n%s", daoIdx, modelComment, src)
	}
}

// TestAddMigrationChecksumDefaultsToToday Checksum 缺省取当日日期（YYYYMMDD）。
func TestAddMigrationChecksumDefaultsToToday(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	if res.Name != "0001_demo_add_status_index" {
		t.Errorf("登记名不符: %+v", res)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`Checksum:\s+"\d{8}",`).Match(data) {
		t.Errorf("缺省 Checksum 应为当日八位日期:\n%s", data)
	}
}

// TestAddMigrationRequiresNewModuleForm migrate.go 缺基线登记行
// registry.RegisterMigration(migrate)（非 new-module 产物形态）拒绝并指路
// 版本化迁移规则；零写盘。
func TestAddMigrationRequiresNewModuleForm(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	// 删基线登记行（构造旧形态/手写 migrate.go）
	trimmed := strings.Replace(string(before), "\tregistry.RegisterMigration(migrate)\n", "", 1)
	if trimmed == string(before) {
		t.Fatal("基线登记行删除失败（基座形态已变化?）")
	}
	if err := os.WriteFile(migratePath, []byte(trimmed), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "registry.RegisterMigration(migrate)") || !strings.Contains(err.Error(), "versioned-migrations.md") {
		t.Errorf("缺基线登记行应拒绝并指路规则文档，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, []byte(trimmed))
}

// TestAddMigrationFirstGolden 首条迁移定稿快照（Checksum 钉死保证可复现）。
func TestAddMigrationFirstGolden(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Checksum: "20260102", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	assertMigrationGolden(t, "first", migratePath)
}
