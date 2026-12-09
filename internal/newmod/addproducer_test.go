package newmod

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// topicConstRe topics.go 词汇表常量声明行（const <名> = "<topic>"）。
var topicConstRe = regexp.MustCompile(`(?m)^const (Topic\w+) = "([^"]*)"$`)

// topicConsts 词汇表内的常量名，按出现先后。
func topicConsts(topics string) []string {
	var names []string
	for _, m := range topicConstRe.FindAllStringSubmatch(topics, -1) {
		names = append(names, m[1])
	}
	return names
}

// readTopics 读取模块的 internal/core/topics.go。
func readTopics(t *testing.T, dir, module string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, module, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatalf("应存在 internal/core/topics.go: %v", err)
	}
	return string(data)
}

// assertOnlyTopicConst 词汇表只含指定常量与追加锚。
func assertOnlyTopicConst(t *testing.T, topics string, want ...string) {
	t.Helper()
	if got := topicConsts(topics); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("词汇表常量应为 %v，实际 %v:\n%s", want, got, topics)
	}
	if !strings.Contains(topics, "// NOTE: 新 topic 常量加在此处之前") {
		t.Errorf("词汇表应保留追加锚:\n%s", topics)
	}
}

// TestAddProducer happy path（consumer 面单基座，topics.go 已含模块演示常量与锚）：
// 产 internal/core/producer.go 薄发送函数（PublishDemoEvents 引 TopicDemoEvents、
// mqhelper/xerror/context import 齐备；函数插 producer 锚行之前、锚在 imports 块之后
// ——镜像 qst example 布局的跨仓契约）；topics.go 锚前追加常量（既有常量与锚保留
// 不重复）；Register 零改动（生产端无登记）。追加第二 topic 验证积累形态（插入序、
// 单锚、常量各一）。
func TestAddProducer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	modulePath := filepath.Join(dir, "demo", "module.go")
	moduleBefore, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加生产者失败: %v", err)
	}

	root := filepath.Join(dir, "demo")

	producer, err := os.ReadFile(filepath.Join(root, "internal", "core", "producer.go"))
	if err != nil {
		t.Fatalf("应生成 internal/core/producer.go: %v", err)
	}
	src := string(producer)
	for _, want := range []string{
		"func PublishDemoEvents(ctx context.Context, data []byte) error",
		"producer, err := mqhelper.GetProducer()",
		"return xerror.Wrap(producer.Produce(ctx, TopicDemoEvents, data)",
		`"context"`,
		`"server-api/internal/mqhelper"`,
		`"github.com/gomooth/xerror"`,
		"// NOTE: 新发送函数加在此处之前",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("producer.go 应含 %q:\n%s", want, src)
		}
	}
	// 锚点几何（跨仓契约，A1 已定）：发送函数插锚行之前；锚在 imports 块之后
	if fi, ai := strings.Index(src, "func PublishDemoEvents"), strings.Index(src, "// NOTE: 新发送函数加在此处之前"); fi < 0 || ai < 0 || fi > ai {
		t.Errorf("发送函数应插在 producer 锚行之前:\n%s", src)
	}
	if ai, ii := strings.Index(src, "// NOTE: 新发送函数加在此处之前"), strings.LastIndex(src, `"github.com/gomooth/xerror"`); ai < ii {
		t.Errorf("producer 锚应在 imports 块之后（镜像 qst example 布局）:\n%s", src)
	}

	topics, err := os.ReadFile(filepath.Join(root, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	tp := string(topics)
	if got := strings.Count(tp, `const TopicDemoEvents = "demo.events"`); got != 1 {
		t.Errorf("TopicDemoEvents 常量应恰 1 处，实际 %d 处:\n%s", got, tp)
	}
	for _, want := range []string{
		`const TopicDemo = "demo"`,  // 既有演示常量不丢
		"// NOTE: 新 topic 常量加在此处之前", // topic 锚保留
	} {
		if !strings.Contains(tp, want) {
			t.Errorf("topics.go 应含 %q:\n%s", want, tp)
		}
	}

	// Register 零改动（生产端无登记）
	moduleAfter, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(moduleBefore) != string(moduleAfter) {
		t.Errorf("add-producer 不得改动模块装配文件:\n--- 前 ---\n%s\n--- 后 ---\n%s", moduleBefore, moduleAfter)
	}

	// 追加第二 topic：函数按插入序积累、单锚、常量各一
	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "order.created", ModulesDir: dir}); err != nil {
		t.Fatalf("追加第二个生产者失败: %v", err)
	}
	producer2, err := os.ReadFile(filepath.Join(root, "internal", "core", "producer.go"))
	if err != nil {
		t.Fatal(err)
	}
	src2 := string(producer2)
	if fi, si := strings.Index(src2, "func PublishDemoEvents"), strings.Index(src2, "func PublishOrderCreated"); fi < 0 || si < 0 || fi > si {
		t.Errorf("发送函数应按插入序积累（DemoEvents 在前）:\n%s", src2)
	}
	if got := strings.Count(src2, "// NOTE: 新发送函数加在此处之前"); got != 1 {
		t.Errorf("producer 锚应恰 1 处，实际 %d 处:\n%s", got, src2)
	}
	if got := strings.Count(src2, "mqhelper.GetProducer()"); got != 2 {
		t.Errorf("两个发送函数应各引一次 GetProducer，实际 %d 处:\n%s", got, src2)
	}
	topics2, err := os.ReadFile(filepath.Join(root, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(topics2), `const TopicOrderCreated = "order.created"`); got != 1 {
		t.Errorf("TopicOrderCreated 常量应恰 1 处，实际 %d 处:\n%s", got, topics2)
	}
	moduleFinal, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(moduleBefore) != string(moduleFinal) {
		t.Errorf("追加生产者始终不得改动模块装配文件:\n%s", moduleFinal)
	}
}

