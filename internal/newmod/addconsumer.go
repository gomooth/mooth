package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AddConsumerOptions add-consumer 命令参数。
type AddConsumerOptions struct {
	Module     string // 目标模块名（须已存在）
	Topic      string // 消费 topic：charset [a-z0-9._-]（如 demo.events）
	Engine     string // 引擎：redis（缺省）/kafka/httpsqs/rabbitmq
	Group      string // 消费组（仅 kafka 合法）
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddConsumer 给既有模块追加一个消费者（topic 级，B3）：产 consumer/<snake>.go
// 引擎无关处理器（consumer_topic.go.tmpl，已存在报错不覆盖）；topics.go 不存在时
// 经 topics.go.tmpl 建骨架，常量经 AppendTopicConst 锚前追加（幂等）；Register 登记块
// 插消费者分 kind 锚前（insertBeforeAnchor 回退链），imports 复用 add-face 补丁机制；
// 登记以 core.Topic<Pascal> 引用为标记幂等。全程 gofmt 校验。
func AddConsumer(opts AddConsumerOptions) error {
	engine, err := ResolveEngine(opts.Engine)
	if err != nil {
		return err
	}
	if opts.Group != "" && engine != "kafka" {
		return fmt.Errorf("--kafka-group 需 --engine kafka（当前引擎 %s）", engine)
	}
	if err := ValidateTopic(opts.Topic); err != nil {
		return err
	}

	dir := opts.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	root := filepath.Join(dir, opts.Module)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return fmt.Errorf("模块 %s 不存在于 %s（先 mooth new-module 创建）", opts.Module, root)
	}
	// V3 形态前置拒绝（Task 8 接线）：任何处理器/常量/登记落盘之前拦截
	if err := EnsureV4Module(root); err != nil {
		return err
	}
	if err := EnsureCorePackage(root); err != nil {
		return err
	}

	pascal := TopicPascal(opts.Topic)
	snake := TopicSnake(opts.Topic)
	if pascal == "" || !isIdentStart(pascal) {
		return fmt.Errorf("topic %q 无法生成合法标识符（各词须以字母开头）", opts.Topic)
	}

	// 1. 处理器文件：已存在报错不覆盖（拒绝发生在任何落盘之前）
	handlerRel := filepath.Join("consumer", snake+".go")
	if _, err := os.Stat(filepath.Join(root, handlerRel)); err == nil {
		return fmt.Errorf("消费者 %s 已存在（%s 不覆盖；如需调整请手工编辑）",
			opts.Topic, filepath.Join(root, handlerRel))
	}

	modCtx := renderCtx{Name: opts.Module, Title: toTitle(opts.Module)}

	// 2. topics 词汇表：不存在经模板建骨架（模块演示常量 + 锚），常量幂等追加
	topicsRel := filepath.Join("internal", "core", "topics.go")
	if _, err := os.Stat(filepath.Join(root, topicsRel)); os.IsNotExist(err) {
		if err := renderFile(modCtx, fileSpec{tmpl: "topics.go.tmpl", rel: topicsRel}, root); err != nil {
			return err
		}
	}
	if err := AppendTopicConst(filepath.Join(root, topicsRel), opts.Topic); err != nil {
		return err
	}

	// 3. 处理器文件渲染（引擎无关声明，Title 取 topic 帕斯卡名）
	if err := renderFile(renderCtx{Name: opts.Module, Title: pascal},
		fileSpec{tmpl: "consumer_topic.go.tmpl", rel: handlerRel}, root); err != nil {
		return err
	}

	// 4. Register 登记（imports + 块；core.Topic<Pascal> 引用已在则跳过插入）
	block := consumerRegisterBlock(opts.Topic, engine, opts.Group, pascal)
	mf, err := moduleFile(root, opts.Module)
	if err != nil {
		return err
	}
	return patchModuleFile(mf,
		faceImports(modCtx, FaceConsumer),
		block,
		"core.Topic"+pascal,
		[]string{anchorConsumer},
	)
}

// consumerRegisterBlock add-consumer 的 Register 登记块（kafka 含 Group；
// 对齐 module.go.tmpl 消费者块形态）。
func consumerRegisterBlock(topic, engine, group, pascal string) string {
	var sb strings.Builder
	if group != "" {
		fmt.Fprintf(&sb, "\t// %s 消费者：%s 引擎，group %s（业务处理在面 consumer/）\n", topic, engine, group)
	} else {
		fmt.Fprintf(&sb, "\t// %s 消费者：%s 引擎（业务处理在面 consumer/）\n", topic, engine)
	}
	sb.WriteString("\tregistry.RegisterConsumer(registry.Consumer{\n")
	fmt.Fprintf(&sb, "\t\tEngine: %q,\n", engine)
	fmt.Fprintf(&sb, "\t\tTopic:  core.Topic%s,\n", pascal)
	if group != "" {
		fmt.Fprintf(&sb, "\t\tGroup:  %q,\n", group)
	}
	fmt.Fprintf(&sb, "\t\tHandle: mqhelper.BridgeHandler(consumer.%sHandler),\n", pascal)
	sb.WriteString("\t})\n\n")
	return sb.String()
}

// ValidateTopic topic 规则：非空、charset [a-z0-9._-]（add-consumer/add-producer
// 共用）。cmd 层引擎连带启用（ensureEngineEnabled，会改写模板仓）之前亦复用本
// 函数先行拒非法 topic（校验前移）。
func ValidateTopic(topic string) error {
	if topic == "" {
		return fmt.Errorf("topic 不能为空")
	}
	for _, r := range topic {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return fmt.Errorf("topic %q 只能包含小写字母数字与 . _ -", topic)
	}
	return nil
}

// isIdentStart 首字节是否为字母（Go 标识符起始，ASCII 字符集内判断足够）。
func isIdentStart(s string) bool {
	if s == "" {
		return false
	}
	b := s[0]
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
