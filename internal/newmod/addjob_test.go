package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAddJob happy path（user 面单基座——模块装配文件无 core import、无既有任务
// 登记，import 补齐路径）：产 internal/core/demo_cleanup.go 任务函数
// （RunDemoCleanup 骨架，自足仅 import context）；Register 登记块
// （Name/Spec/Run: core.RunDemoCleanup 委托）插任务分 kind 锚行之前，core import
// 行级补齐（context/log/slog 不补——登记块不引用，补了反而 unused import）。
func TestAddJob(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	skipped, err := AddJob(AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/10 * * * *", ModulesDir: dir})
	if err != nil {
		t.Fatalf("追加任务失败: %v", err)
	}
	if skipped {
		t.Errorf("无既有登记时不应报登记跳过")
	}

	root := filepath.Join(dir, "demo")

	// 1. core 任务文件：Run<Pascal> 骨架，自足仅 import context
	job, err := os.ReadFile(filepath.Join(root, "internal", "core", "demo_cleanup.go"))
	if err != nil {
		t.Fatalf("应生成 internal/core/demo_cleanup.go: %v", err)
	}
	jsrc := string(job)
	for _, want := range []string{
		"package core",
		`"context"`,
		"func RunDemoCleanup(ctx context.Context) error",
		"return nil",
	} {
		if !strings.Contains(jsrc, want) {
			t.Errorf("任务文件应含 %q:\n%s", want, jsrc)
		}
	}
	if strings.Contains(jsrc, "log/slog") {
		t.Errorf("任务文件应自足（仅 import context，不引 slog）:\n%s", jsrc)
	}

	// 2. Register 登记块：Name/Spec/Run 委托形态，插任务锚之前，core import 补齐
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	msrc := string(module)
	for _, want := range []string{
		"registry.RegisterJob(registry.Job{",
		`Name: "demo.cleanup",`,
		`Spec: "*/10 * * * *",`,
		"Run:  core.RunDemoCleanup,",
		"// demo.cleanup 定时任务：*/10 * * * *（业务入口在 internal/core）",
		`"server-api/modules/demo/internal/core"`,
	} {
		if !strings.Contains(msrc, want) {
			t.Errorf("Register 登记应含 %q:\n%s", want, msrc)
		}
	}
	if got := strings.Count(msrc, "registry.RegisterJob("); got != 1 {
		t.Errorf("任务登记应恰 1 处，实际 %d 处:\n%s", got, msrc)
	}
	// 登记块应插在任务分 kind 锚行之前
	if strings.Index(msrc, `Name: "demo.cleanup"`) > strings.Index(msrc, "// NOTE: 新任务登记加在此处之前") {
		t.Errorf("追加登记应插在任务锚行之前:\n%s", msrc)
	}
	// 既有装配内容不丢（V4 形态：迁移登记、Release 方法与 var Module 标记保留）
	for _, want := range []string{"registerMigration()", "func (m *module) Release(ctx context.Context) error", "var Module fwmod.IModule"} {
		if !strings.Contains(msrc, want) {
			t.Errorf("既有装配内容不得丢失 %q:\n%s", want, msrc)
		}
	}
}

// TestAddJobJobFaceBase job 面单基座（core import 与演示任务登记已在）：新登记
// 锚前积累（演示登记之后、任务锚之前），core import 不重复；追加第二个任务验证
// 按 name 标记各自独立插入、锚不重复。
func TestAddJobJobFaceBase(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if skipped, err := AddJob(AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/5 * * * *", ModulesDir: dir}); err != nil {
		t.Fatalf("追加任务失败: %v", err)
	} else if skipped {
		t.Errorf("无既有同名登记时不应报登记跳过")
	}

	root := filepath.Join(dir, "demo")
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	msrc := string(module)
	// 既有演示任务登记保留 + 新登记追加：恰 2 处
	if got := strings.Count(msrc, "registry.RegisterJob("); got != 2 {
		t.Errorf("任务登记应恰 2 处（面示例+追加），实际 %d 处:\n%s", got, msrc)
	}
	if !strings.Contains(msrc, `Name: "demo.simple"`) || !strings.Contains(msrc, "Run:  core.RunDemo,") {
		t.Errorf("既有演示任务登记不得丢失:\n%s", msrc)
	}
	// core import 不重复（恰 1 处）
	if got := strings.Count(msrc, `"server-api/modules/demo/internal/core"`); got != 1 {
		t.Errorf("core import 应恰 1 处，实际 %d 处:\n%s", got, msrc)
	}
	// 新登记在演示登记之后、任务锚之前（锚前积累）
	demoIdx := strings.Index(msrc, `Name: "demo.simple"`)
	newIdx := strings.Index(msrc, `Name: "demo.cleanup"`)
	anchorIdx := strings.Index(msrc, "// NOTE: 新任务登记加在此处之前")
	if demoIdx < 0 || newIdx < 0 || anchorIdx < 0 || demoIdx > newIdx || newIdx > anchorIdx {
		t.Errorf("新登记应在演示登记之后、任务锚之前:\n%s", msrc)
	}

	// 追加第二个任务：登记各自独立插入（按 name 标记），锚不重复
	if _, err := AddJob(AddJobOptions{Module: "demo", Name: "order.sync", Spec: "@daily", ModulesDir: dir}); err != nil {
		t.Fatalf("追加第二个任务失败: %v", err)
	}
	module2, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(module2), "registry.RegisterJob("); got != 3 {
		t.Errorf("三条任务登记应各自插入，实际 %d 处:\n%s", got, module2)
	}
	if got := strings.Count(string(module2), "// NOTE: 新任务登记加在此处之前"); got != 1 {
		t.Errorf("任务锚应恰 1 处，实际 %d 处:\n%s", got, module2)
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "core", "order_sync.go")); err != nil {
		t.Errorf("应生成 internal/core/order_sync.go: %v", err)
	}
}

