package engineenable

import (
	"go/format"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// enginesV2Fixture qst 现行 engines.go（A2 终态：redis-only + 消费/生产双锚，
// 锚在各自 init 的 redis 块后）——InsertEngineBlocks 的插入目标形态，逐字嵌入。
// 源：qst internal/server/queuer/engines.go；TestEnginesV2FixtureMatchesTemplate
// 与模板仓活文件 byte 级比对（golden 包同模式：模板仓为兄弟 checkout，不可达跳过）。
const enginesV2Fixture = `// engines.go 全仓唯一 MQ 驱动 wiring 点：
// 消费与生产引擎经 mqhelper.RegisterEngine/RegisterProducer 登记，
// queuer 运行器按 [consumer].engine 查表构造（注册表与 job/command/
// consumer 的 registry 模式同构）。删引擎 = 删对应注册块 + go mod tidy；
// 本文件之外（含 server.go 与 mqhelper）零驱动 import。
package queuer

import (
	"github.com/gomooth/mq"
	mqredis "github.com/gomooth/mq-redis"

	"server-api/internal/config"
	"server-api/internal/mqhelper"
)

func init() {
	// FailedHandler 统一注入（ 用户拍板：失败可见性对称，
	// 失败自此写 failed_listener 行；后续引擎注册块同此注入）。
	mqhelper.RegisterEngine("redis", func() (mq.IConsumeServer, error) {
		rc := config.Current().Consumer.Redis
		return mqredis.NewEngine(mqredis.EngineConfig{
			Addr:          rc.Addr,
			Password:      rc.Password,
			DB:            rc.DB,
			FailedHandler: failedHandler,
		})
	})

	// NOTE: 新消费引擎注册块加在此处之前
}

// 生产侧注册（[producer].engine 显式必填——mqhelper 守门；构造面归各驱动仓，
// 单例/选择/生命周期归平台 mqhelper， 用户拍板）。
func init() {
	mqhelper.RegisterProducer("redis", func() (mq.IProducer, error) {
		pc := config.Current().Producer.Redis
		return mqredis.NewProducer(mqredis.ProducerConfig{
			Addr:     pc.Addr,
			Password: pc.Password,
			DB:       pc.DB,
		}), nil
	})

	// NOTE: 新生产引擎注册块加在此处之前
}
`

// enginesPreA2Fixture qst A2 收敛前 engines.go（redis+三引擎、无锚）——六个注册
// 块的逐字性参照（源：qst 仓 .superpowers/sdd/2026-11-28-mq-redis-default-scaffold-cmds/
// engine-blocks-pre-A2.go.txt，逐字嵌入）；插块输出按行提取本参照的块文本对照。
const enginesPreA2Fixture = `// engines.go 全仓唯一 MQ 驱动 wiring 点：
// 消费与生产引擎经 mqhelper.RegisterEngine/RegisterProducer 登记，
// queuer 运行器按 [consumer].engine 查表构造（注册表与 job/command/
// consumer 的 registry 模式同构）。删引擎 = 删对应注册块 + go mod tidy；
// 本文件之外（含 server.go 与 mqhelper）零驱动 import。
package queuer

import (
	"server-api/internal/config"
	"server-api/internal/mqhelper"

	"github.com/gomooth/mq"
	mqhttpsqs "github.com/gomooth/mq-httpsqs"
	mqkafka "github.com/gomooth/mq-kafka"
	mqredis "github.com/gomooth/mq-redis"
	mqrabbit "github.com/gomooth/mq-rabbit"
)

func init() {
	// FailedHandler 四引擎统一注入（ 用户拍板：失败可见性对称，
	// redis/httpsqs/rabbit 自此写 failed_listener 行）。
	mqhelper.RegisterEngine("redis", func() (mq.IConsumeServer, error) {
		rc := config.Current().Consumer.Redis
		return mqredis.NewEngine(mqredis.EngineConfig{
			Addr:          rc.Addr,
			Password:      rc.Password,
			DB:            rc.DB,
			FailedHandler: failedHandler,
		})
	})

	mqhelper.RegisterEngine("kafka", func() (mq.IConsumeServer, error) {
		return mqkafka.NewEngine(mqkafka.EngineConfig{
			Addrs:         config.Current().Consumer.Kafka.Addrs,
			FailedHandler: failedHandler,
		})
	})

	mqhelper.RegisterEngine("httpsqs", func() (mq.IConsumeServer, error) {
		hc := config.Current().Consumer.HTTPSQS
		return mqhttpsqs.NewEngine(mqhttpsqs.EngineConfig{
			Addr:          hc.Addr,
			Password:      hc.Password,
			TimeoutSec:    hc.Timeout,
			FailedHandler: failedHandler,
		})
	})

	mqhelper.RegisterEngine("rabbitmq", func() (mq.IConsumeServer, error) {
		rc := config.Current().Consumer.RabbitMQ
		return mqrabbit.NewEngine(mqrabbit.EngineConfig{
			URL:           rc.URL,
			Exchange:      rc.Exchange,
			FailedHandler: failedHandler,
		})
	})
}

// 生产侧注册（[producer].engine 显式必填——mqhelper 守门；构造面归各驱动仓，
// 单例/选择/生命周期归平台 mqhelper， 用户拍板）。
func init() {
	mqhelper.RegisterProducer("redis", func() (mq.IProducer, error) {
		pc := config.Current().Producer.Redis
		return mqredis.NewProducer(mqredis.ProducerConfig{
			Addr:     pc.Addr,
			Password: pc.Password,
			DB:       pc.DB,
		}), nil
	})

	mqhelper.RegisterProducer("kafka", func() (mq.IProducer, error) {
		kc := config.Current().Producer.Kafka
		return mqkafka.NewProducer(mqkafka.ProducerConfig{Addrs: kc.Addrs}), nil
	})

	mqhelper.RegisterProducer("httpsqs", func() (mq.IProducer, error) {
		hc := config.Current().Producer.HTTPSQS
		return mqhttpsqs.NewProducer(mqhttpsqs.ProducerConfig{
			Addr:       hc.Addr,
			Password:   hc.Password,
			TimeoutSec: hc.TimeoutSec,
		})
	})

	mqhelper.RegisterProducer("rabbitmq", func() (mq.IProducer, error) {
		rc := config.Current().Producer.RabbitMQ
		return mqrabbit.NewProducer(mqrabbit.ProducerConfig{
			URL:      rc.URL,
			Exchange: rc.Exchange,
		})
	})
}
`

// extractRefBlock 从参照文本按行提取注册块：自含 mark 的非注释行起，至其后首个
// 空行或 init 收尾 `}` 行（不含）——块与块以空行分隔，但各 init 末块直接接 `}`
// （pre-A2 形态：rabbitmq 为两 init 末块）。提取即块全文，逐字对照用（I1 精神：
// 行级判断，注释行不误命中）。
func extractRefBlock(t *testing.T, src, mark string) string {
	t.Helper()
	var (
		out        []string
		collecting bool
	)
	for _, line := range strings.Split(src, "\n") {
		if !collecting {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") && strings.Contains(line, mark) {
				collecting = true
				out = append(out, line)
			}
			continue
		}
		if trimmed := strings.TrimSpace(line); trimmed == "" || trimmed == "}" {
			break
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		t.Fatalf("参照文本未找到注册块 %q", mark)
	}
	return strings.Join(out, "\n")
}

// importFamilyPaths 提取文本中 gomooth/mq 驱动家族的 import 路径（出现序）。
func importFamilyPaths(t *testing.T, src string) []string {
	t.Helper()
	var paths []string
	for _, line := range strings.Split(src, "\n") {
		if p, ok := quotedImportPath(line); ok && strings.HasPrefix(p, "github.com/gomooth/mq") {
			paths = append(paths, p)
		}
	}
	return paths
}

// TestEnginesV2FixtureMatchesTemplate V2 fixture 与模板仓现行 engines.go 的
// byte 级比对（逐字性对账；模板仓为兄弟 checkout，不可达时跳过——本比对不替代
// 嵌入常量断言，只锁「fixture 未漂移于模板」）。
func TestEnginesV2FixtureMatchesTemplate(t *testing.T) {
	path := filepath.Join("..", "..", "..", "quick-server-template", "internal", "server", "queuer", "engines.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("模板仓不可达（%s），跳过 V2 fixture 比对", path)
	}
	if string(data) != enginesV2Fixture {
		t.Errorf("enginesV2Fixture 与 qst 现行 engines.go 不逐字（模板漂移？请同步 fixture）:\n--- 模板 ---\n%s\n--- fixture ---\n%s", data, enginesV2Fixture)
	}
}

// TestPreA2FixtureMatchesReference pre-A2 fixture 与参照 1（engine-blocks-pre-A2.go.txt）
// 的 byte 级比对——六注册块逐字性的锚点对账（workspace 文件，不可达时跳过）。
func TestPreA2FixtureMatchesReference(t *testing.T) {
	path := filepath.Join("..", "..", "..", "quick-server-template",
		".superpowers", "sdd", "2026-11-28-mq-redis-default-scaffold-cmds", "engine-blocks-pre-A2.go.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("参照文件不可达（%s），跳过 pre-A2 fixture 比对", path)
	}
	if string(data) != enginesPreA2Fixture {
		t.Errorf("enginesPreA2Fixture 与参照 1 不逐字:\n--- 参照 ---\n%s\n--- fixture ---\n%s", data, enginesPreA2Fixture)
	}
}

// TestDrivers 引擎表与驱动仓坐标（go get 用）。
func TestDrivers(t *testing.T) {
	want := map[string]Driver{
		"kafka":    {"github.com/gomooth/mq-kafka", "v0.3.0"},
		"httpsqs":  {"github.com/gomooth/mq-httpsqs", "v0.3.0"},
		"rabbitmq": {"github.com/gomooth/mq-rabbit", "v0.3.0"},
	}
	if !reflect.DeepEqual(Drivers, want) {
		t.Errorf("Drivers 表不符:\n得到: %+v\n期望: %+v", Drivers, want)
	}
}

// TestIsEnabled 正反例：基座（redis-only）redis 已接线、其余未接线；收敛前文本
// 三引擎均已接线。注释行不得误命中（I1）；半接线（仅消费块）按未启用计——
// IsEnabled 要求消费与生产两类注册均在。
func TestIsEnabled(t *testing.T) {
	cases := []struct {
		name, src, engine string
		want              bool
	}{
		{"V2 基座 redis 已接线", enginesV2Fixture, "redis", true},
		{"V2 基座 kafka 未接线", enginesV2Fixture, "kafka", false},
		{"V2 基座 rabbitmq 未接线", enginesV2Fixture, "rabbitmq", false},
		{"收敛前 kafka 已接线", enginesPreA2Fixture, "kafka", true},
		{"收敛前 httpsqs 已接线", enginesPreA2Fixture, "httpsqs", true},
		{"收敛前 rabbitmq 已接线", enginesPreA2Fixture, "rabbitmq", true},
	}
	for _, c := range cases {
		if got := IsEnabled(c.src, c.engine); got != c.want {
			t.Errorf("%s: IsEnabled = %v, 期望 %v", c.name, got, c.want)
		}
	}

	// 注释行不计为已接线（I1 先例：全文子串会被注释文本误命中）
	commented := enginesV2Fixture + "// mqhelper.RegisterEngine(\"kafka\", 假块\n// mqhelper.RegisterProducer(\"kafka\", 假块\n"
	if IsEnabled(commented, "kafka") {
		t.Errorf("注释行不得计为已接线")
	}

	// 半接线（仅消费块）按未启用计
	half := strings.Replace(enginesV2Fixture,
		"\t// NOTE: 新消费引擎注册块加在此处之前",
		consumeBlocks["kafka"]+"\n\n\t// NOTE: 新消费引擎注册块加在此处之前", 1)
	if IsEnabled(half, "kafka") {
		t.Errorf("半接线（仅消费块）应按未启用计")
	}

	// 空引擎恒为未接线（防 mark 退化为引擎名通配）
	if IsEnabled(enginesV2Fixture, "") {
		t.Errorf("空引擎应恒为未接线")
	}
}

// TestInsertEngineBlocks 逐引擎插块：消费块插消费锚前、生产块插生产锚前（块文本与
// 参照 1 逐字——从参照按行提取对照）；import 行按 gomooth/mq 家族路径序落位；
// 锚各恰 1 处且仍在块后；redis 注册不受扰；结果 gofmt 通过且稳定。
func TestInsertEngineBlocks(t *testing.T) {
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		out, err := InsertEngineBlocks("engines.go", enginesV2Fixture, engine)
		if err != nil {
			t.Fatalf("插入 %s 注册块失败: %v", engine, err)
		}
		if !strings.Contains(out, "mqhelper.RegisterEngine(\""+engine+"\"") {
			t.Errorf("插入 %s 后应含消费注册: %s", engine, out)
		}
		if !strings.Contains(out, "mqhelper.RegisterProducer(\""+engine+"\"") {
			t.Errorf("插入 %s 后应含生产注册: %s", engine, out)
		}
		if !strings.Contains(out, engineImports[engine]) {
			t.Errorf("插入 %s 后应含 import 行 %q:\n%s", engine, engineImports[engine], out)
		}
		if got := strings.Count(out, "\""+Drivers[engine].Pkg+"\""); got != 1 {
			t.Errorf("引擎 import 应恰 1 处，实际 %d 处", got)
		}
		// 锚各恰 1 处（块前插入不复制锚）
		for _, anchor := range []string{anchorConsume, anchorProduce} {
			if got := strings.Count(out, anchor); got != 1 {
				t.Errorf("插入 %s 后锚 %q 应恰 1 处，实际 %d 处:\n%s", engine, anchor, got, out)
			}
		}
		// redis 注册不受扰
		if got := strings.Count(out, "mqhelper.RegisterEngine(\"redis\""); got != 1 {
			t.Errorf("插入 %s 后 redis 消费注册应恰 1 处，实际 %d 处", engine, got)
		}
		// gofmt 通过且稳定（幂等格式化）
		formatted, ferr := format.Source([]byte(out))
		if ferr != nil {
			t.Fatalf("插入 %s 后语法非法: %v", engine, ferr)
		}
		if string(formatted) != out {
			t.Errorf("插入 %s 后应 gofmt 稳定:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", engine, formatted, out)
		}
		// 块文本与参照 1 逐字（消费/生产各一）
		if want := extractRefBlock(t, enginesPreA2Fixture, "mqhelper.RegisterEngine(\""+engine+"\","); !strings.Contains(out, want) {
			t.Errorf("%s 消费注册块与参照 1 不逐字:\n--- 参照块 ---\n%s\n--- 插入结果 ---\n%s", engine, want, out)
		}
		if want := extractRefBlock(t, enginesPreA2Fixture, "mqhelper.RegisterProducer(\""+engine+"\","); !strings.Contains(out, want) {
			t.Errorf("%s 生产注册块与参照 1 不逐字:\n--- 参照块 ---\n%s\n--- 插入结果 ---\n%s", engine, want, out)
		}
		// import 家族按路径有序（gofmt 序：mq < mq-httpsqs < mq-kafka < mq-rabbit < mq-redis）
		paths := importFamilyPaths(t, out)
		if len(paths) < 3 {
			t.Fatalf("插入 %s 后 gomooth/mq import 家族应 ≥3 行，实际 %d: %v", engine, len(paths), paths)
		}
		for i := 1; i < len(paths); i++ {
			if paths[i-1] > paths[i] {
				t.Errorf("import 家族应路径有序: %v", paths)
			}
		}
	}
}

