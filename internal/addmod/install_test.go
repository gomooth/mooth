package addmod

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// buildFixture 构造伪模板仓（目标）+伪市场源（带 rbac 模块树）。
func buildFixture(t *testing.T) (target, source string) {
	t.Helper()
	base := t.TempDir()
	target = filepath.Join(base, "target")
	source = filepath.Join(base, "source")

	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 目标模板仓
	write("target/.mooth-layout", "TEMPLATE_LAYOUT_V6")
	write("target/modules/modules.go", "package modules\n\nvar all = []interface{}{account.Module}\n")
	write("target/modules/account/module.go", "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n")
	write("target/storage/config/config.toml", "[app]\nid = \"x\"\n\n[modules.account]\ndb_connect = \"platform\"\n")

	// 市场源（完整模板同构形态）
	write("source/modules/account/module.go", "package account\n\nvar Module interface{}\n")
	write("source/modules/rbac/module.go", "package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n")
	write("source/modules/rbac/README.md", "# rbac\n\necode: 13xxx\n")
	write("source/modules/rbac/langs/zh-CN.json", "{\n  \"13001\": \"x\"\n}\n")
	// 源里的模板侧既有文件（安装只抽 modules/rbac，不碰目标同名文件）
	write("source/modules/modules.go", "package modules\n")

	return target, source
}

// TestInstall 全链路：子树落位+清单重生成+配置段追加+幂等拒绝。
func TestInstall(t *testing.T) {
	target, source := buildFixture(t)
	modulesDir := filepath.Join(target, "modules")
	configPath := filepath.Join(target, "storage/config/config.toml")

	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath}); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	// 子树落位（含嵌套文件）
	for _, rel := range []string{
		"modules/rbac/module.go",
		"modules/rbac/README.md",
		"modules/rbac/langs/zh-CN.json",
	} {
		if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
			t.Errorf("文件应存在 %s: %v", rel, err)
		}
	}

	// 清单重生成：含 rbac 与既有 account
	manifest, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rbac.Module", "account.Module"} {
		if !strings.Contains(string(manifest), want) {
			t.Errorf("清单应包含 %s:\n%s", want, string(manifest))
		}
	}

	// 配置段追加（既有段保留）
	cfgPath := filepath.Join(target, "storage/config/config.toml")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[modules.rbac]", "[modules.account]", "strict"} {
		if !strings.Contains(string(cfg), want) {
			t.Errorf("配置应包含 %s:\n%s", want, string(cfg))
		}
	}

	// 幂等拒绝
	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath}); err == nil {
		t.Error("重复安装应拒绝")
	}
}

// TestInstallSourceValidation 源校验：模块不存在/非 V4 标记拒绝。
func TestInstallSourceValidation(t *testing.T) {
	target, source := buildFixture(t)
	modulesDir := filepath.Join(target, "modules")
	configPath := filepath.Join(target, "storage/config/config.toml")

	// 模块不存在
	if err := Install(Options{Name: "nope", Source: source, ModulesDir: modulesDir, ConfigPath: configPath}); err == nil {
		t.Error("模块不存在应拒绝")
	}

	// 非 V4 标记（无 var Module）
	bad := filepath.Join(t.TempDir(), "source2")
	if err := os.MkdirAll(filepath.Join(bad, "modules/bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "modules/bad/module.go"), []byte("package bad\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(Options{Name: "bad", Source: bad, ModulesDir: modulesDir, ConfigPath: configPath}); err == nil {
		t.Error("非 V4 形态应拒绝")
	}
}

// TestInstallNoLocalConfig fresh clone 无本地 config.toml：零配置动作、
// 安装照常成功。
func TestInstallNoLocalConfig(t *testing.T) {
	target, source := buildFixture(t)
	if err := os.Remove(filepath.Join(target, "storage/config/config.toml")); err != nil {
		t.Fatal(err)
	}

	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules"), ConfigPath: filepath.Join(target, "storage/config/config.toml")}); err != nil {
		t.Fatalf("无本地配置时安装应成功: %v", err)
	}
}

// TestInstallRollbackOnFailure 半装态回滚：清单重生成失败（modules 目录被
// 破坏）时子树与配置段零残留。
func TestInstallRollbackOnFailure(t *testing.T) {
	target, source := buildFixture(t)
	// 破坏目标 modules 目录形态（RegenManifest 扫描会炸：模块缺 var Module
	// 标记的 V3 检测——用伪 V3 模块触发）
	brokenDir := filepath.Join(target, "modules", "v3mod")
	if err := os.MkdirAll(brokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "module.go"), []byte("package v3mod\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules"), ConfigPath: filepath.Join(target, "storage/config/config.toml")}); err == nil {
		t.Fatal("预期安装失败")
	}
	if _, err := os.Stat(filepath.Join(target, "modules", "rbac")); err == nil {
		t.Error("失败后子树应回滚不残留（半装态）")
	}
	// 配置段零残留：回滚清子树时不得留下已追加的段（文件回到原文）
	data, err := os.ReadFile(filepath.Join(target, "storage/config/config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "[modules.rbac]") {
		t.Error("失败后配置段应零残留（文件须回到安装前原文）")
	}
}

