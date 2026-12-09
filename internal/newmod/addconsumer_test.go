package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// renderConsumerBaseForTest 渲染一个 consumer 单面模块到 dir，作为 add-consumer 的基座
// （topics.go 词汇表已含模块演示常量 TopicDemo 与 topic 锚）。
func renderConsumerBaseForTest(t *testing.T, dir string) {
	t.Helper()
	opts := Options{Name: "demo", Faces: []Face{FaceConsumer}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}
}

// TestAddConsumer happy path（redis 缺省引擎、consumer 面单基座）：
// 产 consumer/<snake>.go 处理器（含 <Pascal>Handler）；topics.go 锚前追加
// Topic<Pascal> 常量（既有常量与锚保留）；Register 登记块（Engine/Topic:
// core.Topic<Pascal>/Handle: mqhelper.BridgeHandler(consumer.<Pascal>Handler)）插
// 分 kind 锚行之前，imports 补齐（mqhelper 平台适配器，模块不自带桥）。
func TestAddConsumer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加消费者失败: %v", err)
	}

	root := filepath.Join(dir, "demo")

	handler, err := os.ReadFile(filepath.Join(root, "consumer", "demo_events.go"))
	if err != nil {
		t.Fatalf("应生成 consumer/demo_events.go 处理器: %v", err)
	}
	if !strings.Contains(string(handler), "DemoEventsHandler") {
		t.Errorf("处理器应含 DemoEventsHandler:\n%s", handler)
	}

	topics, err := os.ReadFile(filepath.Join(root, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`const TopicDemoEvents = "demo.events"`, // 追加常量
		`const TopicDemo = "demo"`,              // 既有演示常量不丢
		"// NOTE: 新 topic 常量加在此处之前",             // topic 锚保留
	} {
		if !strings.Contains(string(topics), want) {
			t.Errorf("topics.go 应含 %q:\n%s", want, topics)
		}
	}

	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	for _, want := range []string{
		`Engine: "redis",`,
		"Topic:  core.TopicDemoEvents,",
		"Handle: mqhelper.BridgeHandler(consumer.DemoEventsHandler),",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Register 登记应含 %q:\n%s", want, src)
		}
	}
	if got := strings.Count(src, "registry.RegisterConsumer("); got != 2 {
		t.Errorf("consumer 登记应恰有 2 处（面示例+追加），实际 %d 处:\n%s", got, src)
	}
	if strings.Contains(src, "func bridgeHandler(") {
		t.Errorf("模块不得自带局部 bridgeHandler（已上收 mqhelper 平台适配器）:\n%s", src)
	}
	if !strings.Contains(src, `"server-api/modules/demo/consumer"`) || !strings.Contains(src, `"server-api/internal/mqhelper"`) {
		t.Errorf("应补齐 consumer 与 mqhelper import:\n%s", src)
	}
	// 追加登记应插在消费者分 kind 锚行之前
	if strings.Index(src, "core.TopicDemoEvents") > strings.Index(src, "// NOTE: 新消费者登记加在此处之前") {
		t.Errorf("追加登记应插在消费者锚行之前:\n%s", src)
	}
}

// TestAddConsumerKafkaGroup kafka 引擎：登记块含 Group 字段，处理器与常量同形态。
func TestAddConsumerKafkaGroup(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	opts := AddConsumerOptions{Module: "demo", Topic: "order.created", Engine: "kafka", Group: "order-recorder", ModulesDir: dir}
	if err := AddConsumer(opts); err != nil {
		t.Fatalf("追加 kafka 消费者失败: %v", err)
	}

	root := filepath.Join(dir, "demo")
	handler, err := os.ReadFile(filepath.Join(root, "consumer", "order_created.go"))
	if err != nil {
		t.Fatalf("应生成 consumer/order_created.go 处理器: %v", err)
	}
	if !strings.Contains(string(handler), "OrderCreatedHandler") {
		t.Errorf("处理器应含 OrderCreatedHandler:\n%s", handler)
	}
	topics, err := os.ReadFile(filepath.Join(root, "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(topics), `const TopicOrderCreated = "order.created"`) {
		t.Errorf("topics.go 应含 TopicOrderCreated 常量:\n%s", topics)
	}

	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	for _, want := range []string{
		`Engine: "kafka",`,
		"Topic:  core.TopicOrderCreated,",
		`Group:  "order-recorder",`,
		"Handle: mqhelper.BridgeHandler(consumer.OrderCreatedHandler),",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("kafka 登记应含 %q:\n%s", want, src)
		}
	}
}