// TestInsertEngineBlocksAllEngines 三引擎逐一插入（积累形态）：import 块与收敛前
// 形态逐字一致（家族齐序）；六注册块全部逐字；注册按插入序积累且锚恒在末位。
func TestInsertEngineBlocksAllEngines(t *testing.T) {
	src := enginesV2Fixture
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		out, err := InsertEngineBlocks("engines.go", src, engine)
		if err != nil {
			t.Fatalf("插入 %s 失败: %v", engine, err)
		}
		src = out
	}

	// import 块收敛为三段制序（importfmt：std/三方/本项目，段内字母序——
	// 无 std 时即三方段在前、本项目段在后）。注：参照 1 的 import 块本身非
	// 归一序——mq-redis 排在 mq-rabbit 前（字符串序 rabbit < redis）；带
	// 归一校验（importfmt 排序 import 块），故行序以三段制序为准——逐字性
	// 锚定在六个注册块与 import 行文本（别名+路径），非参照的 import 行序。
	wantImportBlock := `import (
	"github.com/gomooth/mq"
	mqhttpsqs "github.com/gomooth/mq-httpsqs"
	mqkafka "github.com/gomooth/mq-kafka"
	mqrabbit "github.com/gomooth/mq-rabbit"
	mqredis "github.com/gomooth/mq-redis"

	"server-api/internal/config"
	"server-api/internal/mqhelper"
)`
	if !strings.Contains(src, wantImportBlock) {
		t.Errorf("三引擎齐后 import 块应与收敛前形态逐字一致:\n%s", src)
	}

	// 六注册块逐字（参照 1 提取对照）
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		if want := extractRefBlock(t, enginesPreA2Fixture, "mqhelper.RegisterEngine(\""+engine+"\","); !strings.Contains(src, want) {
			t.Errorf("%s 消费注册块与参照 1 不逐字", engine)
		}
		if want := extractRefBlock(t, enginesPreA2Fixture, "mqhelper.RegisterProducer(\""+engine+"\","); !strings.Contains(src, want) {
			t.Errorf("%s 生产注册块与参照 1 不逐字", engine)
		}
	}

	// 注册按插入序积累（redis → kafka → httpsqs → rabbitmq），锚恒在各 init 末位
	consumeOrder := []string{
		"mqhelper.RegisterEngine(\"redis\"",
		"mqhelper.RegisterEngine(\"kafka\"",
		"mqhelper.RegisterEngine(\"httpsqs\"",
		"mqhelper.RegisterEngine(\"rabbitmq\"",
	}
	produceOrder := []string{
		"mqhelper.RegisterProducer(\"redis\"",
		"mqhelper.RegisterProducer(\"kafka\"",
		"mqhelper.RegisterProducer(\"httpsqs\"",
		"mqhelper.RegisterProducer(\"rabbitmq\"",
	}
	last := -1
	for _, mark := range consumeOrder {
		idx := strings.Index(src, mark)
		if idx < 0 || idx < last {
			t.Fatalf("消费注册应按插入序积累: %s", mark)
		}
		last = idx
	}
	if ai := strings.Index(src, anchorConsume); ai < 0 || ai < last {
		t.Errorf("消费锚应在全部消费注册块之后")
	}
	last = -1
	for _, mark := range produceOrder {
		idx := strings.Index(src, mark)
		if idx < 0 || idx < last {
			t.Fatalf("生产注册应按插入序积累: %s", mark)
		}
		last = idx
	}
	if ai := strings.Index(src, anchorProduce); ai < 0 || ai < last {
		t.Errorf("生产锚应在全部生产注册块之后")
	}

	// 锚各恰 1 处；gofmt 稳定
	for _, anchor := range []string{anchorConsume, anchorProduce} {
		if got := strings.Count(src, anchor); got != 1 {
			t.Errorf("锚 %q 应恰 1 处，实际 %d 处", anchor, got)
		}
	}
	formatted, err := format.Source([]byte(src))
	if err != nil {
		t.Fatalf("三引擎积累后语法非法: %v", err)
	}
	if string(formatted) != src {
		t.Errorf("三引擎积累后应 gofmt 稳定")
	}
}

