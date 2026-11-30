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
		EcodeStart: 12,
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

	module, err := os.ReadFile(filepath.Join(root, "module.go"))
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
	if !strings.Contains(src, "NOTE: 新面登记加在此处之前") {
		t.Errorf("kind 锚应保留（后续补面依赖）:\n%s", src)
	}
	// 补面登记必须插在 registerMigration() 之前（V4 方法体尾段语义：迁移收尾）
	if strings.Index(src, "registry.RegisterRoutes(registry.PortAdmin") > strings.Index(src, "registerMigration()") {
		t.Errorf("补面登记应插在 registerMigration() 之前:\n%s", src)
	}

	// 清单应含 demo（重生成执行：V4 形态经 var Module 切片装配）
	manifest, err := os.ReadFile(filepath.Join(dir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "demo.Module,") {
		t.Errorf("清单应登记 demo:\n%s", manifest)
	}
}

// TestAddFaceConsumer 补 consumer 面（B2 新形态）：consumer/<name>.go 处理器 +
// internal/core/topics.go 词汇表 + Register 登记（Topic 引 core.Topic<Title>、
// Handle 经 mqhelper.BridgeHandler 平台适配器）+ import。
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
	if _, err := os.Stat(filepath.Join(root, "consumer", "demo.go")); err != nil {
		t.Errorf("应生成 consumer/demo.go 处理器: %v", err)
	}
	topicsPath := filepath.Join(root, "internal", "core", "topics.go")
	if _, err := os.Stat(topicsPath); err != nil {
		t.Errorf("应生成 internal/core/topics.go 词汇表: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "consumer", "consumer.go")); err == nil {
		t.Errorf("旧形态 consumer/consumer.go 不应再生成")
	}
	topics, err := os.ReadFile(topicsPath)
	if err == nil {
		if !strings.Contains(string(topics), "const TopicDemo = \"demo\"") {
			t.Errorf("topics.go 应含 TopicDemo 常量:\n%s", topics)
		}
		if !strings.Contains(string(topics), "// NOTE: 新 topic 常量加在此处之前") {
			t.Errorf("topics.go 应含 topic 锚:\n%s", topics)
		}
	}

	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if !strings.Contains(src, "registry.RegisterConsumer(") {
		t.Errorf("Register 应登记 consumer:\n%s", src)
	}
	if !strings.Contains(src, "Topic:  core.TopicDemo,") {
		t.Errorf("consumer 登记应引用 core.TopicDemo:\n%s", src)
	}
	if !strings.Contains(src, "mqhelper.BridgeHandler(consumer.DemoHandler)") {
		t.Errorf("consumer 登记应引用 handler:\n%s", src)
	}
	if strings.Contains(src, "func bridgeHandler(") {
		t.Errorf("模块不得自带局部 bridgeHandler（已上收 mqhelper 平台适配器）:\n%s", src)
	}
	if !strings.Contains(src, "\"server-api/modules/demo/consumer\"") || !strings.Contains(src, "\"server-api/internal/mqhelper\"") || !strings.Contains(src, "\"server-api/modules/demo/internal/core\"") {
		t.Errorf("应追加 consumer、core 与 mqhelper import:\n%s", src)
	}
	// consumer 登记应插在分 kind 锚行之前（registerMigration 之前、释放链收尾语义）
	if strings.Index(src, "registry.RegisterConsumer(") > strings.Index(src, "// NOTE: 新消费者登记加在此处之前") {
		t.Errorf("consumer 登记应插在 kind 锚行之前:\n%s", src)
	}
}

