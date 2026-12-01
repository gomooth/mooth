package newmod

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupRemoveFixture 复制 golden fixture（account+example+清单）到临时目录,
// 返回 root（模拟模板仓根）与 modulesDir（模块目录）。
func setupRemoveFixture(t *testing.T) (root, modulesDir string) {
	t.Helper()
	root = t.TempDir()
	modulesDir = filepath.Join(root, "modules")
	if err := copyTree(goldenFixture, modulesDir); err != nil {
		t.Fatal(err)
	}
	return root, modulesDir
}

// runRemove 薄封装：注入 Out 缓冲并返回命令输出。
func runRemove(t *testing.T, root, modulesDir, name string, dryRun bool) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	err := RemoveModule(RemoveOptions{
		Name:       name,
		ModulesDir: modulesDir,
		DryRun:     dryRun,
		Out:        &buf,
	})
	return buf.String(), err
}

// TestRemoveModuleInvalidName 非法名（路径穿越/大写/空）在 validateName 防线
// 被拒, 绝不拼进 os.RemoveAll 的路径（Review Focus #1）。
func TestRemoveModuleInvalidName(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	for _, name := range []string{"../x", "Account", ""} {
		_, err := runRemove(t, root, modulesDir, name, false)
		if err == nil {
			t.Fatalf("名字 %q 应被拒绝", name)
		}
	}
	_, err := runRemove(t, root, modulesDir, "Account", false)
	if err == nil || !strings.Contains(err.Error(), "只能包含小写字母数字") {
		t.Fatalf("大写名应报名字规则错, got %v", err)
	}
}

// TestRemoveModuleNotExist 模块不存在 → 报错并列出现有模块（字母序）。
func TestRemoveModuleNotExist(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	_, err := runRemove(t, root, modulesDir, "order", false)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("应报模块不存在, got %v", err)
	}
	for _, want := range []string{"account", "example"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("报错应列出现有模块 %s, got %v", want, err)
		}
	}
}

// TestRemoveModuleCaseExact 目录名与请求名大小写不一致（macOS os.Stat 会
// 误判存在的真实场景）→ ReadDir 精确名匹配报不存在, 不删错树（Review Focus #2）。
func TestRemoveModuleCaseExact(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	if err := os.Rename(filepath.Join(modulesDir, "example"), filepath.Join(modulesDir, "Example")); err != nil {
		t.Fatal(err)
	}
	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("大小写不一致应报不存在（精确名匹配）, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "Example")); err != nil {
		t.Fatalf("目录 Example 不应被误删: %v", err)
	}
}

// TestRemoveModuleDependencyBlocks 外围 import 非零 → 报错列调用方,
// 模块树与清单零写入。
func TestRemoveModuleDependencyBlocks(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))

	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil || !strings.Contains(err.Error(), "cmd/main.go") {
		t.Fatalf("依赖报错应列调用方 cmd/main.go, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); err != nil {
		t.Fatalf("依赖被拒时模块树不得删除: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "modules/example") {
		t.Fatalf("依赖被拒时清单不得改写, got:\n%s", manifest)
	}
}

// TestRemoveModuleSuccess 零依赖 → 删树 + 清单重生成, 树消失且清单瘦身。
func TestRemoveModuleSuccess(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)

	out, err := runRemove(t, root, modulesDir, "example", false)
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if !strings.Contains(out, "example") {
		t.Fatalf("输出应提及被删模块, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); !os.IsNotExist(err) {
		t.Fatalf("模块树应已删除, stat err=%v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifest), "modules/example") {
		t.Fatalf("清单不得残留已删模块:\n%s", manifest)
	}
	if !strings.Contains(string(manifest), "modules/account") {
		t.Fatalf("清单应保留 account:\n%s", manifest)
	}
}

// TestRemoveModuleDryRun 预演零写入; 依赖非零时如实注明「实际执行将拒绝删除」
// 而非报错退出（预演的职责是展示, 不是拦截）。
func TestRemoveModuleDryRun(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	before, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := runRemove(t, root, modulesDir, "example", true)
	if err != nil {
		t.Fatalf("dry-run 不应报错: %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); err != nil {
		t.Fatalf("dry-run 不得删树: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("dry-run 不得改写清单")
	}
	if !strings.Contains(out, "example") {
		t.Fatalf("预演输出应提及模块, got:\n%s", out)
	}
	if !strings.Contains(out, "字节") {
		t.Fatalf("预演输出应含待删树字节数（spec：文件数/字节数）, got:\n%s", out)
	}

	// 依赖非零的预演：展示依赖 + 注明将拒绝, 仍返回 nil
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))
	out, err = runRemove(t, root, modulesDir, "example", true)
	if err != nil {
		t.Fatalf("dry-run 依赖非零不应报错: %v", err)
	}
	if !strings.Contains(out, "将拒绝删除") || !strings.Contains(out, "cmd/main.go") {
		t.Fatalf("预演应注明将拒绝并列依赖, got:\n%s", out)
	}
}

// TestRemoveModuleRegenFails rm 成功、清单重生成失败（剩余目录含 V3）→
// 如实报半途态并指路 mooth regen-manifest, 不报成功（Review Focus #5）。
func TestRemoveModuleRegenFails(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	writeGoFile(t, filepath.Join(modulesDir, "pay", "pay.go"), "package pay\n\nfunc Register() {}\n")

	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil {
		t.Fatal("regen 失败应报错")
	}
	for _, want := range []string{"树已删除", "mooth regen-manifest"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("半途态错误应含 %q, got %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); !os.IsNotExist(err) {
		t.Fatalf("半途态: 树已删是事实, 应如实（树不存在）, stat err=%v", err)
	}
}

// TestRemoveModuleCleansConfigSection 卸载清配置段：装时追加的
// [modules.x] 段随模块退役精确剥离（相邻段保留）。
func TestRemoveModuleCleansConfigSection(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "modules", "demo"), 0o755)
	os.WriteFile(filepath.Join(base, "modules", "demo", "module.go"),
		[]byte("package demo\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n"), 0o644)
	os.WriteFile(filepath.Join(base, "modules", "modules.go"), []byte("package modules\n"), 0o644)
	cfgDir := filepath.Join(base, "storage", "config")
	os.MkdirAll(cfgDir, 0o755)
	os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(`
[app]
id = "x"

[modules.account]
db_connect = "platform"

[modules.demo]
# strict = true

[modules.audit]
enabled = true
`), 0o644)

	// cwd 切到 base（removeConfigSection 相对路径形态）——用工作目录切换
	old, _ := os.Getwd()
	os.Chdir(base)
	defer os.Chdir(old)

	if err := RemoveModule(RemoveOptions{Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(cfgDir, "config.toml"))
	src := string(got)
	if strings.Contains(src, "[modules.demo]") {
		t.Errorf("demo 段应被剥离:\n%s", src)
	}
	if !strings.Contains(src, "[modules.account]") || !strings.Contains(src, "[modules.audit]") {
		t.Errorf("相邻段应保留:\n%s", src)
	}
}