// TestInsertEngineBlocksErrors 锚缺失（模板非 V2/被手改）报错；已含该引擎注册再插
// 报错（明确不重复）；未知引擎报错。
func TestInsertEngineBlocksErrors(t *testing.T) {
	// 消费锚缺失（手改/V1 形态）
	noConsume := strings.Replace(enginesV2Fixture, "\t// NOTE: 新消费引擎注册块加在此处之前\n", "", 1)
	if _, err := InsertEngineBlocks("engines.go", noConsume, "kafka"); err == nil || !strings.Contains(err.Error(), "锚") {
		t.Errorf("消费锚缺失应报错（提示模板非 V2/被手改），得到: %v", err)
	}
	// 生产锚缺失
	noProduce := strings.Replace(enginesV2Fixture, "\t// NOTE: 新生产引擎注册块加在此处之前\n", "", 1)
	if _, err := InsertEngineBlocks("engines.go", noProduce, "kafka"); err == nil || !strings.Contains(err.Error(), "锚") {
		t.Errorf("生产锚缺失应报错，得到: %v", err)
	}
	// 双锚全无（V1 形态）
	noAnchors := strings.Replace(noConsume, "\t// NOTE: 新生产引擎注册块加在此处之前\n", "", 1)
	if _, err := InsertEngineBlocks("engines.go", noAnchors, "kafka"); err == nil || !strings.Contains(err.Error(), "锚") {
		t.Errorf("双锚缺失应报错，得到: %v", err)
	}
	// 幂等：已含该引擎注册再插报错（不静默跳过——明确不重复）
	out, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "kafka")
	if err != nil {
		t.Fatalf("首次插入 kafka 失败: %v", err)
	}
	if _, err := InsertEngineBlocks("engines.go", out, "kafka"); err == nil || !strings.Contains(err.Error(), "已含") {
		t.Errorf("重复插入应报错（明确不重复），得到: %v", err)
	}
	// 收敛前文本（kafka 已在）再插报错
	if _, err := InsertEngineBlocks("engines.go", enginesPreA2Fixture, "kafka"); err == nil || !strings.Contains(err.Error(), "已含") {
		t.Errorf("已含引擎再插应报错，得到: %v", err)
	}
	// 未知引擎
	if _, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "nats"); err == nil {
		t.Errorf("未知引擎应报错")
	}
}

