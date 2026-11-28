package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenFixture M1 复制的模板仓 modules 快照（account 脱敏 V4 stub + example V4
// 整树镜像 + golden 清单；fixture 为文本扫描用，不参与编译）。
var goldenFixture = filepath.Join("..", "..", "testdata", "golden", "modules")

// TestRegenManifestGolden fixture（account+example）重生成的清单必须与 golden modules.go
// 逐字节一致（V4 切片+循环装配：server-api import 块 + 空行 + fwmod 行 + var all 切片，
// Row 3 裁决：shared 尾段固定保留，模块 Module 行按扫描字母序重生成）。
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
// 重生成后清单比目录少一个 var Module = 漏扫；删除模块残留 = 未整文件重写）。
func TestRegenManifestTracksModules(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(goldenFixture, dir); err != nil {
		t.Fatal(err)
	}

	// 新增模块：应按字母序出现在 example 之后
	if err := os.MkdirAll(filepath.Join(dir, "pay"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pay", "pay.go"), []byte(v4StubSrc("pay")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RegenManifest(dir); err != nil {
		t.Fatalf("RegenManifest 失败: %v", err)
	}
	got := readManifest(t, dir)
	if !strings.Contains(got, `"server-api/modules/pay"`) || !strings.Contains(got, "pay.Module,") {
		t.Errorf("新增模块 pay 未进清单:\n%s", got)
	}
	if strings.Index(got, "example.Module") > strings.Index(got, "pay.Module") {
		t.Errorf("模块应按字母序排列（example < pay）:\n%s", got)
	}

	// 删除模块：清单不得残留
	if err := os.RemoveAll(filepath.Join(dir, "pay")); err != nil {
		t.Fatal(err)
	}
	if err := RegenManifest(dir); err != nil {
		t.Fatalf("RegenManifest 失败: %v", err)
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

// TestRegenManifestSkipsNoRegister 无 var Module 标记的目录与空目录必须跳过
// （非模块目录不算 V3，不触发硬报错）。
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
	if err := os.WriteFile(filepath.Join(dir, "withreg", "main.go"), []byte(v4StubSrc("withreg")), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RegenManifest(dir); err != nil {
		t.Fatalf("RegenManifest 失败: %v", err)
	}
	got := readManifest(t, dir)
	if strings.Contains(got, "emptydir") || strings.Contains(got, "noservice") {
		t.Errorf("无 var Module 标记的目录应跳过:\n%s", got)
	}
	if !strings.Contains(got, "withreg.Module,") {
		t.Errorf("有 var Module 标记的模块应进清单:\n%s", got)
	}
}

// TestRegenManifestRejectsV3 V3 形态硬报错（spec §4.7：静默清退即失效类红线）：
// 删某模块 var Module 行保留 Register 方法 → RegenManifest 报错点名该模块，
// 且 modules.go 未被改写（预置哨兵字符串仍在）。
func TestRegenManifestRejectsV3(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(goldenFixture, dir); err != nil {
		t.Fatal(err)
	}
	// 预置哨兵：报错路径绝不改写 modules.go
	sentinel := "// SENTINEL: V3 拒绝路径不得改写清单"
	stale := "package modules\n\n" + sentinel + "\n"
	if err := os.WriteFile(filepath.Join(dir, manifestFile), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}

	// 把 example 砍成 V3 形态：删 var Module 行（保留 func (m *module) Register()）
	target := filepath.Join(dir, "example", "example.go")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	mutated, dropped := dropModuleVarLine(string(data))
	if !dropped {
		t.Fatal("fixture example.go 应含 var Module 行（构造 V3 形态的前提）")
	}
	if err := os.WriteFile(target, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}

	err = RegenManifest(dir)
	if err == nil {
		t.Fatal("V3 形态必须硬报错，RegenManifest 不应成功返回")
	}
	assertV3Error(t, err, "example")

	// modules.go 未被改写：内容逐字节等于预置哨兵版
	if got := readManifest(t, dir); got != stale {
		t.Errorf("报错路径不得改写 modules.go:\n--- 实际 ---\n%s\n--- 预置 ---\n%s", got, stale)
	}
	if got := readManifest(t, dir); !strings.Contains(got, sentinel) {
		t.Errorf("哨兵字符串丢失（modules.go 已被改写）:\n%s", got)
	}
}

// TestEnsureV4Module V3 检测共享 helper（Task 8 各 add* 命令接线消费）三语义：
// V4 目录 nil；V3 目录（Register 声明在而 var Module 缺失，包级函数或方法形态）
// 报错点名模块；空目录/非模块目录 nil（非模块不算 V3）。
func TestEnsureV4Module(t *testing.T) {
	base := t.TempDir()

	// V4 目录：var Module 标记在 → nil
	v4Dir := filepath.Join(base, "v4mod")
	if err := os.MkdirAll(v4Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v4Dir, "mod.go"), []byte(v4StubSrc("v4mod")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureV4Module(v4Dir); err != nil {
		t.Errorf("V4 目录应返回 nil: %v", err)
	}

	// V3 目录（包级 func Register() 形态）→ 报错点名模块
	v3FuncDir := filepath.Join(base, "v3func")
	if err := os.MkdirAll(v3FuncDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v3FuncDir, "mod.go"), []byte("package v3func\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureV4Module(v3FuncDir); err == nil {
		t.Error("V3 目录（包级 Register 函数）应报错")
	} else {
		assertV3Error(t, err, "v3func")
	}

	// V3 目录（Register 方法在而 var Module 缺失，迁移半途）→ 报错点名模块
	v3MethodSrc, _ := dropModuleVarLine(v4StubSrc("v3method"))
	v3MethodDir := filepath.Join(base, "v3method")
	if err := os.MkdirAll(v3MethodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v3MethodDir, "mod.go"), []byte(v3MethodSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureV4Module(v3MethodDir); err == nil {
		t.Error("V3 目录（Register 方法在而 var Module 缺失）应报错")
	} else {
		assertV3Error(t, err, "v3method")
	}

	// 空目录：非模块不算 V3 → nil
	emptyDir := filepath.Join(base, "emptymod")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureV4Module(emptyDir); err != nil {
		t.Errorf("空目录不算 V3，应返回 nil: %v", err)
	}

	// 非模块目录（普通 helper，无 Register 声明无 var Module）→ nil
	plainDir := filepath.Join(base, "plainmod")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plainDir, "helper.go"), []byte("package plainmod\n\nfunc Helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureV4Module(plainDir); err != nil {
		t.Errorf("非模块目录不算 V3，应返回 nil: %v", err)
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

// v4StubSrc 测试用最小 V4 模块根文件（fwmod import + var Module 标记 + 空方法集）。
func v4StubSrc(pkg string) string {
	return fmt.Sprintf(`package %s

import (
	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`, pkg)
}

// dropModuleVarLine 删除源文本中的 var Module 行（砍成 V3 形态的测试构造用），
// 返回改写后文本与是否确有删除。
func dropModuleVarLine(src string) (string, bool) {
	var kept []string
	dropped := false
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "var Module ") {
			dropped = true
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), dropped
}

// assertV3Error V3 报错必须点名模块并给出迁移配方（文案逐字锁定）。
func assertV3Error(t *testing.T, err error, module string) {
	t.Helper()
	want := fmt.Sprintf("模块 %s 为 TEMPLATE_LAYOUT_V3 形态（有 Register 函数无 var Module），拒绝操作；迁移配方见 docs/new-module.md「V3→V4」节", module)
	if err.Error() != want {
		t.Errorf("V3 报错文案不符:\n got: %s\nwant: %s", err.Error(), want)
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