// TestAddConsumerIdempotent 幂等：二次执行零新增——处理器文件已存在即拒绝（模块
// 装配文件零改动）；处理器被手删后重跑，登记以 core.Topic<Pascal> 引用为标记跳过
// 插入（不重复登记、不重复常量）。
func TestAddConsumerIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	opts := AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}
	if err := AddConsumer(opts); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	}

	modulePath := filepath.Join(dir, "demo", "module.go")
	before, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	err = AddConsumer(opts)
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("二次执行应报已存在，实际: %v", err)
	}
	after, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("二次执行不得改动模块装配文件:\n--- 前 ---\n%s\n--- 后 ---\n%s", before, after)
	}

	// 登记标记幂等：手删处理器文件后重跑——文件重建，登记不重复
	handlerPath := filepath.Join(dir, "demo", "consumer", "demo_events.go")
	if err := os.Remove(handlerPath); err != nil {
		t.Fatal(err)
	}
	if err := AddConsumer(opts); err != nil {
		t.Fatalf("处理器缺失时重跑应成功: %v", err)
	}
	module, err := os.ReadFile(modulePath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if got := strings.Count(src, "core.TopicDemoEvents"); got != 1 {
		t.Errorf("core.TopicDemoEvents 应恰 1 处，实际 %d 处:\n%s", got, src)
	}
	if got := strings.Count(src, "registry.RegisterConsumer("); got != 2 {
		t.Errorf("consumer 登记应恰 2 处，实际 %d 处:\n%s", got, src)
	}
	if got := strings.Count(src, "func bridgeHandler("); got != 0 {
		t.Errorf("模块不应再含局部 bridgeHandler，实际 %d 处:\n%s", got, src)
	}
	topics, err := os.ReadFile(filepath.Join(dir, "demo", "internal", "core", "topics.go"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(topics), `const TopicDemoEvents = "demo.events"`); got != 1 {
		t.Errorf("TopicDemoEvents 常量应恰 1 处，实际 %d 处:\n%s", got, topics)
	}
}

// TestAddConsumerModuleMissing 模块不存在必须报错点名。
func TestAddConsumerModuleMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := AddConsumer(AddConsumerOptions{Module: "ghost", Topic: "demo.events", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Errorf("模块不存在应报错并点名，实际: %v", err)
	}
}

// TestAddConsumerRequiresCore 非 mooth 生成的模块（无 internal/core）追加消费者
// 必须报错点名（topic 常量落 core；对齐 TestAddFaceJobRequiresCore 先例；fixture
// 为 V4 形态——先过 EnsureV4Module 门禁再触发 core 守卫）。
func TestAddConsumerRequiresCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "handmade"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handmade", "handmade.go"),
		[]byte(v4StubSrc("handmade")), 0o644); err != nil {
		t.Fatal(err)
	}

	err := AddConsumer(AddConsumerOptions{Module: "handmade", Topic: "demo.events", ModulesDir: dir})
	if err == nil {
		t.Fatal("无 internal/core 的模块追加消费者应报错")
	}
	if !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("错误应点名 internal/core 缺失，实际: %v", err)
	}
}