// TestConfigSections 配置段 golden 断言（源：qst 收敛前 config.example.toml 的
// [consumer.<engine>]/[producer.<engine>] 段，注释风格对齐——段内无注释、键对齐；
// consumer.rabbitmq 原例未列，按 producer.rabbitmq 同形补齐——字段对齐
// consumerConfig.RabbitMQ 的 URL/Exchange）。
func TestConfigSections(t *testing.T) {
	cases := []struct{ engine, want string }{
		{"kafka", `    [consumer.kafka]
    addrs   = ["127.0.0.1:9092"]

    [producer.kafka]
    addrs   = ["127.0.0.1:9092"]
`},
		{"httpsqs", `    [consumer.httpsqs]
    addr    = "127.0.0.1:1218"
    auth    = ""
    timeout = 10

    [producer.httpsqs]
    addr    = "127.0.0.1:1218"
    auth    = ""
    timeout = 3
`},
		{"rabbitmq", `    [consumer.rabbitmq]
    url      = "amqp://guest:guest@127.0.0.1:5672/"
    exchange = ""

    [producer.rabbitmq]
    url      = "amqp://guest:guest@127.0.0.1:5672/"
    exchange = ""
`},
	}
	for _, c := range cases {
		if got := ConfigSections(c.engine); got != c.want {
			t.Errorf("ConfigSections(%q) golden 不符:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", c.engine, c.want, got)
		}
	}
	if got := ConfigSections("nats"); got != "" {
		t.Errorf("未知引擎应返回空串，实际 %q", got)
	}
}