// TestInstallRollbackErrorsSurface 回滚失败上抛：主步骤失败（基线戳记
// 落盘受阻——源模块基线文件落点被目录占用）且回滚的清单重生成同样失败
// （目标 modules 混入旧形态模块）时，返回错误须同时携带原错误与回滚失败
// 信息——吞错会把「树已删、清单仍接线」的编译破坏半装态藏进使用者盲区。
func TestInstallRollbackErrorsSurface(t *testing.T) {
	target, source := buildFixture(t)
	modulesDir := filepath.Join(target, "modules")

	// 源模块基线文件落点为目录：copyTree 原样复制目录形态，装时基线的
	// 文件写入即失败（主步骤失败注入）
	if err := os.MkdirAll(filepath.Join(source, "modules", "rbac", BaselineFile), 0o755); err != nil {
		t.Fatal(err)
	}
	// 目标 modules 混入旧形态模块：任何清单重生成（含回滚路径）都失败
	v3 := filepath.Join(modulesDir, "v3mod")
	if err := os.MkdirAll(v3, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v3, "module.go"), []byte("package v3mod\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: filepath.Join(target, "storage/config/config.toml")})
	if err == nil {
		t.Fatal("预期安装失败")
	}
	// 留痕：原错误与回滚错误并轨后的完整形态（诊断辅助）
	t.Logf("安装失败错误全文:\n%v", err)
	// 原错误保留
	if !strings.Contains(err.Error(), "写装时基线失败") {
		t.Errorf("原错误应保留: %v", err)
	}
	// 回滚失败上抛（吞错即半装态不可见）
	if !strings.Contains(err.Error(), "回滚失败") {
		t.Errorf("回滚失败应上抛（不得吞错）: %v", err)
	}
	// 回滚错误内容可见：旧形态模块应被点名
	if !strings.Contains(err.Error(), "v3mod") {
		t.Errorf("回滚错误内容应随错误可见: %v", err)
	}
	// 子树删除是回滚第一步，失败上抛不得跳过它
	if _, serr := os.Stat(filepath.Join(modulesDir, "rbac")); serr == nil {
		t.Error("失败后子树应回滚不残留")
	}
}

// TestAppendConfigSectionPartialWriteRecovery 半写自恢复：写入中途
// 失败（RLIMIT_FSIZE 注入——文件超过限制即 write 报错）时截断回
// 原大小，段零残留。
func TestAppendConfigSectionPartialWriteRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	orig := "[app]\nid = \"x\"\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	origSize := int64(len(orig))

	// 写限=原大小+4：追加段必然超限中断（进程级——本包测试串行，
	// cleanup 恢复）
	var origLimit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &origLimit); err != nil {
		t.Skipf("读 FSIZE 限制失败，跳过注入: %v", err)
	}
	capSize := uint64(origSize) + 4
	if origLimit.Max != math.MaxUint64 && origLimit.Max < capSize {
		t.Skipf("硬限制过低（%d），无法注入写失败", origLimit.Max)
	}
	limited := syscall.Rlimit{Cur: capSize, Max: origLimit.Max}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limited); err != nil {
		t.Skipf("设 FSIZE 限制失败，跳过注入: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &origLimit) })

	err := appendConfigSection("rbac", path)
	if err == nil {
		t.Fatal("超限写入应报错")
	}
	data, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(data) != orig {
		t.Fatalf("写失败后文件应截断回原文（半写段零残留）: %q", string(data))
	}
}

// TestInstallRollbackCleansManifest 清单维度零残留：配置段追加失败
// （ConfigPath 指向目录——读写皆失败）时，已重生成的模块清单须随回滚
// 恢复安装前形态——清单 import 已删子树会留下编译破坏的半装态。
func TestInstallRollbackCleansManifest(t *testing.T) {
	target, source := buildFixture(t)
	// ConfigPath 指向目录：appendConfigSection 读写失败
	blockedCfg := filepath.Join(target, "storage", "config", "blocked")
	if err := os.MkdirAll(blockedCfg, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules"), ConfigPath: blockedCfg}); err == nil {
		t.Fatal("预期安装失败（配置段追加失败）")
	}
	if _, err := os.Stat(filepath.Join(target, "modules", "rbac")); err == nil {
		t.Error("失败后子树应回滚不残留")
	}
	manifest, err := os.ReadFile(filepath.Join(target, "modules", "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if contains(string(manifest), "rbac.Module") {
		t.Error("失败后清单应恢复安装前形态（import 已删子树=编译破坏的半装态）")
	}
}

// TestInstallFeatureGate 特征对拍闸：旧形态模板（缺注入位）拒绝安装且
// 零落盘。
func TestInstallFeatureGate(t *testing.T) {
	target, source := buildFixture(t)
	// 给源加元数据（要求 registry 注入位）
	if err := os.MkdirAll(filepath.Join(source, "modules", "rbac"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(source, "modules", "rbac", ModuleMarkFile), []byte(`
name = "rbac"
requires = [
    "internal/registry/registry.go:func RegisterAdminRoleCheck",
]
`), 0o644)
	// 目标是伪模板（fixture 的 module.go 无该特征）
	os.MkdirAll(filepath.Join(target, "internal/registry"), 0o755)
	os.WriteFile(filepath.Join(target, "internal/registry/registry.go"), []byte("package registry\n\nfunc RegisterRoutes() {}\n"), 0o644)

	err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules")})
	if err == nil {
		t.Fatal("缺特征应拒绝安装")
	}
	if !strings.Contains(err.Error(), "升级模板仓") {
		t.Errorf("错误应含升级指引: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "modules", "rbac")); err == nil {
		t.Error("闸失败零落盘")
	}
}

// TestAppendConfigSectionExemptsFactoryModules 出厂模块豁免：配置段
// 追加对出厂名零动作（样例段由模板 config 承载——remove 后重装路径
// 可达）；非出厂名正常追加。
func TestAppendConfigSectionExemptsFactoryModules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	orig := "[app]\nid = \"x\"\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"system", "account", "audit", "example"} {
		if err := appendConfigSection(name, path); err != nil {
			t.Fatalf("豁免名 %s 追加应零错误: %v", name, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != orig {
			t.Errorf("出厂名 %s 应零追加（文件须逐字节不变）: %q", name, string(data))
		}
	}

	if err := appendConfigSection("rbac", path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "[modules.rbac]") {
		t.Error("非出厂名 rbac 应正常追加段")
	}
}

// treeSnapshot 目标树快照（相对路径 → 文件内容）：预演零写盘的逐字节对拍基准。
func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		snap[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// countSourceFiles 源模块子树的常规文件数（预演报告的复制计数对拍基准）。
func countSourceFiles(t *testing.T, moduleRoot string) int {
	t.Helper()
	count := 0
	err := filepath.Walk(moduleRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

// TestInstallDryRunWritesNothing 预演零写盘：门校验照跑，目标树逐字节
// 不动（子树不落位、配置与清单原样），报告交代安装计划的关键行。
func TestInstallDryRunWritesNothing(t *testing.T) {
	target, source := buildFixture(t)
	modulesDir := filepath.Join(target, "modules")
	configPath := filepath.Join(target, "storage/config/config.toml")
	moduleRoot := filepath.Join(source, "modules", "rbac")

	before := treeSnapshot(t, target)
	wantFiles := countSourceFiles(t, moduleRoot)

	var buf bytes.Buffer
	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath, DryRun: true, Out: &buf}); err != nil {
		t.Fatalf("预演应零错误: %v", err)
	}

	if after := treeSnapshot(t, target); !reflect.DeepEqual(before, after) {
		t.Errorf("预演不得改写目标树:\nbefore=%v\nafter=%v", before, after)
	}
	if _, err := os.Stat(filepath.Join(target, "modules", "rbac")); err == nil {
		t.Error("预演不得落位模块子树")
	}

	report := buf.String()
	t.Logf("预演报告全文:\n%s", report)
	for _, want := range []string{
		"🔍 预演: 安装模块 rbac",
		"安装源: 本地路径",
		"本地源当前内容",
		"模块声明: 无",
		"特征闸通过（0 项能力）",
		"三方依赖通过",
		"modules/rbac 将新建",
		fmt.Sprintf("复制 %d 个文件", wantFiles),
		"基线戳记: 将写入 version=local:",
		"清单: 将重生成 modules/modules.go",
		"配置段: [modules.rbac] 将追加:",
		"[modules.rbac]",
		"预演（零写盘）",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("预演报告应含 %q:\n%s", want, report)
		}
	}
}

// TestInstallDryRunOutNil 预演 Out 为 nil：静默零写盘（不输出、不落盘）。
func TestInstallDryRunOutNil(t *testing.T) {
	target, source := buildFixture(t)
	before := treeSnapshot(t, target)
	if err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules"), ConfigPath: filepath.Join(target, "storage/config/config.toml"), DryRun: true}); err != nil {
		t.Fatalf("预演应零错误: %v", err)
	}
	if after := treeSnapshot(t, target); !reflect.DeepEqual(before, after) {
		t.Error("Out 为 nil 的预演同样零写盘")
	}
}

// TestInstallDryRunWalkError 预演统计受阻即报错：源树中途不可读（子目录
// 权限清零）时上抛「统计模块子树失败」——吞错会把「复制 0 个文件」的
// 假计划端给使用者。
func TestInstallDryRunWalkError(t *testing.T) {
	target, source := buildFixture(t)
	langsDir := filepath.Join(source, "modules", "rbac", "langs")
	if err := os.Chmod(langsDir, 0o000); err != nil {
		t.Fatalf("设权限失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(langsDir, 0o755) })
	if _, err := os.ReadDir(langsDir); err == nil {
		t.Skip("当前身份不受权限限制（如 root），注入不生效")
	}

	var buf bytes.Buffer
	err := Install(Options{Name: "rbac", Source: source, ModulesDir: filepath.Join(target, "modules"), ConfigPath: filepath.Join(target, "storage/config/config.toml"), DryRun: true, Out: &buf})
	if err == nil {
		t.Fatal("源树遍历失败应报错")
	}
	if !strings.Contains(err.Error(), "统计模块子树失败") {
		t.Errorf("错误应指明子树统计失败: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("统计失败不应输出半份计划: %s", buf.String())
	}
}

// TestInstallDryRunReportsBlockingConditions 预演不放过门校验：重复安装与
// 特征闸缺失与实装同错（预演先撞同一道门），且零写盘、不输出计划。
func TestInstallDryRunReportsBlockingConditions(t *testing.T) {
	t.Run("重复安装拒绝", func(t *testing.T) {
		target, source := buildFixture(t)
		modulesDir := filepath.Join(target, "modules")
		configPath := filepath.Join(target, "storage/config/config.toml")
		if err := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath}); err != nil {
			t.Fatalf("实装失败: %v", err)
		}

		realErr := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath})
		before := treeSnapshot(t, target)
		var buf bytes.Buffer
		dryErr := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, ConfigPath: configPath, DryRun: true, Out: &buf})
		if realErr == nil || dryErr == nil {
			t.Fatalf("重复安装实装与预演都应拒绝: 实装=%v 预演=%v", realErr, dryErr)
		}
		if realErr.Error() != dryErr.Error() {
			t.Errorf("预演应与实装同错:\n实装: %v\n预演: %v", realErr, dryErr)
		}
		if after := treeSnapshot(t, target); !reflect.DeepEqual(before, after) {
			t.Error("预演不得改写目标树")
		}
		if buf.Len() != 0 {
			t.Errorf("门校验失败不应输出安装计划: %s", buf.String())
		}
	})

	t.Run("特征闸缺失", func(t *testing.T) {
		target, source := buildFixture(t)
		// 源带能力声明，目标是伪模板（缺该特征）——与 TestInstallFeatureGate 同夹具
		if err := os.WriteFile(filepath.Join(source, "modules", "rbac", ModuleMarkFile), []byte(`
name = "rbac"
requires = [
    "internal/registry/registry.go:func RegisterAdminRoleCheck",
]
`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(target, "internal/registry"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "internal/registry", "registry.go"), []byte("package registry\n\nfunc RegisterRoutes() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		modulesDir := filepath.Join(target, "modules")

		realErr := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir})
		var buf bytes.Buffer
		dryErr := Install(Options{Name: "rbac", Source: source, ModulesDir: modulesDir, DryRun: true, Out: &buf})
		if realErr == nil || dryErr == nil {
			t.Fatalf("缺特征实装与预演都应拒绝: 实装=%v 预演=%v", realErr, dryErr)
		}
		if realErr.Error() != dryErr.Error() {
			t.Errorf("预演应与实装同错:\n实装: %v\n预演: %v", realErr, dryErr)
		}
		if _, err := os.Stat(filepath.Join(target, "modules", "rbac")); err == nil {
			t.Error("预演不得落位模块子树")
		}
		if buf.Len() != 0 {
			t.Errorf("门校验失败不应输出安装计划: %s", buf.String())
		}
	})
}