// TestAddFaceJob 补 job 面：无新文件，Register 登记 job 任务与命令。
func TestAddFaceJob(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 基座：consumer 单面模块（无 job；consumer 面自带 core 词汇表与 core import）
	opts := Options{Name: "demo", Faces: []Face{FaceConsumer}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceJob, ModulesDir: dir}); err != nil {
		t.Fatalf("补 job 面失败: %v", err)
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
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
	if !strings.Contains(src, "Run:  core.RunDemo,") {
		t.Errorf("job 登记应委托 core.RunDemo:\n%s", src)
	}
	if !strings.Contains(src, "\"server-api/modules/demo/internal/core\"") {
		t.Errorf("应追加 core import:\n%s", src)
	}
	// job 登记 Run 引 core.RunDemo，而 core 包在基座已生成（Render 恒定骨架）
	if _, err := os.Stat(filepath.Join(dir, "demo", "internal", "core", "core.go")); err != nil {
		t.Errorf("core 包应已存在: %v", err)
	}
	// job 登记应插在「新任务」kind 锚行之前
	if strings.Index(src, "registry.RegisterJob(") > strings.Index(src, "// NOTE: 新任务登记加在此处之前") {
		t.Errorf("job 登记应插在 kind 锚行之前:\n%s", src)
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

	// 模拟手改：import 块里留一行被注释掉的 consumer import（V4 基座的 registry
	// import 行前插）
	path := filepath.Join(dir, "demo", "module.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	patched := strings.Replace(string(data), "\t\"server-api/internal/registry\"",
		"\t// \"server-api/modules/demo/consumer\"\n\n\t\"server-api/internal/registry\"", 1)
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
// 必须报错（I1 附带：core.RunX 引用不存在的包；fixture 为 V4 形态——先过
// EnsureV4Module 门禁再触发 core 守卫）。
func TestAddFaceJobRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte(v4StubSrc("handmade")), 0o644); err != nil {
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

// TestInsertBeforeAnchor 插入回退链（Review Focus #2：锚缺失走回退链）：
// 首命中 kind 锚行前 → 旧单锚行前 → V4 Register 方法（module 接收者）声明行后 →
// 都无报错。V3 包级 `func Register() {` 形态不再回退命中（EnsureV4Module 前置
// 拒绝后不共存）。注释化的锚（`// // NOTE: ...`）不得误命中（I1 同精神，行级
// trimmed 前缀匹配）。
func TestInsertBeforeAnchor(t *testing.T) {
	block := "\tregistry.RegisterJob(registry.Job{\n\t\tRun: core.RunDemo,\n\t})\n\n"

	t.Run("kind 锚行前", func(t *testing.T) {
		src := "func (m *module) Register() {\n\tregisterMigration()\n\n\t// NOTE: 新任务登记加在此处之前\n}\n"
		out, err := insertBeforeAnchor(src, block, anchorJob)
		if err != nil {
			t.Fatal(err)
		}
		if idxBlock, idxAnchor := strings.Index(out, "RegisterJob"), strings.Index(out, "// NOTE: 新任务登记加在此处之前"); idxBlock > idxAnchor || idxBlock < 0 {
			t.Errorf("登记块应插在 kind 锚行之前:\n%s", out)
		}
	})

	t.Run("旧单锚回退（含尾注）", func(t *testing.T) {
		src := "func (m *module) Register() {\n\tregisterMigration()\n\n\t// NOTE: 新面/新任务的登记加在此处之前（保持释放链登记收尾）\n}\n"
		out, err := insertBeforeAnchor(src, block, anchorJob)
		if err != nil {
			t.Fatal(err)
		}
		if idxBlock, idxAnchor := strings.Index(out, "RegisterJob"), strings.Index(out, "// NOTE: 新面/新任务的登记"); idxBlock > idxAnchor || idxBlock < 0 {
			t.Errorf("kind 锚缺失时应回退到旧单锚行前:\n%s", out)
		}
	})

	t.Run("注释化锚不误命中", func(t *testing.T) {
		// 注释化的 kind 锚必须被跳过 → 回退命中后面的旧单锚（块插在两锚之间之后）
		src := "func (m *module) Register() {\n\t// // NOTE: 新任务登记加在此处之前\n\n\t// NOTE: 新面/新任务的登记加在此处之前\n}\n"
		out, err := insertBeforeAnchor(src, block, anchorJob)
		if err != nil {
			t.Fatal(err)
		}
		idxComment := strings.Index(out, "// // NOTE: 新任务登记加在此处之前")
		idxBlock := strings.Index(out, "RegisterJob")
		if idxBlock < idxComment || idxBlock < 0 {
			t.Errorf("注释化的锚不得命中（块应在注释行之后、旧单锚之前）:\n%s", out)
		}
	})

	t.Run("Register 方法行后回退", func(t *testing.T) {
		src := "func (m *module) Register() {\n\tregisterMigration()\n}\n"
		out, err := insertBeforeAnchor(src, block, anchorConsumer)
		if err != nil {
			t.Fatal(err)
		}
		idxFunc, idxBlock, idxMigrate := strings.Index(out, "func (m *module) Register() {"), strings.Index(out, "RegisterJob"), strings.Index(out, "registerMigration()")
		if idxBlock < idxFunc || idxBlock > idxMigrate || idxBlock < 0 {
			t.Errorf("锚全缺时应插在 Register 方法体首:\n%s", out)
		}
	})

	t.Run("V3 包级函数形态不回退", func(t *testing.T) {
		// V3 包级 func Register() 形态已被各 add* 入口的 EnsureV4Module 前置拒绝，
		// 回退链不再兼容命中（不共存）——锚全缺时直接报错
		src := "func Register() {\n\tregisterMigration()\n}\n"
		if _, err := insertBeforeAnchor(src, block, anchorConsumer); err == nil {
			t.Error("V3 包级 Register 函数形态不应回退命中（前置拒绝后不共存），应报错")
		}
	})

	t.Run("无锚无 Register 报错", func(t *testing.T) {
		if _, err := insertBeforeAnchor("package demo\n", block, anchorJob); err == nil {
			t.Error("无锚点也无 Register 方法应报错")
		}
	})
}

// TestAddFaceConsumerTopicsNotOverwritten topics.go 已存在（含手写常量）时
// 补 consumer 面必须跳过渲染不覆盖（skipIfExists 守卫；B3-B6 的追加式生成依赖）；
// 但已存在而缺模块演示常量 Topic<Title> 时经 AppendTopicConst 锚前追加（B3 回接：
// 闭合「已存在缺常量 → 登记红引用」边界），手写内容原样保留。
func TestAddFaceConsumerTopicsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderModuleForTest(t, dir) // job 基座（无 topics.go）

	topicsPath := filepath.Join(dir, "demo", "internal", "core", "topics.go")
	handwritten := "package core\n\n// TopicCustom 手写常量\nconst TopicCustom = \"custom\"\n\n// NOTE: 新 topic 常量加在此处之前\n"
	if err := os.WriteFile(topicsPath, []byte(handwritten), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceConsumer, ModulesDir: dir}); err != nil {
		t.Fatalf("补 consumer 面失败: %v", err)
	}
	got, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(got)
	// 手写内容不得覆盖丢失（skipIfExists 守卫：不整文件重渲染）
	if !strings.Contains(src, `const TopicCustom = "custom"`) {
		t.Errorf("手写常量 TopicCustom 不得被覆盖:\n%s", src)
	}
	if !strings.Contains(src, "// TopicCustom 手写常量") {
		t.Errorf("手写注释不得被覆盖:\n%s", src)
	}
	// 缺 TopicDemo 时回接追加（登记引用 core.TopicDemo，常量必须在）
	if !strings.Contains(src, `const TopicDemo = "demo"`) {
		t.Errorf("已存在缺模块常量时应回接追加 TopicDemo:\n%s", src)
	}
	if !strings.Contains(src, "// NOTE: 新 topic 常量加在此处之前") {
		t.Errorf("topic 锚应保留:\n%s", src)
	}
	if strings.Index(src, "const TopicDemo") > strings.Index(src, "// NOTE: 新 topic 常量加在此处之前") {
		t.Errorf("回接常量应插在 topic 锚行之前:\n%s", src)
	}
	// 面文件本体仍应生成（skipIfExists 只守卫 topics.go）
	if _, err := os.Stat(filepath.Join(dir, "demo", "consumer", "demo.go")); err != nil {
		t.Errorf("consumer/demo.go 应正常生成: %v", err)
	}
}

// TestAddFaceRerunNotDuplicated 二次补同面必须被拒（幂等：不重复插入登记，
// Review Focus #1 同精神）：consumer 面看目录、job 面看 Register 登记痕迹。
func TestAddFaceRerunNotDuplicated(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 基座：consumer 单面模块，补 job 后重补 job
	opts := Options{Name: "demo", Faces: []Face{FaceConsumer}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}
	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceJob, ModulesDir: dir}); err != nil {
		t.Fatalf("首次补 job 面失败: %v", err)
	}
	if err := AddFace(AddFaceOptions{Module: "demo", Face: FaceJob, ModulesDir: dir}); err == nil {
		t.Error("二次补 job 面应被拒绝")
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(module), "registry.RegisterJob("); got != 1 {
		t.Errorf("job 登记应恰有 1 处，实际 %d 处:\n%s", got, module)
	}
	if got := strings.Count(string(module), "registry.RegisterConsumer("); got != 1 {
		t.Errorf("consumer 登记应恰有 1 处，实际 %d 处:\n%s", got, module)
	}
}
