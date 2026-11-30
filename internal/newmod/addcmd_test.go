package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddCmd happy path（user 面单基座——模块装配文件无 core/log/slog import、
// 无既有命令登记，import 补齐路径）：产 internal/core/demo_simple.go 命令体
// 函数（RunDemoSimple 骨架，自足仅 import context，签名比 add-job 的 Run 多
// args 参数——-cmd.args 透传）；Register 登记块（Name + Run 闭包委托
// core.RunDemoSimple(ctx, args)，闭包内 slog.DebugContext 记 args——对齐
// module.go.tmpl 的 example-simple 形态）插命令分 kind 锚行之前，core/
// context/log/slog import 行级补齐（闭包引用三包；context 模板已在不重复）。
func TestAddCmd(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if _, err := AddCmd(AddCmdOptions{Module: "demo", Name: "demo-simple", ModulesDir: dir}); err != nil {
		t.Fatalf("追加命令失败: %v", err)
	}

	root := filepath.Join(dir, "demo")

	// 1. core 命令体文件：Run<Pascal>(ctx, args) 骨架，自足仅 import context
	cmd, err := os.ReadFile(filepath.Join(root, "internal", "core", "demo_simple.go"))
	if err != nil {
		t.Fatalf("应生成 internal/core/demo_simple.go: %v", err)
	}
	csrc := string(cmd)
	for _, want := range []string{
		"package core",
		`"context"`,
		"func RunDemoSimple(ctx context.Context, args map[string]string) error",
		"return nil",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("命令体文件应含 %q:\n%s", want, csrc)
		}
	}
	if strings.Contains(csrc, "log/slog") {
		t.Errorf("命令体文件应自足（仅 import context，不引 slog——闭包已记 args）:\n%s", csrc)
	}

	// 2. Register 登记块：闭包委托形态（slog.DebugContext + core.Run<Pascal>(ctx, args)）
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	msrc := string(module)
	for _, want := range []string{
		"registry.RegisterCommand(registry.Command{",
		`Name: "demo-simple",`,
		"Run: func(ctx context.Context, args map[string]string) error {",
		`slog.DebugContext(ctx, "demo-simple command", "args", args)`,
		"return core.RunDemoSimple(ctx, args)",
		`"server-api/modules/demo/internal/core"`,
		`"log/slog"`,
	} {
		if !strings.Contains(msrc, want) {
			t.Errorf("Register 登记应含 %q:\n%s", want, msrc)
		}
	}
	if got := strings.Count(msrc, "registry.RegisterCommand("); got != 1 {
		t.Errorf("命令登记应恰 1 处，实际 %d 处:\n%s", got, msrc)
	}
	// context 模板已在（V4 Release 方法 ctx 引用），补齐不得重复
	if got := strings.Count(msrc, `"context"`); got != 1 {
		t.Errorf(`"context" import 应恰 1 处，实际 %d 处:\n%s`, got, msrc)
	}
	// 登记块应插在命令分 kind 锚行之前
	if strings.Index(msrc, `Name: "demo-simple"`) > strings.Index(msrc, "// NOTE: 新命令登记加在此处之前") {
		t.Errorf("追加登记应插在命令锚行之前:\n%s", msrc)
	}
	// 既有装配内容不丢（V4 形态：迁移登记、Release 方法与 var Module 标记保留）
	for _, want := range []string{"registerMigration()", "func (m *module) Release(ctx context.Context) error", "var Module fwmod.IModule"} {
		if !strings.Contains(msrc, want) {
			t.Errorf("既有装配内容不得丢失 %q:\n%s", want, msrc)
		}
	}
}

// TestAddCmdNameSeparatorColon `:` 分隔符形态（lang:reload 先例）：标识符与
// 文件名把 `:` 归一为词界——RunDemoReload 落 internal/core/demo_reload.go。
func TestAddCmdNameSeparatorColon(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if _, err := AddCmd(AddCmdOptions{Module: "demo", Name: "demo:reload", ModulesDir: dir}); err != nil {
		t.Fatalf("追加命令失败: %v", err)
	}

	root := filepath.Join(dir, "demo")
	cmd, err := os.ReadFile(filepath.Join(root, "internal", "core", "demo_reload.go"))
	if err != nil {
		t.Fatalf("应生成 internal/core/demo_reload.go（`:` 归一 `_`）: %v", err)
	}
	if !strings.Contains(string(cmd), "func RunDemoReload(ctx context.Context, args map[string]string) error") {
		t.Errorf("命令体应含 RunDemoReload:\n%s", cmd)
	}
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	msrc := string(module)
	if !strings.Contains(msrc, `Name: "demo:reload"`) || !strings.Contains(msrc, "return core.RunDemoReload(ctx, args)") {
		t.Errorf("登记应含 Name: \"demo:reload\" 与 core.RunDemoReload 委托:\n%s", msrc)
	}
}