// TestAddJobIdempotent 幂等：二次执行零新增——core 任务文件已存在即拒绝（模块
// 装配文件与任务文件字节不变）；任务文件被手删后重跑，登记以 Name: "<name>"
// 为标记跳过插入（不重复登记），文件重建；跳过即孤儿路径，skippedRegistration
// 如实上报 true（B5：命令层据此提示 Run 函数未被接线）。
func TestAddJobIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	opts := AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/10 * * * *", ModulesDir: dir}
	if skipped, err := AddJob(opts); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	} else if skipped {
		t.Errorf("首次追加不应报登记跳过")
	}

	modulePath := filepath.Join(dir, "demo", "module.go")
	jobPath := filepath.Join(dir, "demo", "internal", "core", "demo_cleanup.go")
	beforeModule, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	beforeJob, err := os.ReadFile(jobPath)
	if err != nil {
		t.Fatal(err)
	}

	// 二次执行：任务文件已存在即拒绝（零写入，两文件字节不变）
	_, err = AddJob(opts)
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("二次执行应报已存在，实际: %v", err)
	}
	afterModule, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	afterJob, err := os.ReadFile(jobPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeModule) != string(afterModule) || string(beforeJob) != string(afterJob) {
		t.Errorf("二次执行不得改动模块装配文件与任务文件")
	}

	// 登记标记幂等：手删任务文件后重跑——文件重建，登记不重复；孤儿路径
	// 上报 skippedRegistration=true（新生成的 Run 函数未被本次接线）
	if err := os.Remove(jobPath); err != nil {
		t.Fatal(err)
	}
	skipped, err := AddJob(opts)
	if err != nil {
		t.Fatalf("任务文件缺失时重跑应成功: %v", err)
	}
	if !skipped {
		t.Errorf("登记已存在（跳过插入）时应上报 skippedRegistration=true")
	}
	module, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(module), `Name: "demo.cleanup"`); got != 1 {
		t.Errorf(`Name: "demo.cleanup" 应恰 1 处，实际 %d 处:\n%s`, got, module)
	}
	if got := strings.Count(string(module), "registry.RegisterJob("); got != 2 {
		t.Errorf("任务登记应恰 2 处（面示例+追加），实际 %d 处:\n%s", got, module)
	}
	job, err := os.ReadFile(jobPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(job), "func RunDemoCleanup(") {
		t.Errorf("任务文件应重建:\n%s", job)
	}
}

