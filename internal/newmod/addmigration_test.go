package newmod

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	declareModelIn(t, modulesDir, "demo", structName, file)
}

// declareModelIn 在指定模块模型包声明结构体（audit 夹具等非 demo 模块用）。
func declareModelIn(t *testing.T, modulesDir, module, structName, file string) {
	t.Helper()
	path := filepath.Join(modulesDir, module, "internal", "model", file)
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
		"// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）；",
		"// 补齐业务后删除下一行的跳过哨兵——哨兵使本条不记账、每次启动重新参与",
		"return database.ErrMigrationSkipped",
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

// TestAddMigrationSecondInsertsBeforeNoteAnchor 第二条迁移：双轨形态已在位，
// 登记项插 NOTE 锚前（紧贴锚、无空行）、Up 函数文件尾追加；不重建切片循环、
// 不重复补 import（log/slog 仍恰一处）。
func TestAddMigrationSecondInsertsBeforeNoteAnchor(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", Checksum: "20260102", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_note_col", Checksum: "20260103", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("第二条迁移失败: %v", err)
	}
	if res.Name != "0002_demo_add_note_col" || res.Seq != 2 || res.UpFunc != "migrateAddNoteCol" {
		t.Errorf("结果不符: %+v", res)
	}

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	if got := strings.Count(src, "[]registry.Migration{"); got != 1 {
		t.Errorf("切片循环应恰一处（第二条起不重建），实际 %d:\n%s", got, src)
	}
	idx0001 := strings.Index(src, `Name:      "0001_demo_add_status_index",`)
	idx0002 := strings.Index(src, `Name:      "0002_demo_add_note_col",`)
	idxNote := strings.Index(src, "// NOTE: 新迁移在此登记")
	if idx0002 <= idx0001 || idx0002 >= idxNote {
		t.Errorf("第二条登记项应在首条之后、NOTE 锚之前（0001=%d 0002=%d NOTE=%d）:\n%s", idx0001, idx0002, idxNote, src)
	}
	if strings.Index(src, "\t\t},\n\t\t// NOTE: 新迁移在此登记") < 0 {
		t.Errorf("第二条登记项应紧贴 NOTE 锚（无空行）:\n%s", src)
	}
	if got := strings.Count(src, `"log/slog"`); got != 1 {
		t.Errorf("log/slog import 应恰一处，实际 %d:\n%s", got, src)
	}
	for _, want := range []string{"Up:        migrateAddNoteCol,", "func migrateAddNoteCol("} {
		if got := strings.Count(src, want); got != 1 {
			t.Errorf("%q 应恰一处，实际 %d:\n%s", want, got, src)
		}
	}
	assertMigrationGolden(t, "second", migratePath)
}