// TestAddCmdIdempotent 幂等：二次执行零新增——core 命令体文件已存在即拒绝
// （模块装配文件与命令体文件字节不变）；命令体文件被手删后重跑，登记以
// Name: "<name>" 为标记跳过插入（不重复登记），文件重建。
func TestAddCmdIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	opts := AddCmdOptions{Module: "demo", Name: "demo:reload", ModulesDir: dir}
	if _, err := AddCmd(opts); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	}

	modulePath := filepath.Join(dir, "demo", "module.go")
	cmdPath := filepath.Join(dir, "demo", "internal", "core", "demo_reload.go")
	beforeModule, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeCmd, err := os.ReadFile(cmdPath)
	if err != nil {
		t.Fatal(err)
	}

	// 二次执行：命令体文件已存在即拒绝（零写入，两文件字节不变）
	_, err = AddCmd(opts)
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("二次执行应报已存在，实际: %v", err)
	}
	afterModule, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	afterCmd, err := os.ReadFile(cmdPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeModule) != string(afterModule) || string(beforeCmd) != string(afterCmd) {
		t.Errorf("二次执行不得改动模块装配文件与命令体文件")
	}

	// 登记标记幂等：手删命令体文件后重跑——文件重建，登记不重复
	if err := os.Remove(cmdPath); err != nil {
		t.Fatal(err)
	}
	if _, err := AddCmd(opts); err != nil {
		t.Fatalf("命令体文件缺失时重跑应成功: %v", err)
	}
	module, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(module), `Name: "demo:reload"`); got != 1 {
		t.Errorf(`Name: "demo:reload" 应恰 1 处，实际 %d 处:\n%s`, got, module)
	}
	if got := strings.Count(string(module), "registry.RegisterCommand("); got != 2 {
		t.Errorf("命令登记应恰 2 处（面示例+追加），实际 %d 处:\n%s", got, module)
	}
	cmd, err := os.ReadFile(cmdPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cmd), "func RunDemoReload(") {
		t.Errorf("命令体文件应重建:\n%s", cmd)
	}
}

// TestAddCmdRegisterMarkSkip 登记标记跳过：job 面单基座追加与模板 example 命令
// 同名的 demo-simple（装配文件已含 Name: "demo-simple" 登记则跳过插入——幂等），
// 仅产命令体文件；RegisterCommand 仍恰 1 处（模板示例）。跳过即孤儿路径，须
// 上报 skippedRegistration=true（新生成的 Run 函数未被本次接线——命令层据此出
// 警告，对齐 TestAddJobRegisterMarkSkip 先例）。
func TestAddCmdRegisterMarkSkip(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	skipped, err := AddCmd(AddCmdOptions{Module: "demo", Name: "demo-simple", ModulesDir: dir})
	if err != nil {
		t.Fatalf("追加同名命令失败: %v", err)
	}
	if !skipped {
		t.Errorf("登记已存在（跳过插入）时应上报 skippedRegistration=true")
	}

	root := filepath.Join(dir, "demo")
	if _, err := os.Stat(filepath.Join(root, "internal", "core", "demo_simple.go")); err != nil {
		t.Fatalf("命令体文件应生成: %v", err)
	}
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(module), "registry.RegisterCommand("); got != 1 {
		t.Errorf("同名登记应跳过插入（仍恰 1 处模板示例），实际 %d 处:\n%s", got, module)
	}
	if !strings.Contains(string(module), `Name: "demo-simple"`) {
		t.Errorf("模板示例命令登记不得丢失:\n%s", module)
	}
}

// TestAddCmdInvalidName 命令名格式非法（无分隔符、单段、大写、尾分隔符、空、
// 数字开头段无法成标识符）报错。基座先渲染——1demo-sync 过正则但 Pascal 首段
// 数字非合法标识符，须走到标识符校验而非模块缺失报错。
func TestAddCmdInvalidName(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}
	for _, name := range []string{"demosimple", "demo", "Demo-Simple", "demo:", "", "1demo-sync"} {
		_, err := AddCmd(AddCmdOptions{Module: "demo", Name: name, ModulesDir: dir})
		if err == nil || !strings.Contains(err.Error(), "命令名") {
			t.Errorf("命令名 %q 应报错，实际: %v", name, err)
		}
	}
}

// TestAddCmdModuleMissing 模块不存在必须报错点名。
func TestAddCmdModuleMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := AddCmd(AddCmdOptions{Module: "ghost", Name: "ghost-sync", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestAddCmdRequiresCore 非 mooth 生成的模块（无 internal/core）追加命令必须
// 报错点名（命令体落 core；对齐 TestAddJobRequiresCore 先例；fixture 为 V4
// 形态——先过 EnsureV4Module 门禁再触发 core 守卫）。
func TestAddCmdRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte(v4StubSrc("handmade")), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := AddCmd(AddCmdOptions{Module: "handmade", Name: "handmade-sync", ModulesDir: dir})
	if err == nil {
		t.Fatal("无 internal/core 的模块追加命令应报错")
	}
	if !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("错误应点名 internal/core 缺失，实际: %v", err)
	}
}