// TestAddProducerNoDemoConstant 模块没有消费者面、尚无词汇表时追加生产者：
// 新建的 topics.go 只含与 --topic 对应的常量。以模块名命名的演示常量
// TopicDemo 只在消费者面有用（模块装配文件登记消费者示例时引用），没有
// 消费者面的模块里无人引用，不生成。
func TestAddProducerNoDemoConstant(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceUser}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加生产者失败: %v", err)
	}

	topics := readTopics(t, dir, "demo")
	assertOnlyTopicConst(t, topics, "TopicDemoEvents")
	if !strings.Contains(topics, `const TopicDemoEvents = "demo.events"`) {
		t.Errorf("词汇表应含 topic 常量:\n%s", topics)
	}
}

// TestAddProducerConstReuse 常量已存在复用：先 add-consumer 同 topic
// （TopicDemoEvents 已落词汇表），再 add-producer——topics.go 零改动
// （常量不重复），producer.go 引用既有常量。
func TestAddProducerConstReuse(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("前置 add-consumer 失败: %v", err)
	}
	topicsPath := filepath.Join(dir, "demo", "internal", "core", "topics.go")
	topicsBefore, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加生产者失败: %v", err)
	}

	topicsAfter, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(topicsBefore) != string(topicsAfter) {
		t.Errorf("常量已存在时 topics.go 应零改动（复用不重复）:\n--- 前 ---\n%s\n--- 后 ---\n%s", topicsBefore, topicsAfter)
	}

	producer, err := os.ReadFile(filepath.Join(dir, "demo", "internal", "core", "producer.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(producer), "func PublishDemoEvents(") || !strings.Contains(string(producer), "TopicDemoEvents") {
		t.Errorf("producer.go 应含引用既有常量的 PublishDemoEvents:\n%s", producer)
	}
}

// TestAddProducerIdempotent 幂等：二次执行零新增——producer.go/topics.go/模块装配
// 文件全部字节不变（Publish 已存在跳过、常量已存在跳过）。job 面单基座同时覆盖
// topics.go/producer.go 均经模板新建的 fresh 路径。
func TestAddProducerIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	}

	snapshot := map[string]string{}
	for _, rel := range []string{
		filepath.Join("internal", "core", "producer.go"),
		filepath.Join("internal", "core", "topics.go"),
		"module.go",
	} {
		data, err := os.ReadFile(filepath.Join(dir, "demo", rel))
		if err != nil {
			t.Fatal(err)
		}
		snapshot[rel] = string(data)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("二次执行应幂等成功: %v", err)
	}
	for rel, want := range snapshot {
		got, err := os.ReadFile(filepath.Join(dir, "demo", rel))
		if err != nil {
			t.Fatal(err)
		}
		if want != string(got) {
			t.Errorf("二次执行不得改动 %s:\n--- 前 ---\n%s\n--- 后 ---\n%s", rel, want, got)
		}
	}
}

