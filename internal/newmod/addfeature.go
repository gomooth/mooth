// 本文件沉淀增量命令（add-consumer 及后续 add-producer/add-job/add-cmd）的共享
// helper：topic 命名转换、core 词汇表常量追加、引擎归一校验、模块装配文件的通用
// 登记补丁（add-face 的补丁机制自 B3 起下沉至此，面/增量命令共用一套锚与幂等规则）。
package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/anchor"
	"github.com/gomooth/mooth/internal/importfmt"
)

// anchorTopic topics 词汇表的追加锚（topics.go.tmpl 生成；新 topic 常量插在锚行之前，
// GC 逐字）。
const anchorTopic = "// NOTE: 新 topic 常量加在此处之前"

// engineDefault 缺省消费/生产引擎（mq-redis-default 裁决）。
const engineDefault = "redis"

// validEngines 引擎合法值集合（消费与生产共用，qst engines.go 注册表同值域）。
var validEngines = map[string]bool{
	"redis":    true,
	"kafka":    true,
	"httpsqs":  true,
	"rabbitmq": true,
}

// TopicPascal topic → 帕斯卡标识符："demo.events" → "DemoEvents"
// （分隔符 . _ - 切词、每词首字母大写拼接；topic 常量名与消费 handler 名共用）。
func TopicPascal(topic string) string {
	var sb strings.Builder
	for _, seg := range strings.FieldsFunc(topic, func(r rune) bool {
		return r == '.' || r == '_' || r == '-'
	}) {
		sb.WriteString(toTitle(seg))
	}
	return sb.String()
}

// TopicSnake topic → 蛇形文件名："demo.events" → "demo_events"（分隔符统一 _，
// consumer/<snake>.go 处理器文件名用）。切词与 TopicPascal 同一 FieldsFunc 分段
// （分隔符 . _ -、空段丢弃）再以 _ join——连写分隔符名（demo..events /
// demo--simple）两转换产出同一对词，不再分歧；分歧会致同符号跨文件双重声明
// （Pascal 段空丢弃、Snake 逐字符映射保留双下划线 → 文件名不同、函数名相同），
// gofmt 门逐文件语法校验捕获不了。单分隔符规范输入行为不变。
func TopicSnake(topic string) string {
	segments := strings.FieldsFunc(topic, func(r rune) bool {
		return r == '.' || r == '_' || r == '-'
	})
	return strings.Join(segments, "_")
}

// AppendTopicConst 在 topics 词汇表的锚行前追加 `Topic<Pascal> = "<topic>"` 常量：
// 常量已存在跳过（幂等）；文件不存在报错（调用方先经面渲染或模板新建）；锚缺失的
// 手写词汇表落文件尾（不破坏既有内容）。写回经 gofmt 校验（语法破坏不落盘）。
func AppendTopicConst(topicsPath, topic string) error {
	data, err := os.ReadFile(topicsPath)
	if err != nil {
		return fmt.Errorf("读 topics 词汇表 %s 失败（先经面渲染或模板新建）: %w", topicsPath, err)
	}
	src := string(data)

	pascal := TopicPascal(topic)
	if containsMark(src, "Topic"+pascal) {
		return nil // 常量已存在
	}

	block := fmt.Sprintf("// Topic%s %s topic（模块消息词汇表：消费与生产共享）。\n\nconst Topic%s = %q\n",
		pascal, topic, pascal, topic)

	// 词汇表锚在则锚前插入；手写词汇表可能无锚——常量落文件尾（不破坏既有内容）
	if out, ok := anchor.InsertBefore(src, block, anchorTopic); ok {
		src = out
	} else {
		if !strings.HasSuffix(src, "\n") {
			src += "\n"
		}
		src += block
	}

	formatted, err := anchor.Format(topicsPath, src)
	if err != nil {
		return fmt.Errorf("追加 topic 常量后 topics 语法非法（拒绝落盘）: %w", err)
	}
	return os.WriteFile(topicsPath, []byte(formatted), 0o644)
}

// ensureTopics 模块词汇表 internal/core/topics.go 的就位（add-consumer/add-producer
// 共用）：文件不存在时经模板新建，只落 topic 对应的常量与追加锚（不带模块演示
// 常量——没有消费者面的模块里无人引用它）；topic 的常量不在词汇表时锚前追加
// （已存在跳过）。
func ensureTopics(root, module, topic string) error {
	rel := filepath.Join("internal", "core", "topics.go")
	path := filepath.Join(root, rel)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		ctx := renderCtx{Name: module, Title: toTitle(module), TopicTitle: TopicPascal(topic), TopicName: topic}
		if err := renderFile(ctx, fileSpec{tmpl: "topics.go.tmpl", rel: rel}, root); err != nil {
			return err
		}
	}
	return AppendTopicConst(path, topic)
}

