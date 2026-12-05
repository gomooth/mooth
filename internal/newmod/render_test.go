package newmod

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// goldenRenderDir 脚手架输出定稿快照根（Row 1 裁决：golden 由 mooth 维护，
// 锁渲染器输出漂移；与模板仓的一致性由端到端验收兜底）。
var goldenRenderDir = filepath.Join("..", "..", "testdata", "golden", "render")

// TestRenderGolden 渲染 example faces=job,consumer ecodeStart=14 的输出
// 必须与定稿快照逐字节一致（归一化：无，快照即该参数的渲染结果）。
func TestRenderGolden(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		Name:       "example",
		Faces:      []Face{FaceJob, FaceConsumer},
		EcodeStart: 14,
		ModulesDir: filepath.Join(dir, "modules"),
	}
	if err := Render(opts); err != nil {
		t.Fatalf("Render 失败: %v", err)
	}
	assertTreeEqual(t, filepath.Join(goldenRenderDir, "example"), filepath.Join(dir, "modules", "example"))
}

// TestRenderFaceComposition 面组合正确性（Row 2：Render 为面渲染组合器）：
// HTTP 面生成面包与 internal/service/<face>；job 面不生成子目录（登记在根包 Register）；
// consumer 面生成 consumer/<name>.go 处理器与 internal/core/topics.go 消息词汇表
// （B2 新形态：topic 常量落 core，登记引用 core.Topic<Title>）。
func TestRenderFaceComposition(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		Name:       "demo",
		Faces:      []Face{FaceUser, FaceAdmin, FaceConsumer},
		EcodeStart: 12,
		ModulesDir: filepath.Join(dir, "modules"),
	}
	if err := Render(opts); err != nil {
		t.Fatalf("Render 失败: %v", err)
	}
	root := filepath.Join(dir, "modules", "demo")

	mustExist := []string{
		"userapi", "adminapi", "consumer",
		filepath.Join("consumer", "demo.go"),
		filepath.Join("internal", "core", "topics.go"),
		filepath.Join("internal", "service", "user"),
		filepath.Join("internal", "service", "admin"),
		filepath.Join("internal", "core"),
		filepath.Join("internal", "model"),
		filepath.Join("internal", "dao"),
		filepath.Join("internal", "cache"),
		filepath.Join("internal", "attr"),
		filepath.Join("internal", "filter"),
		filepath.Join("internal", "ecode"),
		"langs",
		// 两语言词条（模板出厂全集 zh-CN/en-US；zh-HK 由使用方按需扩展）
		filepath.Join("langs", "zh-CN.json"),
		filepath.Join("langs", "en-US.json"),
		"README.md",
		"facade.go",
		"migrate.go",
		"module.go",
	}
	for _, rel := range mustExist {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("faces=user,admin,consumer 渲染应含 %s: %v", rel, err)
		}
	}

	mustNotExist := []string{
		"openapi",
		filepath.Join("consumer", "consumer.go"), // 旧形态（face_consumer.go.tmpl）已退役
		filepath.Join("internal", "service", "openapi"),
		filepath.Join("internal", "service", "job"),
		filepath.Join("internal", "service", "consumer"),
	}
	for _, rel := range mustNotExist {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("faces=user,admin,consumer 渲染不应含 %s", rel)
		}
	}

	// consumer 面登记引用 core 词汇表；Register 尾部带四条分 kind 锚（B3-B6 插入依赖）
	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Topic:  core.TopicDemo,",
		"Handle: mqhelper.BridgeHandler(consumer.DemoHandler),",
		"// NOTE: 新面登记加在此处之前",
		"// NOTE: 新任务登记加在此处之前",
		"// NOTE: 新命令登记加在此处之前",
		"// NOTE: 新消费者登记加在此处之前",
	} {
		if !bytes.Contains(module, []byte(want)) {
			t.Errorf("demo.go 应含 %q:\n%s", want, module)
		}
	}

	// topics.go 消息词汇表：Topic<Title> 常量 + topic 锚
	topics, err := os.ReadFile(filepath.Join(root, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"const TopicDemo = \"demo\"",
		"// NOTE: 新 topic 常量加在此处之前",
	} {
		if !bytes.Contains(topics, []byte(want)) {
			t.Errorf("topics.go 应含 %q:\n%s", want, topics)
		}
	}
}

// TestRenderRefusesExisting 目标目录已存在必须拒绝（Review Focus #1 不覆盖）。
func TestRenderRefusesExisting(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: filepath.Join(dir, "modules")}
	if err := Render(opts); err == nil {
		t.Fatal("目标模块目录已存在时 Render 应报错")
	}
}

// TestRenderEcodeAutoAssign ecode-start=0 时自动扫描分配（M1 fixture：
// example 14xxx + account 11xxx + audit 12xxx + system 13xxx（系统域入列）→ 下一空段 15）。
func TestRenderEcodeAutoAssign(t *testing.T) {
	dir := t.TempDir()
	golden := filepath.Join("..", "..", "testdata", "golden", "modules")
	if err := copyTree(golden, filepath.Join(dir, "modules")); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "demo", Faces: []Face{FaceJob}, ModulesDir: filepath.Join(dir, "modules")}
	if err := Render(opts); err != nil {
		t.Fatalf("自动分配号段渲染失败: %v", err)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "modules", "demo", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(readme, []byte("ecode: 15xxx")) {
		t.Errorf("自动分配应为 15xxx 号段，README 实际:\n%s", readme)
	}
}

// assertTreeEqual 递归对比两棵树（文件集合 + 逐字节内容），差异即报错。
func assertTreeEqual(t *testing.T, wantDir, gotDir string) {
	t.Helper()

	wantFiles := walkFiles(t, wantDir)
	gotFiles := walkFiles(t, gotDir)

	wantSet := map[string]bool{}
	for _, rel := range wantFiles {
		wantSet[rel] = true
	}
	for _, rel := range wantFiles {
		want, err := os.ReadFile(filepath.Join(wantDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(gotDir, rel))
		if err != nil {
			t.Errorf("渲染输出缺失 %s", rel)
			continue
		}
		if string(want) != string(got) {
			t.Errorf("渲染输出与 golden 不一致: %s\n--- golden ---\n%s\n--- 渲染 ---\n%s", rel, want, got)
		}
	}
	for _, rel := range gotFiles {
		if !wantSet[rel] {
			t.Errorf("渲染输出多出文件 %s", rel)
		}
	}
}

// walkFiles 收集目录树内全部文件的相对路径（正斜杠）。
func walkFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s 失败: %v", dir, err)
	}
	return files
}

// copyTree 递归复制目录树（测试搭建用）。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// TestGuardCallFaceDir GuardCall 单一权威导出（改自 6）：面目录 →
// facade guard 调用串，与 httpFaces 模板接线同源——genapi 门禁报错示例
// 引用它，防两处字符串漂移（guardCall 错拼事故的根因闭环）。
func TestGuardCallFaceDir(t *testing.T) {
	cases := []struct{ faceDir, want string }{
		{"userapi", "account.Facade.UserGuard()"},
		{"adminapi", "account.Facade.AdminGuard()"},
		{"openapi", "account.Facade.OpenapiAuth()"},
		{"unknown", ""}, // 未知面返回空串（调用方上游白名单已拦，防御性）
	}
	for _, c := range cases {
		if got := GuardCall(c.faceDir); got != c.want {
			t.Errorf("GuardCall(%q) = %q, 期望 %q", c.faceDir, got, c.want)
		}
	}
}