// TestAddMigrationSecondRequiresNoteAnchor 第二条起依赖 NOTE 追加锚：锚行缺席
// （手工删改形态）拒绝并指路版本化迁移规则；零写盘。
func TestAddMigrationSecondRequiresNoteAnchor(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	noteLine := "\t\t// NOTE: 新迁移在此登记（新表/索引一律追加新编号，不回填既有迁移）\n"
	trimmed := strings.Replace(string(data), noteLine, "", 1)
	if trimmed == string(data) {
		t.Fatal("NOTE 锚行删除失败（基座形态已变化?）")
	}
	if err := os.WriteFile(migratePath, []byte(trimmed), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_note_col", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "新迁移在此登记") || !strings.Contains(err.Error(), "versioned-migrations.md") {
		t.Errorf("缺 NOTE 锚应拒绝并指路规则文档，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, []byte(trimmed))
}

// TestAddMigrationSeqContinuesFromExisting 序号续接：既有登记最大序号 +1
// （登记手改 0005 后新迁移取 0006——新表/索引一律追加新编号）。
func TestAddMigrationSeqContinuesFromExisting(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("首条迁移失败: %v", err)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	rewritten := strings.ReplaceAll(string(data), "0001_demo_add_status_index", "0005_demo_old")
	if err := os.WriteFile(migratePath, []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "next", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("序号续接失败: %v", err)
	}
	if res.Name != "0006_demo_next" {
		t.Errorf("登记名应续接既有最大序号，实际: %+v", res)
	}
}

// TestAddMigrationSeqScanQuotesModuleName 序号与判重扫描对模块名 QuoteMeta：
// 模块名含连字符不误判——手写登记名形态（引号内 NNNN_模块_说明）也算既有序号。
func TestAddMigrationSeqScanQuotesModuleName(t *testing.T) {
	_, modulesDir := newAddMigrationBase(t)
	if err := os.Rename(filepath.Join(modulesDir, "demo"), filepath.Join(modulesDir, "order-v2")); err != nil {
		t.Fatal(err)
	}
	migratePath := filepath.Join(modulesDir, "order-v2", "migrate.go")
	appendMigrateLine(t, migratePath, "\nvar _p = \"0003_order-v2_x\"\n")

	res, err := AddMigration(AddMigrationOptions{Module: "order-v2", Name: "y", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("含连字符模块名应正常续号: %v", err)
	}
	if res.Name != "0004_order-v2_y" {
		t.Errorf("登记名应续接手写登记序号，实际: %+v", res)
	}
}

// TestAddMigrationModelGeneratesAutoMigrateBody --model 生成 AutoMigrateWithComment
// 建表体（范本 audit 形态）+ model import 解注释；基线未登记置位 BaselineNotice。
func TestAddMigrationModelGeneratesAutoMigrateBody(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_probe_table", Model: "Probe", Comment: "探针", Checksum: "20260102", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("--model 迁移失败: %v", err)
	}
	if res.Name != "0001_demo_add_probe_table" || !res.BaselineNotice {
		t.Errorf("结果不符（基线未登记应置位）: %+v", res)
	}

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	wantBody := "\tif err := database.AutoMigrateWithComment(db, &model.Probe{}, \"探针\"); err != nil {\n" +
		"\t\treturn fmt.Errorf(\"demo migrate %T failed: %w\", &model.Probe{}, err)\n" +
		"\t}"
	if !strings.Contains(src, wantBody) {
		t.Errorf("Up 体应逐字含 AutoMigrateWithComment 三行:\n%s", src)
	}
	if !strings.Contains(src, "\t\"server-api/modules/demo/internal/model\"") {
		t.Errorf("model import 应已解开:\n%s", src)
	}
	if strings.Contains(src, "// \"server-api/modules/demo/internal/model\"") {
		t.Errorf("model import 注释行应移除:\n%s", src)
	}
	assertMigrationGolden(t, "model", migratePath)
}

// TestAddMigrationModelCommentDefaultsToStructName Comment 缺省取模型名。
func TestAddMigrationModelCommentDefaultsToStructName(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_probe_table", Model: "Probe", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("--model 迁移失败: %v", err)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `database.AutoMigrateWithComment(db, &model.Probe{}, "Probe")`) {
		t.Errorf("Comment 缺省应取模型名:\n%s", data)
	}
}

// TestAddMigrationModelInBaselineHasNoNotice 基线 tables map 已登记该模型
// （gen-repo 已跑形态）不置位 BaselineNotice。
func TestAddMigrationModelInBaselineHasNoNotice(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := uncommentModelImport(string(data), "demo")
	tableNote := "\t\t// NOTE: 新表在此登记（模型声明在 internal/model 后追加）"
	if !strings.Contains(src, tableNote) {
		t.Fatalf("tables map 锚行缺席（基座形态已变化?）:\n%s", src)
	}
	src = strings.Replace(src, tableNote, "\t&model.Probe{}: \"探针\",\n"+tableNote, 1)
	if err := os.WriteFile(migratePath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_probe_table", Model: "Probe", Comment: "探针", ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("基线已登记应成功: %v", err)
	}
	if res.BaselineNotice {
		t.Errorf("基线 tables map 已登记 &model.Probe{} 不应置位: %+v", res)
	}
}

// TestAddMigrationBuiltinListMatchesGoldenFixture 自带模块清单与 golden fixture
// 对拍：templateModules ∪ {example} 与 testdata/golden/modules 下一级目录名
// 一致（新增自带模块须同步补 fixture，反之亦然）。
func TestAddMigrationBuiltinListMatchesGoldenFixture(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "testdata", "golden", "modules"))
	if err != nil {
		t.Fatal(err)
	}
	dirs := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			dirs[e.Name()] = true
		}
	}
	want := make(map[string]bool, len(templateModules)+1)
	for name := range templateModules {
		want[name] = true
	}
	want["example"] = true
	for name := range want {
		if !dirs[name] {
			t.Errorf("golden/modules 缺自带模块 %s（fixture 失同步）", name)
		}
	}
	for name := range dirs {
		if !want[name] {
			t.Errorf("golden/modules 多出目录 %s（templateModules 与 fixture 失同步）", name)
		}
	}
}