// TestAppendConfigSections 配置段追加（Enable ④ 的文件侧纯逻辑，exec 链归 B8 e2e）：
// 两配置文件存在才动；EOF 追加、段间空行、尾随换行归一（单空行分隔）；段已存在
// 跳过（幂等零写入）；半存在只补缺段。
func TestAppendConfigSections(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "storage", "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	example := filepath.Join(cfgDir, "config.example.toml")
	base := "[producer]\nengine = \"redis\"\n\n    [producer.redis]\n    db      = 3\n\n"
	if err := os.WriteFile(example, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}

	// config.toml 不存在（存在才动）——仅 example 被追加
	if err := appendConfigSections(dir, "kafka"); err != nil {
		t.Fatalf("追加配置段失败: %v", err)
	}
	got, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	want := base + "    [consumer.kafka]\n    addrs   = [\"127.0.0.1:9092\"]\n\n    [producer.kafka]\n    addrs   = [\"127.0.0.1:9092\"]\n"
	if string(got) != want {
		t.Errorf("配置段追加不符:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", want, got)
	}

	// 幂等：两段齐备零写入
	if err := appendConfigSections(dir, "kafka"); err != nil {
		t.Fatal(err)
	}
	got2, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	if string(got2) != want {
		t.Errorf("段已存在应跳过（零写入）:\n%s", got2)
	}

	// 半存在（生产段已在、尾随无空行）：只补消费段，分隔归一
	half := "[producer]\nengine = \"redis\"\n\n    [producer.kafka]\n    addrs   = [\"127.0.0.1:9092\"]\n"
	if err := os.WriteFile(example, []byte(half), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := appendConfigSections(dir, "kafka"); err != nil {
		t.Fatal(err)
	}
	got3, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	wantHalf := half + "\n    [consumer.kafka]\n    addrs   = [\"127.0.0.1:9092\"]\n"
	if string(got3) != wantHalf {
		t.Errorf("半存在应只补缺段:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", wantHalf, got3)
	}
}
