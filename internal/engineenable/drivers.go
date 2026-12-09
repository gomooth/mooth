// Package engineenable 引擎连带启用（B7）：add-consumer/add-producer 传非 redis
// 引擎时，把该引擎的 wiring 连带加进 quick-server-template 模板仓——go.mod 依赖
// （go get）+ engines.go 注册块（锚前插入，块文本逐字复制模板 A2 收敛前形态）+
// go mod tidy + 配置段追加。独立于 newmod：本包管模板仓平台文件（engines.go/
// config），非模块树。引擎先行、模块文件后写——启用失败中止时调用方模块侧未动。
package engineenable

// EnginesRelPath 引擎注册文件在模板仓内的相对路径（cmd wiring 读 cwd 下此文件
// 判断接线态，Enable 写回同一文件）。
const EnginesRelPath = "internal/server/queuer/engines.go"

// Driver 引擎驱动仓坐标（go get 用）。
type Driver struct {
	Pkg     string // 驱动仓 import 路径（如 github.com/gomooth/mq-kafka）
	Version string // go get 锁定版本
}

// Drivers 引擎名 → 驱动仓坐标。redis 为缺省引擎、模板已接线，不在表内（无连带
// 启用）；新引擎接入时补此表 + 下方注册块/配置段文本。
//
// Version 是钉版：go get 按它写入模板仓 go.mod，同一版本的 mooth 写入的驱动
// 版本恒定。mooth 发版前把本表对齐到各引擎的最新 tag；引擎在两次 mooth 发版
// 之间发了新版时，钉版不是最新属正常，mooth doctor 会提示 go.mod 里的驱动
// 版本与钉版不一致。
var Drivers = map[string]Driver{
	"kafka":    {"github.com/gomooth/mq-kafka", "v0.9.4"},
	"httpsqs":  {"github.com/gomooth/mq-httpsqs", "v0.9.3"},
	"rabbitmq": {"github.com/gomooth/mq-rabbit", "v0.9.3"},
}

// engineImports 引擎 → import 行（别名对齐模板 A2 收敛前 engines.go：mqkafka/
// mqhttpsqs/mqrabbit；插入按 gomooth/mq 家族路径序落位——mq < mq-httpsqs <
// mq-kafka < mq-redis < mq-rabbit）。
var engineImports = map[string]string{
	"kafka":    "\tmqkafka \"github.com/gomooth/mq-kafka\"",
	"httpsqs":  "\tmqhttpsqs \"github.com/gomooth/mq-httpsqs\"",
	"rabbitmq": "\tmqrabbit \"github.com/gomooth/mq-rabbit\"",
}

// 六个注册块——逐字复制 qst A2 收敛前 engines.go（参照：qst 仓 workspace 文件
// .superpowers/sdd/2026-11-28-mq-redis-default-scaffold-cmds/engine-blocks-pre-A2.go.txt），
// config.Current() 闭包形态不变；固定文本不模板化（六块即终态形态），引擎升级时
// 以 qst 仓现行文本同步。缩进逐字保留（块基线 1 tab，锚行同层）。
const (
	consumeBlockKafka = `	mqhelper.RegisterEngine("kafka", func() (mq.IConsumeServer, error) {
		return mqkafka.NewEngine(mqkafka.EngineConfig{
			Addrs:         config.Current().Consumer.Kafka.Addrs,
			FailedHandler: failedHandler,
		})
	})`

	consumeBlockHTTPSQS = `	mqhelper.RegisterEngine("httpsqs", func() (mq.IConsumeServer, error) {
		hc := config.Current().Consumer.HTTPSQS
		return mqhttpsqs.NewEngine(mqhttpsqs.EngineConfig{
			Addr:          hc.Addr,
			Password:      hc.Password,
			TimeoutSec:    hc.Timeout,
			FailedHandler: failedHandler,
		})
	})`

	consumeBlockRabbitMQ = `	mqhelper.RegisterEngine("rabbitmq", func() (mq.IConsumeServer, error) {
		rc := config.Current().Consumer.RabbitMQ
		return mqrabbit.NewEngine(mqrabbit.EngineConfig{
			URL:           rc.URL,
			Exchange:      rc.Exchange,
			FailedHandler: failedHandler,
		})
	})`

	produceBlockKafka = `	mqhelper.RegisterProducer("kafka", func() (mq.IProducer, error) {
		kc := config.Current().Producer.Kafka
		return mqkafka.NewProducer(mqkafka.ProducerConfig{Addrs: kc.Addrs})
	})`

	produceBlockHTTPSQS = `	mqhelper.RegisterProducer("httpsqs", func() (mq.IProducer, error) {
		hc := config.Current().Producer.HTTPSQS
		return mqhttpsqs.NewProducer(mqhttpsqs.ProducerConfig{
			Addr:       hc.Addr,
			Password:   hc.Password,
			TimeoutSec: hc.TimeoutSec,
		})
	})`

	produceBlockRabbitMQ = `	mqhelper.RegisterProducer("rabbitmq", func() (mq.IProducer, error) {
		rc := config.Current().Producer.RabbitMQ
		return mqrabbit.NewProducer(mqrabbit.ProducerConfig{
			URL:      rc.URL,
			Exchange: rc.Exchange,
		})
	})`
)

var (
	consumeBlocks = map[string]string{
		"kafka":    consumeBlockKafka,
		"httpsqs":  consumeBlockHTTPSQS,
		"rabbitmq": consumeBlockRabbitMQ,
	}
	produceBlocks = map[string]string{
		"kafka":    produceBlockKafka,
		"httpsqs":  produceBlockHTTPSQS,
		"rabbitmq": produceBlockRabbitMQ,
	}
)

// configConsumeSections/configProduceSections 各引擎 TOML 段——文本源 qst 收敛前
// config.example.toml（38fef4c）的 [consumer.<engine>]/[producer.<engine>] 段，
// 注释风格对齐（段内无注释、键对齐、4 空格缩进随 [consumer]/[producer] 子段）；
// consumer.rabbitmq 原例未列，按 producer.rabbitmq 同形补齐（字段对齐
// consumerConfig.RabbitMQ 的 url/exchange）。
var (
	configConsumeSections = map[string]string{
		"kafka": `    [consumer.kafka]
    addrs   = ["127.0.0.1:9092"]
`,
		"httpsqs": `    [consumer.httpsqs]
    addr    = "127.0.0.1:1218"
    auth    = ""
    timeout = 10
`,
		"rabbitmq": `    [consumer.rabbitmq]
    url      = "amqp://guest:guest@127.0.0.1:5672/"
    exchange = ""
`,
	}
	configProduceSections = map[string]string{
		"kafka": `    [producer.kafka]
    addrs   = ["127.0.0.1:9092"]
`,
		"httpsqs": `    [producer.httpsqs]
    addr    = "127.0.0.1:1218"
    auth    = ""
    timeout = 3
`,
		"rabbitmq": `    [producer.rabbitmq]
    url      = "amqp://guest:guest@127.0.0.1:5672/"
    exchange = ""
`,
	}
)