// EnsureCorePackage 模块 internal/core 包存在性守卫（topic 常量与任务/命令入口的
// 落点；对齐 TestAddFaceJobRequiresCore 先例：非 mooth 生成的模块报错点名）。
func EnsureCorePackage(root string) error {
	if _, err := os.Stat(filepath.Join(root, "internal", "core")); err != nil {
		return fmt.Errorf("模块 %s 缺少 internal/core 包（topic 常量落 core；模块须由 mooth new-module 创建）", filepath.Base(root))
	}
	return nil
}

// ResolveEngine 引擎归一与校验（add-consumer/add-producer 共用）：空串归 redis 缺省，
// 非 redis/kafka/httpsqs/rabbitmq 报错。cmd 层引擎连带启用（ensureEngineEnabled，
// 会改写模板仓）之前亦复用本函数先行拒非法引擎名（校验前移）。
func ResolveEngine(engine string) (string, error) {
	if engine == "" {
		return engineDefault, nil
	}
	if !validEngines[engine] {
		return "", fmt.Errorf("非法引擎 %q，合法值: redis, kafka, httpsqs, rabbitmq", engine)
	}
	return engine, nil
}

// moduleFile 定位模块装配文件：module.go（现产物形态，职责命名对齐
// facade.go/migrate.go）优先，回退 <name>.go（V3 以来的旧形态——外部既有
// 模块兼容）；两者皆缺报错指路。
func moduleFile(root, name string) (string, error) {
	if _, err := os.Stat(filepath.Join(root, "module.go")); err == nil {
		return filepath.Join(root, "module.go"), nil
	}
	legacy := filepath.Join(root, name+".go")
	if _, err := os.Stat(legacy); err == nil {
		return legacy, nil
	}
	return "", fmt.Errorf("模块 %s 缺装配文件 module.go（旧形态 %s.go 亦未找到）——先用 new-module 生成或核对模块目录", name, name)
}

// patchModuleFile 模块装配文件的通用登记补丁（moduleFile 定位：module.go 优先、<name>.go 回退）（add-face 自 B3 起与 add-consumer
// 等增量命令共用）：import 行级补齐（hasImportLine/appendImport）→ 登记块插锚行前
// （insertBeforeAnchor 回退链；mark 已在则跳过，边界匹配防前缀误命中）→
// gofmt 校验落盘（语法破坏即报错，不落盘）。consumer 登记的 Handle 经
// mqhelper.BridgeHandler 平台适配器（qst internal/mqhelper），模块不自带桥。
func patchModuleFile(path string, imports []string, block, mark string, anchors []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读模块装配文件失败: %w", err)
	}
	src := string(data)

	for _, imp := range imports {
		if hasImportLine(src, imp) {
			continue
		}
		src, err = appendImport(src, imp)
		if err != nil {
			return err
		}
	}

	if block != "" && !containsMark(src, mark) {
		src, err = insertBeforeAnchor(src, block, anchors...)
		if err != nil {
			return err
		}
	}

	// import 归一（gofmt 超集：三段归位 std/三方/本项目）。appendImport 把
	// 新 import 落在末组——gofmt 只组内排序不跨组归位，产物会偏离归一
	// 典范形态（仓卫生门禁 TestGoimportsClean 同口径）；与 gen-api mount.go 的
	// 面壳改写收尾同源。
	processed, ferr := importfmt.Process(path, []byte(src))
	if ferr != nil {
		return fmt.Errorf("补登记后模块装配文件语法非法（拒绝落盘）: %w", ferr)
	}
	return os.WriteFile(path, processed, 0o644)
}

// containsMark 幂等标记匹配：标记两端为标识符字符时要求边界——防前缀误命中
// （core.TopicDemo 不得误命中 core.TopicDemoEvents；registry.RegisterJob( 以 (
// 结尾天然带边界，与子串匹配行为一致）。空标记恒为「已存在」（未知面守卫先例）。
func containsMark(src, mark string) bool {
	if mark == "" {
		return true
	}
	leftIdent := isIdentByte(mark[0])
	rightIdent := isIdentByte(mark[len(mark)-1])
	off := 0
	for {
		idx := strings.Index(src[off:], mark)
		if idx < 0 {
			return false
		}
		pos := off + idx
		end := pos + len(mark)
		leftOK := !leftIdent || pos == 0 || !isIdentByte(src[pos-1])
		rightOK := !rightIdent || end >= len(src) || !isIdentByte(src[end])
		if leftOK && rightOK {
			return true
		}
		off = end
	}
}

// isIdentByte Go 标识符字节（ASCII 字母数字下划线）。
func isIdentByte(b byte) bool {
	return b == '_' ||
		(b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9')
}