// TestAddCmdNamePrefixNoFalseMark 登记标记边界：追加 demo-simplex 时
// Name: "demo-simple" 不误命中已有登记（引号收尾天然带边界），两条登记各自
// 独立插入。
func TestAddCmdNamePrefixNoFalseMark(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	for _, name := range []string{"demo-simple", "demo-simplex"} {
		if _, err := AddCmd(AddCmdOptions{Module: "demo", Name: name, ModulesDir: dir}); err != nil {
			t.Fatalf("追加命令 %s 失败: %v", name, err)
		}
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if got := strings.Count(src, "registry.RegisterCommand("); got != 2 {
		t.Errorf("两条命令登记应各自插入，实际 %d 处:\n%s", got, src)
	}
	if !strings.Contains(src, `Name: "demo-simple",`) || !strings.Contains(src, `Name: "demo-simplex",`) {
		t.Errorf("两条登记应分别含 Name: \"demo-simple\" 与 Name: \"demo-simplex\":\n%s", src)
	}
}

// TestAddCmdConsecutiveSeparatorName 连写分隔符名（fix round 1）：demo--simple /
// demo-_simple 与 demo-simple 切词一致（同文件 demo_simple.go、同符号
// RunDemoSimple）——第二次被「已存在」拒绝，不得产出 demo__simple.go 造成
// core 包跨文件双重声明（gofmt 门只做逐文件语法校验，捕获不了跨文件重复符号）。
func TestAddCmdConsecutiveSeparatorName(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if _, err := AddCmd(AddCmdOptions{Module: "demo", Name: "demo-simple", ModulesDir: dir}); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	}
	// 连写分隔符：TopicSnake 与 TopicPascal 切词一致 → 同文件同符号 → 拒绝
	for _, name := range []string{"demo--simple", "demo-_simple"} {
		_, err := AddCmd(AddCmdOptions{Module: "demo", Name: name, ModulesDir: dir})
		if err == nil || !strings.Contains(err.Error(), "已存在") {
			t.Errorf("连写名 %q 应报已存在（与 demo-simple 同文件同符号），实际: %v", name, err)
		}
	}
	// 不得产出连写蛇形文件（RunDemoSimple 跨文件双重声明）
	if _, err := os.Stat(filepath.Join(dir, "demo", "internal", "core", "demo__simple.go")); !os.IsNotExist(err) {
		t.Errorf("不得产出 demo__simple.go（切词分歧会致 core 包跨文件双重声明）")
	}
	// 连写名也不得产生第二条登记（拒绝发生在任何落盘之前）
	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo--simple", "demo-_simple"} {
		if strings.Contains(string(module), fmt.Sprintf("Name: %q", name)) {
			t.Errorf("连写名 %q 不得产生第二条登记:\n%s", name, module)
		}
	}
	// RunDemoSimple 恰 1 处（唯一文件内）
	cmd, err := os.ReadFile(filepath.Join(dir, "demo", "internal", "core", "demo_simple.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(cmd), "func RunDemoSimple("); got != 1 {
		t.Errorf("func RunDemoSimple 应恰 1 处，实际 %d 处:\n%s", got, cmd)
	}
}

// goldenAddCmdDir add-cmd 定稿快照根（先例：goldenAddJobDir）。
var goldenAddCmdDir = filepath.Join("..", "..", "testdata", "golden", "addcmd")

// TestAddCmdGolden 三场景对拍生成物（先例：TestAddJobGolden）：happy——
// user 面单基座（core/log/slog import 补齐路径）；jobface——job 面单基座
// （示例命令登记之后命令锚前积累，import 已在不重复）；idempotent——job 面
// 单基座追加与示例命令同名的 demo-simple（登记已含 Name 标记跳过插入，仅产
// 命令体文件）。三场景均二次执行 add-cmd（报已存在，零新增直接折入树对拍）。
func TestAddCmdGolden(t *testing.T) {
	cases := []struct {
		name  string
		faces []Face
		opts  AddCmdOptions
	}{
		{"happy", []Face{FaceUser}, AddCmdOptions{Module: "demo", Name: "demo-simple"}},
		{"jobface", []Face{FaceJob}, AddCmdOptions{Module: "demo", Name: "demo:reload"}},
		{"idempotent", []Face{FaceJob}, AddCmdOptions{Module: "demo", Name: "demo-simple"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Render(Options{Name: "demo", Faces: tc.faces, EcodeStart: 12, ModulesDir: dir}); err != nil {
				t.Fatalf("基座渲染失败: %v", err)
			}
			opts := tc.opts
			opts.ModulesDir = dir
			if _, err := AddCmd(opts); err != nil {
				t.Fatalf("追加命令失败: %v", err)
			}
			// 幂等折入对拍：二次执行报已存在（命令体文件不覆盖），树零新增
			if _, err := AddCmd(opts); err == nil || !strings.Contains(err.Error(), "已存在") {
				t.Fatalf("二次执行应报已存在，实际: %v", err)
			}
			assertTreeEqual(t, filepath.Join(goldenAddCmdDir, tc.name), filepath.Join(dir, "demo"))
		})
	}
}
