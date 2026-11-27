package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// renderModuleForTest 渲染一个 job 面单模块到 tempDir，作为 add-face 的基座。
func renderModuleForTest(t *testing.T, dir string) {
	t.Helper()
	opts := Options{
		Name:       "demo",
		Faces:      []Face{FaceJob},
		EcodeStart: 7,
		ModulesDir: dir,
	}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}
}

// TestAddFaceModuleMissing 模块不存在必须报错。
func TestAddFaceModuleMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := AddFace(AddFaceOptions{Module: "ghost", Face: FaceUser, ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestAddFaceFaceExists 面已存在（文件已生成）必须拒绝（Review Focus #1 同精神：不覆盖）。
func TestAddFaceFaceExists(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir)

	// 先补一次 user 面
	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceUser, ModulesDir: dir}); err != nil {
		t.Fatalf("首次补面失败: %v", err)
	}
	// 再补同面应拒绝
	err := AddFace(AddFaceOptions{Module: "demo", Face: FaceUser, ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("面已存在应报错，实际: %v", err)
	}
}

// TestAddFaceHTTPFace 补 HTTP 面：面包 + 能力包 + Register 登记 + import + 清单更新。
func TestAddFaceHTTPFace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir)

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceAdmin, ModulesDir: dir}); err != nil {
		t.Fatalf("补 admin 面失败: %v", err)
	}

	root := filepath.Join(dir, "demo")
	for _, rel := range []string{
		filepath.Join("adminapi", "main.go"),
		filepath.Join("internal", "service", "admin", "service.go"),
	} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("补面后应生成 %s: %v", rel, err)
		}
	}

	module, err := os.ReadFile(filepath.Join(root, "demo.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if !strings.Contains(src, "registry.RegisterRoutes(registry.PortAdmin, adminapi.Register)") {
		t.Errorf("Register 应登记 admin 面路由，实际:\n%s", src)
	}
	if !strings.Contains(src, "\"server-api/modules/demo/adminapi\"") {
		t.Errorf("应追加 adminapi import，实际:\n%s", src)
	}
	// 原有 job 登记不得丢失
	if !strings.Contains(src, "registry.RegisterJob(") {
		t.Errorf("补面不得抹掉既有 job 登记:\n%s", src)
	}
	if !strings.Contains(src, "NOTE: 新面/新任务的登记加在此处之前") {
		t.Errorf("NOTE 锚应保留（后续补面依赖）:\n%s", src)
	}
	// 补面登记必须插在释放链登记之前（NOTE 锚语义：释放链收尾）
	if strings.Index(src, "registry.RegisterRoutes(registry.PortAdmin") > strings.Index(src, "global.RegisterRelease") {
		t.Errorf("补面登记应插在释放链登记之前:\n%s", src)
	}

	// 清单应含 demo（重生成执行）
	manifest, err := os.ReadFile(filepath.Join(dir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "demo.Register()") {
		t.Errorf("清单应登记 demo:\n%s", manifest)
	}
}

// TestAddFaceConsumer 补 consumer 面：面包 + Register 登记 + bridgeHandler 适配器 + import。
func TestAddFaceConsumer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir)

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceConsumer, ModulesDir: dir}); err != nil {
		t.Fatalf("补 consumer 面失败: %v", err)
	}

	root := filepath.Join(dir, "demo")
	if _, err := os.Stat(filepath.Join(root, "consumer", "consumer.go")); err != nil {
		t.Errorf("应生成 consumer 面包: %v", err)
	}

	module, err := os.ReadFile(filepath.Join(root, "demo.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if !strings.Contains(src, "registry.RegisterConsumer(") {
		t.Errorf("Register 应登记 consumer:\n%s", src)
	}
	if !strings.Contains(src, "bridgeHandler(consumer.DemoHandler)") {
		t.Errorf("consumer 登记应引用 handler:\n%s", src)
	}
	if !strings.Contains(src, "func bridgeHandler(") {
		t.Errorf("bridgeHandler 适配器应追加:\n%s", src)
	}
	if !strings.Contains(src, "\"server-api/modules/demo/consumer\"") || !strings.Contains(src, "\"github.com/gomooth/pkg/mq\"") {
		t.Errorf("应追加 consumer 与 mq import:\n%s", src)
	}
}

// TestAddFaceJob 补 job 面：无新文件，Register 登记 job 任务与命令。
func TestAddFaceJob(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 基座：consumer 单面模块（无 job）
	opts := Options{Name: "demo", Faces: []Face{FaceConsumer}, EcodeStart: 7, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceJob, ModulesDir: dir}); err != nil {
		t.Fatalf("补 job 面失败: %v", err)
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "demo.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if !strings.Contains(src, "registry.RegisterJob(") {
		t.Errorf("应登记 job 任务:\n%s", src)
	}
	if !strings.Contains(src, "registry.RegisterCommand(") {
		t.Errorf("应登记命令:\n%s", src)
	}
	if !strings.Contains(src, "\"server-api/modules/demo/internal/core\"") {
		t.Errorf("应追加 core import:\n%s", src)
	}
	// job 登记 Run 引 core.RunDemo，而 core 包在基座已生成（Render 恒定骨架）
	if _, err := os.Stat(filepath.Join(dir, "demo", "internal", "core", "core.go")); err != nil {
		t.Errorf("core 包应已存在: %v", err)
	}
}

// TestAddFaceInvalidFace 非法面名报错。
func TestAddFaceInvalidFace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir)
	err := AddFace(AddFaceOptions{Module: "demo", Face: Face("grpc"), ModulesDir: dir})
	if err == nil {
		t.Error("非法面应报错")
	}
}

// TestAddFaceCommentedImportNotSkipped import 块内被注释掉的 import 行
// 不得让真实 import 追加被跳过（I1：注释误命中 → 报成功但不编译）。
func TestAddFaceCommentedImportNotSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir)

	// 模拟手改：import 块里留一行被注释掉的 consumer import
	path := filepath.Join(dir, "demo", "demo.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	patched := strings.Replace(string(data), "\t\"server-api/internal/global\"",
		"\t// \"server-api/modules/demo/consumer\"\n\n\t\"server-api/internal/global\"", 1)
	if patched == string(data) {
		t.Fatal("测试锚点未命中，检查基座渲染输出")
	}
	if err := os.WriteFile(path, []byte(patched), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceConsumer, ModulesDir: dir}); err != nil {
		t.Fatalf("补 consumer 面失败: %v", err)
	}
	module, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	// 真实（未注释）的 consumer import 必须存在
	if !hasRealImportLine(src, "server-api/modules/demo/consumer") {
		t.Errorf("注释行不得跳过真实 import 追加:\n%s", src)
	}
}

// hasRealImportLine 行级 import 判断（非注释、trimmed 等于带引号路径）。
func hasRealImportLine(src, imp string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if trimmed == `"`+imp+`"` {
			return true
		}
	}
	return false
}

// TestAddFaceJobRequiresCore 非 mooth 生成的模块（无 internal/core）补 job 面
// 必须报错（I1 附带：core.RunX 引用不存在的包）。
func TestAddFaceJobRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte("package handmade\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := AddFace(AddFaceOptions{Module: "handmade", Face: FaceJob, ModulesDir: dir})
	if err == nil {
		t.Fatal("无 internal/core 的模块补 job 面应报错")
	}
	if !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("错误应点名 internal/core 缺失，实际: %v", err)
	}
}