// TestAddJobInvalidName 任务名格式非法（无点、单段、大写、尾点、空）报错。
func TestAddJobInvalidName(t *testing.T) {
	for _, name := range []string{"democleanup", "demo", "Demo.Cleanup", "demo.", ""} {
		_, err := AddJob(AddJobOptions{Module: "demo", Name: name, Spec: "*/10 * * * *", ModulesDir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "任务名") {
			t.Errorf("任务名 %q 应报错，实际: %v", name, err)
		}
	}
}

// TestAddJobSpecEmpty spec 为空报错（cron 语法不强校验——非空即可，
// 运行期 crontab 报错兜底）。
func TestAddJobSpecEmpty(t *testing.T) {
	_, err := AddJob(AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "", ModulesDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "spec") {
		t.Errorf("spec 为空应报错，实际: %v", err)
	}
}

// TestAddJobModuleMissing 模块不存在必须报错点名。
func TestAddJobModuleMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := AddJob(AddJobOptions{Module: "ghost", Name: "ghost.cleanup", Spec: "*/10 * * * *", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestAddJobRequiresCore 非 mooth 生成的模块（无 internal/core）追加任务必须
// 报错点名（任务函数落 core；对齐 TestAddFaceJobRequiresCore 先例；fixture 为
// V4 形态——先过 EnsureV4Module 门禁再触发 core 守卫）。
func TestAddJobRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte(v4StubSrc("handmade")), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := AddJob(AddJobOptions{Module: "handmade", Name: "handmade.cleanup", Spec: "*/10 * * * *", ModulesDir: dir})
	if err == nil {
		t.Fatal("无 internal/core 的模块追加任务应报错")
	}
	if !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("错误应点名 internal/core 缺失，实际: %v", err)
	}
}

// TestAddJobNamePrefixNoFalseMark 登记标记边界：追加 demo.cleanup.daily 时
// Name: "demo.cleanup" 不误命中已有登记（引号收尾天然带边界），两条登记各自
// 独立插入。
func TestAddJobNamePrefixNoFalseMark(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	for _, name := range []string{"demo.cleanup", "demo.cleanup.daily"} {
		if _, err := AddJob(AddJobOptions{Module: "demo", Name: name, Spec: "*/10 * * * *", ModulesDir: dir}); err != nil {
			t.Fatalf("追加任务 %s 失败: %v", name, err)
		}
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if got := strings.Count(src, "registry.RegisterJob("); got != 3 {
		t.Errorf("三条任务登记应各自插入，实际 %d 处:\n%s", got, src)
	}
	if !strings.Contains(src, `Name: "demo.cleanup",`) || !strings.Contains(src, `Name: "demo.cleanup.daily",`) {
		t.Errorf("两条登记应分别含 Name: \"demo.cleanup\" 与 Name: \"demo.cleanup.daily\":\n%s", src)
	}
}

// goldenAddJobDir add-job 定稿快照根（先例：goldenAddConsumerDir）。
var goldenAddJobDir = filepath.Join("..", "..", "testdata", "golden", "addjob")

// TestAddJobGolden 三场景对拍生成物（先例：TestAddProducerGolden）：happy——
// user 面单基座（core import 补齐路径）；jobface——job 面单基座（import 已在，
// 演示登记之后锚前积累）；idempotent——job 面单基座追加同名任务 demo.simple
// （登记已存在跳过插入，仅产任务文件）。三场景均二次执行 add-job（报已存在，
// 零新增直接折入树对拍）。
func TestAddJobGolden(t *testing.T) {
	cases := []struct {
		name  string
		faces []Face
		opts  AddJobOptions
	}{
		{"happy", []Face{FaceUser}, AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/10 * * * *"}},
		{"jobface", []Face{FaceJob}, AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/5 * * * *"}},
		{"idempotent", []Face{FaceJob}, AddJobOptions{Module: "demo", Name: "demo.simple", Spec: "*/15 * * * *"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Render(Options{Name: "demo", Faces: tc.faces, EcodeStart: 12, ModulesDir: dir}); err != nil {
				t.Fatalf("基座渲染失败: %v", err)
			}
			opts := tc.opts
			opts.ModulesDir = dir
			skipped, err := AddJob(opts)
			if err != nil {
				t.Fatalf("追加任务失败: %v", err)
			}
			if wantSkip := tc.name == "idempotent"; skipped != wantSkip {
				t.Errorf("登记跳过信号应 %v，实际 %v", wantSkip, skipped)
			}
			// 幂等折入对拍：二次执行报已存在（任务文件不覆盖），树零新增
			if _, err := AddJob(opts); err == nil || !strings.Contains(err.Error(), "已存在") {
				t.Fatalf("二次执行应报已存在，实际: %v", err)
			}
			assertTreeEqual(t, filepath.Join(goldenAddJobDir, tc.name), filepath.Join(dir, "demo"))
		})
	}
}

// TestAddJobLegacyModuleFileName 旧形态兼容（moduleFile 回退分支）：外部既有
// 模块（V3 以来的 <name>.go 装配文件）上 add-job 必须照常登记——module.go
// 优先、<name>.go 回退的双名定位承诺。
func TestAddJobLegacyModuleFileName(t *testing.T) {
	dir := t.TempDir()
	// 手工建旧形态模块树（<name>.go 为装配文件，含任务登记锚）
	root := filepath.Join(dir, "demo")
	if err := os.MkdirAll(filepath.Join(root, "internal", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	// v0.2.0 及以前的产物形态：V4 生命周期内容 + <name>.go 文件名
	legacy := `package demo

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
	"server-api/internal/registry"
)

var Module fwmod.IModule = &module{}

type module struct{}

func (m *module) Register() {
	// NOTE: 新任务登记加在此处之前
}

func (m *module) Release(ctx context.Context) error {
	return nil
}
`
	if err := os.WriteFile(filepath.Join(root, "demo.go"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	skipped, err := AddJob(AddJobOptions{Module: "demo", Name: "demo.cleanup", Spec: "*/10 * * * *", ModulesDir: dir})
	if err != nil {
		t.Fatalf("旧形态模块（demo.go）追加任务应走回退定位成功: %v", err)
	}
	if skipped {
		t.Errorf("无既有登记不应报跳过")
	}
	data, err := os.ReadFile(filepath.Join(root, "demo.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `Name: "demo.cleanup"`) {
		t.Errorf("旧形态装配文件应被登记写入:\n%s", data)
	}
}
