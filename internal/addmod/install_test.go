package addmod

import (
	"os"
	"path/filepath"
	"strings"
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
// 破坏）时子树不残留。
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
}

// TestInstallFeatureGate 特征对拍闸：旧形态模板（缺注入位）拒绝安装且
// 零落盘。
func TestInstallFeatureGate(t *testing.T) {
	target, source := buildFixture(t)
	// 给源加元数据（要求 registry 注入位）
	if err := os.MkdirAll(filepath.Join(source, "modules", "rbac"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(source, "modules", "rbac", ".mooth-module"), []byte(`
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