// auditMigrateFixture 真实 modules/audit/migrate.go 的字节副本（audit 纯具名
// 形态夹具；与真实仓对拍防漂移见 TestAuditMigrateFixtureNoDrift）。
var auditMigrateFixture = filepath.Join("testdata", "audit_migrate.go.txt")

// TestAuditMigrateFixtureNoDrift 夹具与真实模板仓 modules/audit/migrate.go
// 字节对拍（兄弟目录在位时强制；独立 clone 无兄弟目录跳过——同 E2E 跳过档）。
func TestAuditMigrateFixtureNoDrift(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	realPath := filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "quick-server-template", "modules", "audit", "migrate.go")
	if _, err := os.Stat(realPath); err != nil {
		t.Skipf("兄弟目录无 quick-server-template（%s），跳过（独立环境正常形态）", realPath)
	}
	want, err := os.ReadFile(realPath)
	if err != nil {
		t.Fatalf("读真实 audit/migrate.go 失败: %v", err)
	}
	got, err := os.ReadFile(auditMigrateFixture)
	if err != nil {
		t.Fatalf("读夹具失败: %v", err)
	}
	if string(want) != string(got) {
		t.Errorf("audit 迁移夹具与真实 modules/audit/migrate.go 漂移——重新同步 %s", auditMigrateFixture)
	}
}