// TestAddConsumerRejectsV3 V3 形态前置拒绝（EnsureV4Module 接线，Task 8）：
// 模块砍掉 var Module 行（Register 方法在——迁移半途形态）→ AddConsumer 硬报错
// 点名模块（V3 文案），且拒绝发生在任何落盘之前——consumer 处理器文件未生成、
// topics 词汇表零改动、模块装配文件逐字节保持砍行后原样（登记未插入）。
func TestAddConsumerRejectsV3(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	// 砍成 V3 形态：删 var Module 行（Register 方法声明保留）
	target := filepath.Join(dir, "demo", "module.go")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	mutated, dropped := dropModuleVarLine(string(data))
	if !dropped {
		t.Fatal("基座 demo.go 应含 var Module 行（构造 V3 形态的前提）")
	}
	if err := os.WriteFile(target, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}
	topicsPath := filepath.Join(dir, "demo", "internal", "core", "topics.go")
	topicsBefore, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}

	err = AddConsumer(AddConsumerOptions{Module: "demo", Topic: "v3.topic", ModulesDir: dir})
	if err == nil {
		t.Fatal("V3 形态模块追加消费者必须硬报错，不应成功返回")
	}
	assertV3Error(t, err, "demo")

	// consumer 处理器文件未生成
	if _, err := os.Stat(filepath.Join(dir, "demo", "consumer", "v3_topic.go")); !os.IsNotExist(err) {
		t.Errorf("V3 拒绝路径不得生成 consumer/v3_topic.go 处理器")
	}
	// topics 词汇表零改动（TopicV3Topic 常量未追加）
	topicsAfter, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(topicsBefore) != string(topicsAfter) {
		t.Errorf("V3 拒绝路径不得改动 topics.go:\n%s", topicsAfter)
	}
	// 模块装配文件逐字节保持砍行后原样（登记未插入）
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != mutated {
		t.Errorf("V3 拒绝路径不得改动模块装配文件:\n%s", after)
	}
}

// TestAddConsumerInvalidEngine 非法引擎报错（校验先行，模块存在与否不影响）。
func TestAddConsumerInvalidEngine(t *testing.T) {
	err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", Engine: "pulsar", ModulesDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "pulsar") {
		t.Errorf("非法引擎应报错并点名，实际: %v", err)
	}
}

// TestAddConsumerGroupNonKafka --kafka-group 需 --engine kafka。
func TestAddConsumerGroupNonKafka(t *testing.T) {
	err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", Engine: "redis", Group: "g", ModulesDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "kafka") {
		t.Errorf("非 kafka 引擎带 group 应报错，实际: %v", err)
	}
}

// TestAddConsumerInvalidTopic topic 含非法字符（大写/空格/空）报错。
func TestAddConsumerInvalidTopic(t *testing.T) {
	for _, topic := range []string{"Demo.Events", "demo events", ""} {
		err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: topic, ModulesDir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "topic") {
			t.Errorf("topic %q 应报错，实际: %v", topic, err)
		}
	}
}

