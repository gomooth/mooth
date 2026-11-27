package newmod

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
)

// anchorProducer producer.go 的发送函数追加锚（producer.go.tmpl 生成；新发送
// 函数插在锚行之前，GC 逐字）。锚点几何为跨仓契约（A1 已定）：锚在 imports 块
// 之后、函数之前——qst example 的 producer.go 同布局，生成物经锚前插入自然
// 向下积累（锚恒为已生成函数区的末行）。
const anchorProducer = "// NOTE: 新发送函数加在此处之前"

// AddProducerOptions add-producer 命令参数。
type AddProducerOptions struct {
	Module     string // 目标模块名（须已存在）
	Topic      string // 生产 topic：charset [a-z0-9._-]（如 demo.events）
	Engine     string // 引擎：redis（缺省）/kafka/httpsqs/rabbitmq——仅校验合法性，引擎连带启用 B7 接管
	ModulesDir string // 目标 modules 目录；空串按 DefaultModulesDir
}

// AddProducer 给既有模块追加一个生产者发送函数（topic 级，B4）：产 internal/core/producer.go
// 薄发送函数（producer.go.tmpl 建骨架含 producer 锚，已存在跳过建；func Publish<Pascal>
// 锚前追加，已存在跳过——幂等）；topics.go 不存在时经 topics.go.tmpl 建骨架，常量经
// AppendTopicConst 锚前追加（幂等复用）。**不改 Register**——生产端无登记，引擎选择归
// [producer] 配置（生成物引擎无关）。engine 仅归一校验（redis 缺省），不做引擎连带
// 启用（B7 接管）。全程 gofmt 校验。
func AddProducer(opts AddProducerOptions) error {
	// engine 仅校验（生成物引擎无关——mqhelper 经 [producer] 配置决定；连带启用 B7 接管）
	if _, err := ResolveEngine(opts.Engine); err != nil {
		return err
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
	if err := EnsureCorePackage(root); err != nil {
		return err
	}

	pascal := TopicPascal(opts.Topic)
	if pascal == "" || !isIdentStart(pascal) {
		return fmt.Errorf("topic %q 无法生成合法标识符（各词须以字母开头）", opts.Topic)
	}

	modCtx := renderCtx{Name: opts.Module, Title: toTitle(opts.Module)}

	// 1. topics 词汇表：不存在经模板建骨架（模块演示常量 + 锚），常量幂等追加。
	// 先于 producer——常量独立成立，producer 追加失败不遗留坏引用
	topicsRel := filepath.Join("internal", "core", "topics.go")
	if _, err := os.Stat(filepath.Join(root, topicsRel)); os.IsNotExist(err) {
		if err := renderFile(modCtx, fileSpec{tmpl: "topics.go.tmpl", rel: topicsRel}, root); err != nil {
			return err
		}
	}
	if err := AppendTopicConst(filepath.Join(root, topicsRel), opts.Topic); err != nil {
		return err
	}

	// 2. producer 骨架：不存在经模板建（imports + producer 锚——镜像 qst example 布局）
	producerRel := filepath.Join("internal", "core", "producer.go")
	producerPath := filepath.Join(root, producerRel)
	if _, err := os.Stat(producerPath); os.IsNotExist(err) {
		if err := renderFile(modCtx, fileSpec{tmpl: "producer.go.tmpl", rel: producerRel}, root); err != nil {
			return err
		}
	}

	// 3. 发送函数：Publish<Pascal> 锚前追加（已存在跳过——幂等零写入）
	return appendProducerFunc(producerPath, opts.Module, opts.Topic, pascal)
}

// appendProducerFunc 在 producer.go 锚行前追加 Publish<Pascal> 发送函数（已存在
// 跳过——幂等零写入）；imports 按需补齐（手写文件兜底），锚缺失的手写文件落
// 文件尾（AppendTopicConst 同精神，不破坏既有内容）。写回经 gofmt 校验（语法
// 破坏不落盘）。
func appendProducerFunc(path, module, topic, pascal string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读 producer 发送函数文件 %s 失败: %w", path, err)
	}
	src := string(data)

	if containsMark(src, "func Publish"+pascal+"(") {
		return nil // 发送函数已存在
	}

	for _, imp := range []string{"context", "server-api/internal/mqhelper", "github.com/gomooth/xerror"} {
		if hasImportLine(src, imp) {
			continue
		}
		src, err = appendImport(src, imp)
		if err != nil {
			return fmt.Errorf("补 %s import 失败（发送函数引用，请手工补）: %w", imp, err)
		}
	}

	block := producerFuncBlock(module, topic, pascal)
	lines := strings.Split(src, "\n")
	if anchorIdx := anchorLineIndex(lines, anchorProducer); anchorIdx >= 0 {
		blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
		out := make([]string, 0, len(lines)+len(blockLines)+2)
		out = append(out, lines[:anchorIdx]...)
		out = append(out, blockLines...)
		out = append(out, "") // 块与锚行之间留一空行（gofmt 稳定）
		out = append(out, lines[anchorIdx:]...)
		src = strings.Join(out, "\n")
	} else {
		// 无锚手写文件：函数落文件尾（不破坏既有内容）
		if !strings.HasSuffix(src, "\n") {
			src += "\n"
		}
		src += block
	}

	formatted, err := format.Source([]byte(src))
	if err != nil {
		return fmt.Errorf("追加发送函数后 producer 语法非法（拒绝落盘）: %w\n--- 改写后 ---\n%s", err, src)
	}
	return os.WriteFile(path, formatted, 0o644)
}

// producerFuncBlock Publish<Pascal> 发送函数块（对齐 qst example 范本 PublishTest：
// mqhelper.GetProducer 懒构造 + Produce(ctx, Topic<Pascal>, data) + xerror.Wrap
// 两处错误包装；函数体引用本包常量 Topic<Pascal>）。
func producerFuncBlock(module, topic, pascal string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "// Publish%s %s topic 发送函数（core 薄发送）：经平台生产者\n", pascal, topic)
	fmt.Fprintf(&sb, "// （mqhelper 懒构造单例）向 Topic%s 发一条消息，xerror.Wrap 错误包装；\n", pascal)
	sb.WriteString("// 调用方容错处理——生产失败不阻断业务。\n")
	fmt.Fprintf(&sb, "func Publish%s(ctx context.Context, data []byte) error {\n", pascal)
	sb.WriteString("\tproducer, err := mqhelper.GetProducer()\n")
	sb.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&sb, "\t\treturn xerror.Wrap(err, %q)\n", module+" publish "+topic+": get producer failed")
	sb.WriteString("\t}\n")
	fmt.Fprintf(&sb, "\treturn xerror.Wrap(producer.Produce(ctx, Topic%s, data), %q)\n", pascal, module+" publish "+topic+": produce failed")
	sb.WriteString("}\n")
	return sb.String()
}