// newAddMigrationAuditBase audit 形态基座：newAddMigrationBase 渲染 demo 树后
// 整目录改名 audit，migrate.go 覆写为真实 modules/audit/migrate.go 的字节副本
// （纯具名形态：无基线闭包、无 tables map）。返回模块根与 modules 目录。
func newAddMigrationAuditBase(t *testing.T) (root, modulesDir string) {
	t.Helper()
	root, modulesDir = newAddMigrationBase(t)
	if err := os.Rename(root, filepath.Join(modulesDir, "audit")); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(modulesDir, "audit")
	fixture, err := os.ReadFile(auditMigrateFixture)
	if err != nil {
		t.Fatalf("读 audit 迁移夹具失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "migrate.go"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	return root, modulesDir
}

// TestAddMigrationAuditShapeAppendsBeforeNote audit 真实文件形态（纯具名循环块，
// 无基线闭包）的维护者路径：登记项插 NOTE 锚前、Up 函数文件尾追加、不引入
// 基线登记行、log/slog 不重复——此前基线锚行守卫使 --allow-template-module
// 对 audit 恒拒绝（范本模块反不可用）。
func TestAddMigrationAuditShapeAppendsBeforeNote(t *testing.T) {
	root, modulesDir := newAddMigrationAuditBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "audit", Name: "probe", Checksum: "0.5.7", AllowTemplateModule: true, ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("audit 纯具名形态维护者路径应成功: %v", err)
	}
	if res.Name != "0004_audit_probe" || res.Seq != 4 || res.UpFunc != "migrateProbe" {
		t.Errorf("结果不符: %+v", res)
	}

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	if strings.Contains(src, baselineRegisterLine) {
		t.Errorf("audit 纯具名形态不得引入基线登记行:\n%s", src)
	}
	if got := strings.Count(src, "[]registry.Migration{"); got != 1 {
		t.Errorf("切片循环应恰一处，实际 %d:\n%s", got, src)
	}
	idx0003 := strings.Index(src, `Name:      "0003_audit_domain_created_at_index",`)
	idx0004 := strings.Index(src, `Name:      "0004_audit_probe",`)
	idxNote := strings.Index(src, "// NOTE: 新迁移在此登记")
	if idx0003 < 0 || idx0004 <= idx0003 || idx0004 >= idxNote {
		t.Errorf("新登记项应在 0003 之后、NOTE 锚之前（0003=%d 0004=%d NOTE=%d）:\n%s", idx0003, idx0004, idxNote, src)
	}
	if strings.Index(src, "\t\t},\n\t\t// NOTE: 新迁移在此登记") < 0 {
		t.Errorf("新登记项应紧贴 NOTE 锚（无空行）:\n%s", src)
	}
	if lastFn := strings.LastIndex(src, "\nfunc "); lastFn < 0 || !strings.HasPrefix(src[lastFn:], "\nfunc migrateProbe(") {
		t.Errorf("migrateProbe 应为文件最后一个函数:\n%s", src)
	}
	if got := strings.Count(src, `"log/slog"`); got != 1 {
		t.Errorf("log/slog import 应恰一处，实际 %d:\n%s", got, src)
	}
	assertMigrationGolden(t, "auditloop", migratePath)
}

// TestAddMigrationAuditShapeRequiresNoteAnchor audit 形态缺 NOTE 锚（手工删改）
// 拒绝并指路版本化迁移规则；零写盘——纯具名形态的唯一形态要求就是该锚
// （无基线登记行要求）。
func TestAddMigrationAuditShapeRequiresNoteAnchor(t *testing.T) {
	root, modulesDir := newAddMigrationAuditBase(t)
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	noteLine := "\t\t// NOTE: 新迁移在此登记（新表/索引一律追加新编号，不回填既有迁移）\n"
	trimmed := strings.Replace(string(before), noteLine, "", 1)
	if trimmed == string(before) {
		t.Fatal("NOTE 锚行删除失败（夹具形态已变化?）")
	}
	if err := os.WriteFile(migratePath, []byte(trimmed), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "audit", Name: "probe", AllowTemplateModule: true, ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "新迁移在此登记") || !strings.Contains(err.Error(), "versioned-migrations.md") {
		t.Errorf("audit 形态缺 NOTE 锚应拒绝并指路规则文档，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, []byte(trimmed))
}

// TestAddMigrationAuditShapeWithModel audit 形态 + --model：第二条快速通道上
// Up 体生成 AutoMigrateWithComment 建表体；audit 文件无基线 tables map →
// BaselineNotice 置位——「第二条起 + --model」组合闭环。
func TestAddMigrationAuditShapeWithModel(t *testing.T) {
	root, modulesDir := newAddMigrationAuditBase(t)
	declareModelIn(t, modulesDir, "audit", "DomainAuditLog", "domain.go")
	migratePath := filepath.Join(root, "migrate.go")

	res, err := AddMigration(AddMigrationOptions{Module: "audit", Name: "add_index", Model: "DomainAuditLog", Comment: "领域审计日志", Checksum: "0.5.7", AllowTemplateModule: true, ModulesDir: modulesDir})
	if err != nil {
		t.Fatalf("audit 形态 --model 应成功: %v", err)
	}
	if res.Name != "0004_audit_add_index" || res.UpFunc != "migrateAddIndex" || !res.BaselineNotice {
		t.Errorf("结果不符（无基线 tables map 应置位）: %+v", res)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	wantBody := "\tif err := database.AutoMigrateWithComment(db, &model.DomainAuditLog{}, \"领域审计日志\"); err != nil {\n" +
		"\t\treturn fmt.Errorf(\"audit migrate %T failed: %w\", &model.DomainAuditLog{}, err)\n" +
		"\t}"
	if !strings.Contains(src, wantBody) {
		t.Errorf("Up 体应逐字含 AutoMigrateWithComment 三行:\n%s", src)
	}
}

// TestAddMigrationSkeletonDefaultsToSkipSentinel 缺省骨架返回跳过哨兵
// database.ErrMigrationSkipped：补齐业务前不记账、每次启动重新参与——
// 生成的 TODO 骨架缺省不会把空 Up 记账成「已应用」。
func TestAddMigrationSkeletonDefaultsToSkipSentinel(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_todo_body", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("骨架迁移失败: %v", err)
	}
	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	for _, want := range []string{
		"// TODO: 一次性 DDL / 数据回填 / 门控建表（范本 modules/audit/migrate.go）；",
		"// 补齐业务后删除下一行的跳过哨兵——哨兵使本条不记账、每次启动重新参与",
		"\treturn database.ErrMigrationSkipped\n}",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("骨架应含 %q:\n%s", want, src)
		}
	}
	// 基线闭包 migrate 函数合法以 return nil 收尾——全文件恰一处即骨架未用空体
	if got := strings.Count(src, "\treturn nil\n}"); got != 1 {
		t.Errorf("return nil 空体应仅基线闭包一处（骨架已换哨兵），实际 %d:\n%s", got, src)
	}
}

// TestAddMigrationGlobalScanReadFailureIsFatal 全局唯一扫描读失败 fail-loud：
// 树内不可读项（指向目录的符号链接伪装 .go 文件——os.ReadFile 报 is a
// directory）以守卫错误浮出，不再静默漏扫；零写盘。
func TestAddMigrationGlobalScanReadFailureIsFatal(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	migratePath := filepath.Join(root, "migrate.go")
	before, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}

	otherDir := filepath.Join(modulesDir, "other")
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(otherDir, "x.go")); err != nil {
		t.Skipf("符号链接不可用（%v），跳过", err)
	}

	_, err = AddMigration(AddMigrationOptions{Module: "demo", Name: "add_status_index", ModulesDir: modulesDir})
	if err == nil || !strings.Contains(err.Error(), "全局唯一扫描失败") {
		t.Errorf("全局扫描读失败应报错而非静默跳过，实际: %v", err)
	}
	assertMigrateUnchanged(t, migratePath, before)
}