// TestAddConsumerHandlerExists 处理器文件已存在必须拒绝不覆盖（Review Focus #1
// 同精神），且拒绝发生在任何落盘之前（topics.go 零改动）。
func TestAddConsumerHandlerExists(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	renderConsumerBaseForTest(t, dir)

	handlerPath := filepath.Join(dir, "demo", "consumer", "demo_events.go")
	handwritten := "package consumer\n\n// TopicDemoEventsHandler 手写处理器（占位）\nvar DemoEventsHandler = nil\n"
	if err := os.WriteFile(handlerPath, []byte(handwritten), 0o644); err != nil {
		t.Fatal(err)
	}
	topicsPath := filepath.Join(dir, "demo", "internal", "core", "topics.go")
	topicsBefore, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}

	err = AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("处理器已存在应报错，实际: %v", err)
	}
	got, err := os.ReadFile(handlerPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != handwritten {
		t.Errorf("处理器文件不得覆盖:\n--- 期望（原样） ---\n%s\n--- 实际 ---\n%s", handwritten, got)
	}
	topicsAfter, err := os.ReadFile(topicsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(topicsBefore) != string(topicsAfter) {
		t.Errorf("拒绝路径不得改动 topics.go:\n%s", topicsAfter)
	}
}

// TestAddConsumerConsecutiveSeparatorTopic 连写分隔符 topic（fix round 1）：
// demo..events 与 demo.events 切词一致（同处理器文件 demo_events.go、同
// DemoEventsHandler 符号）——第二次被「已存在」拒绝，不得产出 demo__events.go
// 造成 consumer 包跨文件双重声明（gofmt 门只做逐文件语法校验，捕获不了）。
func TestAddConsumerConsecutiveSeparatorTopic(t *testing.T) {
	dir := t.TempDir()
	renderConsumerBaseForTest(t, dir)

	if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("首次追加失败: %v", err)
	}
	err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo..events", ModulesDir: dir})
	if err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Errorf("连写 topic 应报已存在（与 demo.events 同文件同符号），实际: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo", "consumer", "demo__events.go")); !os.IsNotExist(err) {
		t.Errorf("不得产出 demo__events.go（切词分歧会致 consumer 包跨文件双重声明）")
	}
	// 连写名也不得产生第二条登记（拒绝发生在任何落盘之前）
	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(module), `Name: "demo..events"`) || strings.Contains(string(module), `Topic: "demo..events"`) {
		t.Errorf("连写 topic 不得产生第二条登记:\n%s", module)
	}
}

