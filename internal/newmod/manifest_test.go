package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenFixture M1 复制的模板仓 modules 快照（account 脱敏 + example 整树 + golden 清单）。
var goldenFixture = filepath.Join("..", "..", "testdata", "golden", "modules")

// TestRegenManifestGolden fixture（account+example）重生成的清单必须与 golden modules.go
// 逐字节一致（Row 3 裁决：shared 尾段固定保留，模块 Register 行按扫描字母序重生成）。
func TestRegenManifestGolden(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(goldenFixture, dir); err != nil {
		t.Fatal(err)
	}
	// 预置一份旧清单（含已删除的伪模块行），验证整文件重写不残留手改内容
	if err := os.WriteFile(filepath.Join(dir, "modules.go"), []byte("package modules\n// 旧清单\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RegenManifest(dir); err != nil {
		t.Fatalf("RegenManifest 失败: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(goldenFixture, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("重生成清单与 golden 不一致:\n--- golden ---\n%s\n--- 重生成 ---\n%s", want, got)
	}
}

// TestRegenManifestTracksModules 增删模块目录后清单必须跟上（Review Focus #3：
// 重生成后清单比目录少一个 Register = 漏扫；删除模块残留 = 未整文件重写）。
func TestRegenManifestTracksModules(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(goldenFixture, dir); err != nil {
		t.Fatal(err)
	}

	// 新增模块：应按字母序出现在 example 之后
	if err := os.MkdirAll(filepath.Join(dir, "pay"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pay", "pay.go"), []byte("package pay\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RegenManifest(dir); err != nil {
		t.Fatal(err)
	}
	got := readManifest(t, dir)
	if !strings.Contains(got, `"server-api/modules/pay"`) || !strings.Contains(got, "pay.Register()") {
		t.Errorf("新增模块 pay 未进清单:\n%s", got)
	}
	if strings.Index(got, "example.Register()") > strings.Index(got, "pay.Register()") {
		t.Errorf("模块应按字母序排列（example < pay）:\n%s", got)
	}

	// 删除模块：清单不得残留
	if err := os.RemoveAll(filepath.Join(dir, "pay")); err != nil {
		t.Fatal(err)
	}
	if err := RegenManifest(dir); err != nil {
		t.Fatal(err)
	}
	got = readManifest(t, dir)
	if strings.Contains(got, "pay") {
		t.Errorf("已删除模块 pay 残留在清单中:\n%s", got)
	}

	// shared 尾段必须恒在
	if !strings.Contains(got, "sharedlang.RegisterCommands()") {
		t.Errorf("shared 平台级命令尾段丢失:\n%s", got)
	}
}

// TestRegenManifestSkipsNoRegister 无 Register() 的目录与空目录必须跳过。
func TestRegenManifestSkipsNoRegister(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "noservice"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "noservice", "helper.go"), []byte("package noservice\n\nfunc Helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "withreg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "withreg", "main.go"), []byte("package withreg\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RegenManifest(dir); err != nil {
		t.Fatalf("RegenManifest 失败: %v", err)
	}
	got := readManifest(t, dir)
	if strings.Contains(got, "emptydir") || strings.Contains(got, "noservice") {
		t.Errorf("无 Register 的目录应跳过:\n%s", got)
	}
	if !strings.Contains(got, "withreg.Register()") {
		t.Errorf("有 Register 的模块应进清单:\n%s", got)
	}
}

// TestRegenManifestIdempotent 连续重生成输出稳定（幂等）。
func TestRegenManifestIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(goldenFixture, dir); err != nil {
		t.Fatal(err)
	}
	if err := RegenManifest(dir); err != nil {
		t.Fatal(err)
	}
	first := readManifest(t, dir)
	if err := RegenManifest(dir); err != nil {
		t.Fatal(err)
	}
	second := readManifest(t, dir)
	if first != second {
		t.Errorf("重生成应幂等:\n--- 第一次 ---\n%s\n--- 第二次 ---\n%s", first, second)
	}
}

// readManifest 读 modules.go 内容。
func readManifest(t *testing.T, modulesDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatalf("读清单失败: %v", err)
	}
	return string(data)
}