// TestAddMigrationModelWithoutModelImportLine --model 而模型 import 行（注释与
// 裸行）全缺：兜底追加 model import——Up 体引用 model 包不落空。
func TestAddMigrationModelWithoutModelImportLine(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")

	data, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"server-api/modules/demo/internal/model"`) {
			continue // 删掉 model import 行（含注释形态）——构造全缺形态
		}
		lines = append(lines, line)
	}
	stripped := strings.Join(lines, "\n")
	if stripped == string(data) {
		t.Fatal("model import 行删除失败（基座形态已变化?）")
	}
	if err := os.WriteFile(migratePath, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_probe_table", Model: "Probe", Checksum: "20260102", ModulesDir: modulesDir}); err != nil {
		t.Fatalf("缺 model import 行应兜底追加成功: %v", err)
	}
	out, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	if !hasImportLine(string(out), "server-api/modules/demo/internal/model") {
		t.Errorf("model import 应已追加:\n%s", out)
	}
	if !strings.Contains(string(out), `&model.Probe{}`) {
		t.Errorf("Up 体应引用 model.Probe:\n%s", out)
	}
}

// TestAddMigrationChecksumAndCommentEscapedIntoLiteral checksum/comment 经
// strconv.Quote 进 Go 字面量——值里的反斜杠不再静默破形。
func TestAddMigrationChecksumAndCommentEscapedIntoLiteral(t *testing.T) {
	root, modulesDir := newAddMigrationBase(t)
	declareModel(t, modulesDir, "Probe", "probe.go")
	migratePath := filepath.Join(root, "migrate.go")

	if _, err := AddMigration(AddMigrationOptions{Module: "demo", Name: "add_probe_table", Model: "Probe", Comment: `含"引号"与\反斜杠`, Checksum: `0\5\7`, ModulesDir: modulesDir}); err != nil {
		t.Fatalf("含转义字符的输入应成功: %v", err)
	}
	out, err := os.ReadFile(migratePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(out)
	if !strings.Contains(src, `Checksum:  "0\\5\\7",`) {
		t.Errorf("checksum 反斜杠应转义:\n%s", src)
	}
	if !strings.Contains(src, `AutoMigrateWithComment(db, &model.Probe{}, "含\"引号\"与\\反斜杠")`) {
		t.Errorf("comment 引号与反斜杠应转义:\n%s", src)
	}
}