// TestAddConsumerFreshTopics 基座无 consumer 面（topics.go 不存在）：经 topics.go.tmpl
// 新建词汇表（只含本 topic 的常量与追加锚）；登记块与 imports
// （mqhelper/consumer 一并新补）齐备。
func TestAddConsumerFreshTopics(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加消费者失败: %v", err)
	}

	root := filepath.Join(dir, "demo")
	assertOnlyTopicConst(t, readTopics(t, dir, "demo"), "TopicDemoEvents")

	module, err := os.ReadFile(filepath.Join(root, "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	for _, want := range []string{
		"Topic:  core.TopicDemoEvents,",
		"Handle: mqhelper.BridgeHandler(consumer.DemoEventsHandler),",
		`"server-api/modules/demo/consumer"`,
		`"server-api/internal/mqhelper"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("模块装配文件应含 %q:\n%s", want, src)
		}
	}
	// 既有 job 登记不得丢失
	if !strings.Contains(src, "registry.RegisterJob(") {
		t.Errorf("追加消费者不得抹掉既有 job 登记:\n%s", src)
	}
}

// TestTopicPascalSnake topic 标识与文件名转换契约（B4-B6 复用）。连写分隔符行
// 钉死切词一致性（fix round 1）：TopicSnake 与 TopicPascal 同一 FieldsFunc 分段
// （空段丢弃）——demo..events 两转换产出同一对词，不再分歧（分歧会致同符号
// 跨文件双重声明）；单分隔符规范输入行为不变（golden 树对拍零 diff 兜底）。
func TestTopicPascalSnake(t *testing.T) {
	cases := []struct{ topic, pascal, snake string }{
		{"demo.events", "DemoEvents", "demo_events"},
		{"demo", "Demo", "demo"},
		{"order.created", "OrderCreated", "order_created"},
		{"a.b_c-d", "ABCD", "a_b_c_d"},
		{"demo..events", "DemoEvents", "demo_events"},
		{"demo--simple", "DemoSimple", "demo_simple"},
		{"demo-_simple", "DemoSimple", "demo_simple"},
		{"demo._-events", "DemoEvents", "demo_events"},
	}
	for _, c := range cases {
		if got := TopicPascal(c.topic); got != c.pascal {
			t.Errorf("TopicPascal(%q) = %q, 期望 %q", c.topic, got, c.pascal)
		}
		if got := TopicSnake(c.topic); got != c.snake {
			t.Errorf("TopicSnake(%q) = %q, 期望 %q", c.topic, got, c.snake)
		}
	}
}

// TestAppendTopicConst topics 常量追加契约（B4-B6 复用）：锚前插入、常量已存在跳过、
// 文件不存在报错、无锚手写文件落文件尾；写回经 gofmt。
func TestAppendTopicConst(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "topics.go")
	base := "package core\n\nconst TopicDemo = \"demo\"\n\n// NOTE: 新 topic 常量加在此处之前\n"
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := AppendTopicConst(path, "demo.events"); err != nil {
		t.Fatalf("追加常量失败: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(got)
	if !strings.Contains(src, `const TopicDemoEvents = "demo.events"`) {
		t.Errorf("应追加 TopicDemoEvents 常量:\n%s", src)
	}
	if !strings.Contains(src, `const TopicDemo = "demo"`) {
		t.Errorf("既有常量不得丢失:\n%s", src)
	}
	// 新常量应插在 topic 锚行之前
	if strings.Index(src, "TopicDemoEvents") > strings.Index(src, "// NOTE: 新 topic 常量加在此处之前") {
		t.Errorf("新常量应插在 topic 锚行之前:\n%s", src)
	}

	// 常量已存在：跳过（幂等）
	if err := AppendTopicConst(path, "demo.events"); err != nil {
		t.Fatalf("常量已存在应跳过不报错: %v", err)
	}
	got2, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got2), "const TopicDemoEvents"); n != 1 {
		t.Errorf("TopicDemoEvents 应恰 1 处，实际 %d 处:\n%s", n, got2)
	}

	// 前缀词不得误判常量已存在（TopicDemo 不含 TopicDemoEvents 场景反之亦然）
	if err := AppendTopicConst(path, "demo"); err != nil {
		t.Fatalf("追加 demo 常量失败: %v", err)
	}

	// 文件不存在报错
	if err := AppendTopicConst(filepath.Join(dir, "missing.go"), "x.y"); err == nil {
		t.Error("topics 文件不存在应报错")
	}

	// 无锚手写文件：常量落文件尾（不破坏既有内容）
	p2 := filepath.Join(dir, "noanchor.go")
	noAnchor := "package core\n\nconst TopicCustom = \"custom\"\n"
	if err := os.WriteFile(p2, []byte(noAnchor), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendTopicConst(p2, "demo.events"); err != nil {
		t.Fatalf("无锚文件追加失败: %v", err)
	}
	got3, err := os.ReadFile(p2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got3), `const TopicCustom = "custom"`) || !strings.Contains(string(got3), `const TopicDemoEvents = "demo.events"`) {
		t.Errorf("无锚文件应保留既有常量并落尾追加:\n%s", got3)
	}
}

// TestAddConsumerTopicPrefixNoFalseMark 登记标记边界匹配：追加 topic "demo" 时
// core.TopicDemo 不得误命中已有登记的 core.TopicDemoEvents（前缀词），两条登记
// 各自独立插入。
func TestAddConsumerTopicPrefixNoFalseMark(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}
	if err := Render(opts); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	for _, topic := range []string{"demo.events", "demo"} {
		if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: topic, ModulesDir: dir}); err != nil {
			t.Fatalf("追加消费者 %s 失败: %v", topic, err)
		}
	}

	module, err := os.ReadFile(filepath.Join(dir, "demo", "module.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(module)
	if got := strings.Count(src, "registry.RegisterConsumer("); got != 2 {
		t.Errorf("两条消费者登记应各自插入，实际 %d 处:\n%s", got, src)
	}
	if !strings.Contains(src, "Topic:  core.TopicDemoEvents,") || !strings.Contains(src, "Topic:  core.TopicDemo,") {
		t.Errorf("两条登记应分别引用 core.TopicDemoEvents 与 core.TopicDemo:\n%s", src)
	}
}

// TestContainsMark 幂等标记边界匹配契约（B4-B6 复用）：标识符两端的标记要求边界，
// 前缀误命中（core.TopicDemo ⊂ core.TopicDemoEvents）不得判「已存在」；
// 以非标识符字符结尾的标记（registry.RegisterJob(）与子串匹配行为一致。
func TestContainsMark(t *testing.T) {
	cases := []struct {
		src, mark string
		want      bool
	}{
		{"Topic:  core.TopicDemoEvents,", "core.TopicDemo", false},              // 前缀误命中防护
		{"Topic:  core.TopicDemo,", "core.TopicDemo", true},                     // 尾随逗号=边界
		{"\tregistry.RegisterJob(registry.Job{", "registry.RegisterJob(", true}, // ( 结尾天然带边界
		{"xcore.TopicDemo,", "core.TopicDemo", false},                           // 左边界
		{"", "", true}, // 空标记恒为已存在（未知面守卫先例）
		{"func Register() {}", "core.TopicDemo", false},
	}
	for _, c := range cases {
		if got := containsMark(c.src, c.mark); got != c.want {
			t.Errorf("containsMark(%q, %q) = %v, 期望 %v", c.src, c.mark, got, c.want)
		}
	}
}

// TestEnsureCorePackage internal/core 存在性守卫（B4-B6 复用）：缺失报错点名。
func TestEnsureCorePackage(t *testing.T) {
	dir := t.TempDir()
	err := EnsureCorePackage(dir)
	if err == nil || !strings.Contains(err.Error(), "internal/core") {
		t.Errorf("缺 internal/core 应报错点名，实际: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EnsureCorePackage(dir); err != nil {
		t.Errorf("internal/core 存在时应通过，实际: %v", err)
	}
}

// goldenAddConsumerDir add-consumer 定稿快照根（先例：goldenRenderDir）。
var goldenAddConsumerDir = filepath.Join("..", "..", "testdata", "golden", "addconsumer")

// TestAddConsumerGolden 三场景对拍生成物（先例：TestRenderGolden）：
// redis——consumer 面单基座追加（常量锚前追加路径）；kafka——group 登记形态；
// fresh——job 面单基座（topics.go 经模板新建 + mqhelper/consumer imports 新补路径）。
func TestAddConsumerGolden(t *testing.T) {
	cases := []struct {
		name  string
		faces []Face
		opts  AddConsumerOptions
	}{
		{"redis", []Face{FaceConsumer}, AddConsumerOptions{Module: "demo", Topic: "demo.events"}},
		{"kafka", []Face{FaceConsumer}, AddConsumerOptions{Module: "demo", Topic: "order.created", Engine: "kafka", Group: "order-recorder"}},
		{"fresh", []Face{FaceJob}, AddConsumerOptions{Module: "demo", Topic: "demo.events"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Render(Options{Name: "demo", Faces: tc.faces, EcodeStart: 12, ModulesDir: dir}); err != nil {
				t.Fatalf("基座渲染失败: %v", err)
			}
			opts := tc.opts
			opts.ModulesDir = dir
			if err := AddConsumer(opts); err != nil {
				t.Fatalf("追加消费者失败: %v", err)
			}
			assertTreeEqual(t, filepath.Join(goldenAddConsumerDir, tc.name), filepath.Join(dir, "demo"))
		})
	}
}

// TestAddConsumerNoDemoConstant 模块没有消费者面、尚无词汇表时追加消费者：
// 新建的 topics.go 只含与 --topic 对应的常量，不生成无人引用的模块演示常量
// TopicDemo（与 add-producer 同一建骨架路径）。
func TestAddConsumerNoDemoConstant(t *testing.T) {
	dir := t.TempDir()
	if err := Render(Options{Name: "demo", Faces: []Face{FaceJob}, EcodeStart: 12, ModulesDir: dir}); err != nil {
		t.Fatalf("基座渲染失败: %v", err)
	}

	if err := AddConsumer(AddConsumerOptions{Module: "demo", Topic: "demo.events", ModulesDir: dir}); err != nil {
		t.Fatalf("追加消费者失败: %v", err)
	}

	assertOnlyTopicConst(t, readTopics(t, dir, "demo"), "TopicDemoEvents")
}