// TestAddProducerModuleMissing 模块不存在必须报错点名。
func TestAddProducerModuleMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := AddProducer(AddProducerOptions{Module: "ghost", Topic: "demo.events", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestAddProducerRequiresCore 非 mooth 生成的模块（无 internal/core）追加生产者
// 必须报错点名（发送函数落 core；对齐 TestAddFaceJobRequiresCore 先例；fixture
// 为 V4 形态——先过 EnsureV4Module 门禁再触发 core 守卫）。
func TestAddProducerRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte(v4StubSrc("handmade")), 0o644); err != nil {
		t.Fatal(err)
	}

	err := AddProducer(AddProducerOptions{Module: "handmade", Topic: "demo.events", ModulesDir: dir})
	if err == nil {
		t.Fatal("无 internal/core 的模块追加生产者应报错")
	}
	if !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("错误应点名 internal/core 缺失，实际: %v", err)
	}
}

// TestAddProducerInvalidTopic topic 含非法字符（大写/空格/空）报错。
func TestAddProducerInvalidTopic(t *testing.T) {
	for _, topic := range []string{"Demo.Events", "demo events", ""} {
		err := AddProducer(AddProducerOptions{Module: "demo", Topic: topic, ModulesDir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "topic") {
			t.Errorf("topic %q 应报错，实际: %v", topic, err)
		}
	}
}

// TestAddProducerInvalidEngine 非法引擎报错（校验先行，模块存在与否不影响）。
func TestAddProducerInvalidEngine(t *testing.T) {
	err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", Engine: "pulsar", ModulesDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "pulsar") {
		t.Errorf("非法引擎应报错并点名，实际: %v", err)
	}
}

// TestAddProducerNoAnchorHandwritten 手写 producer.go 无锚：imports 按需补齐、
// 函数落文件尾（AppendTopicConst 同精神，不破坏既有内容）。
func TestAddProducerNoAnchorHandwritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	producerPath := filepath.Join(dir, "demo", "internal", "core", "producer.go")
	handwritten := "package core\n\nimport (\n\t\"context\"\n)\n\nfunc waitSomething(ctx context.Context) error { return nil }\n"
	if err := os.WriteFile(producerPath, []byte(handwritten), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := AddProducer(AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("无锚手写文件追加失败: %v", err)
	}
	got, err := os.ReadFile(producerPath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(got)
	for _, want := range []string{
		"func waitSomething(ctx context.Context) error { return nil }",
		`"server-api/internal/mqhelper"`,
		`"github.com/gomooth/xerror"`,
		"func PublishDemoEvents(",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("无锚路径应保留手写内容并补齐 import 与函数: 缺 %q:\n%s", want, src)
		}
	}
}

// goldenAddProducerDir add-producer 定稿快照根（先例：goldenAddConsumerDir）。
var goldenAddProducerDir = filepath.Join("..", "..", "testdata", "golden", "addproducer")

// TestAddProducerGolden 两场景对拍生成物（先例：TestAddConsumerGolden）：fresh——
// job 面单基座（topics.go/producer.go 均经模板新建）；reuse——consumer 面单基座
// 先 add-consumer 同 topic（常量已存在复用路径）。两场景均二次执行 add-producer
// （幂等零新增直接折入树对拍）。
func TestAddProducerGolden(t *testing.T) {
	cases := []struct {
		name  string
		faces []Face
		reuse bool // true: 先 add-consumer 同 topic（常量已存在复用）
	}{
		{"fresh", []Face{FaceJob}, false},
		{"reuse", []Face{FaceConsumer}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Render(Options{Name: "demo", Faces: tc.faces, EcodeStart: 12, ModulesDir: dir}); err != nil {
				t.Fatalf("基座渲染失败: %v", err)
			}
			if tc.reuse {
				if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
					t.Fatalf("前置 add-consumer 失败: %v", err)
				}
			}
			opts := AddProducerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}
			if err := AddProducer(opts); err != nil {
				t.Fatalf("追加生产者失败: %v", err)
			}
			if err := AddProducer(opts); err != nil {
				t.Fatalf("二次执行应幂等成功: %v", err)
			}
			assertTreeEqual(t, filepath.Join(goldenAddProducerDir, tc.name), filepath.Join(dir, "demo"))
		})
	}
}
