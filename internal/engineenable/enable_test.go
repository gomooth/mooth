package engineenable

import (
	"context"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// enginesV2Fixture 模板仓现行 engines.go（redis-only + 消费/生产双锚，
// 锚在各自 init 的 redis 块后）——InsertEngineBlocks 的插入目标形态，逐字嵌入。
// TestEnginesV2FixtureMatchesTemplate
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
	goredis "github.com/redis/go-redis/v9"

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
		// 库号与密码必须经连接选项透传：mq-redis 的 NewProducer 只读
		// ProducerConfig.Addr，Password/DB 字段不生效——不透传即恒连 DB 0 且不带
		// 认证，与上方按配置取库的消费引擎不同库，消息静默丢失且无报错
		// （对照：消费引擎由 NewEngine 内部完成同款透传）。
		return mqredis.NewProducer(mqredis.ProducerConfig{
			Addr:     pc.Addr,
			Password: pc.Password,
			DB:       pc.DB,
		}, mqredis.WithProducerRedisConfig(&goredis.Options{
			Addr:     pc.Addr,
			Password: pc.Password,
			DB:       pc.DB,
		}))
	})

	// NOTE: 新生产引擎注册块加在此处之前
}
`

// enginesNoAnchorFixture 无锚形态的 engines.go（redis+三引擎）——六个注册
// 块的逐字性参照（逐字嵌入；byte 级比对见 TestNoAnchorFixtureMatchesReference）；
// 插块输出按行提取本参照的块文本对照。
const enginesNoAnchorFixture = `// engines.go 全仓唯一 MQ 驱动 wiring 点：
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
		})
	})

	mqhelper.RegisterProducer("kafka", func() (mq.IProducer, error) {
		kc := config.Current().Producer.Kafka
		return mqkafka.NewProducer(mqkafka.ProducerConfig{Addrs: kc.Addrs})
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
// （无锚形态：rabbitmq 为两 init 末块）。提取即块全文，逐字对照用。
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
		t.Errorf("enginesV2Fixture 与模板仓现行 engines.go 不逐字（模板漂移？请同步 fixture）:\n--- 模板 ---\n%s\n--- fixture ---\n%s", data, enginesV2Fixture)
	}
}

// TestNoAnchorFixtureMatchesReference 无锚 fixture 与模板仓参照文件
// 的 byte 级比对——六注册块逐字性的锚点对账（模板仓工作区文件，不可达时跳过）。
func TestNoAnchorFixtureMatchesReference(t *testing.T) {
	path := filepath.Join("..", "..", "..", "quick-server-template",
		".superpowers", "sdd", "2026-11-28-mq-redis-default-scaffold-cmds", "engine-blocks-pre-A2.go.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("参照文件不可达（%s），跳过无锚 fixture 比对", path)
	}
	if string(data) != enginesNoAnchorFixture {
		t.Errorf("enginesNoAnchorFixture 与参照文件不逐字:\n--- 参照 ---\n%s\n--- fixture ---\n%s", data, enginesNoAnchorFixture)
	}
}

// TestDrivers 引擎表结构：引擎键集与驱动仓坐标固定；版本须是正式 tag 形态
// （v主.次.修订）——分支名或伪版本会让 go get 写入 go.mod 的版本随时间漂移，
// 钉版就不再恒定。具体取值不在此写死（随引擎发版更新），另由
// TestDriversResolvable 守护「钉版可解析」、TestEnableWritesPinnedVersion
// 守护「启用写入 go.mod 的版本等于表内版本」。
func TestDrivers(t *testing.T) {
	wantPkgs := map[string]string{
		"kafka":    "github.com/gomooth/mq-kafka",
		"httpsqs":  "github.com/gomooth/mq-httpsqs",
		"rabbitmq": "github.com/gomooth/mq-rabbit",
	}
	if len(Drivers) != len(wantPkgs) {
		t.Errorf("Drivers 应含 %d 个引擎，实际 %d: %v", len(wantPkgs), len(Drivers), Drivers)
	}
	releaseTag := regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	for engine, pkg := range wantPkgs {
		drv, ok := Drivers[engine]
		if !ok {
			t.Errorf("Drivers 缺引擎 %q", engine)
			continue
		}
		if drv.Pkg != pkg {
			t.Errorf("Drivers[%q].Pkg = %q, 期望 %q", engine, drv.Pkg, pkg)
		}
		if !releaseTag.MatchString(drv.Version) {
			t.Errorf("Drivers[%q].Version = %q，应为正式 tag 形态（v主.次.修订）", engine, drv.Version)
		}
	}
}

// TestDriversResolvable 钉版逐引擎可解析：表里的 <驱动仓>@<版本> 须是模块
// 代理上真实存在的版本——钉版写错时连带启用在 go get 一步即失败。真走模块
// 代理（本地模块缓存已有的版本不联网）。模块代理不可达时跳过并写明原因；
// 版本不存在之类的报错不是网络问题，按失败处理。
func TestDriversResolvable(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的钉版解析")
	}
	// 在临时目录执行：不在 mooth 模块内跑 go mod download，本仓 go.sum 不受影响
	work := t.TempDir()
	for _, engine := range driverEngines() {
		drv := Drivers[engine]
		if err := moduleResolvable(work, drv.Pkg, drv.Version); err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Errorf("%s 的钉版 %s@%s 不可解析: %v", engine, drv.Pkg, drv.Version, err)
		}
	}
}

// TestNetworkFailureClassification 上一用例的跳过判据（报错文本取自实测）：
// 版本不存在必须判为「不是网络问题」，否则钉版写错会被跳过；版本号里的数字
// 不得被当成 HTTP 状态码。
func TestNetworkFailureClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"版本不存在", errors.New("reading https://goproxy.cn/github.com/gomooth/mq-kafka/@v/v9.9.9.info: 404 Not Found\n\tserver response: not found: github.com/gomooth/mq-kafka@v9.9.9: invalid version: unknown revision v9.9.9"), false},
		{"版本号里的数字不当作状态码", errors.New("github.com/gomooth/mq-kafka@v0.503.0: invalid version: unknown revision v0.503.0"), false},
		{"连接被拒", errors.New(`Get "https://127.0.0.1:1/github.com/gomooth/mq-kafka/@v/v.info": dial tcp 127.0.0.1:1: connect: connection refused`), true},
		{"域名解析失败", errors.New("dial tcp: lookup nonexistent-proxy.invalid: no such host"), true},
		{"代理返回 502", errors.New("reading http://127.0.0.1:18999/github.com/gomooth/mq-kafka/@v/v.info: 502 Bad Gateway"), true},
		{"关闭了模块代理", errors.New("github.com/gomooth/mq-kafka@v: module lookup disabled by GOPROXY=off"), true},
		{"解析超时", fmt.Errorf("%w: signal: killed", errModuleProbeTimeout), true},
	}
	for _, c := range cases {
		if got := networkFailure(c.err); got != c.want {
			t.Errorf("%s: networkFailure = %v, 期望 %v（报错: %v）", c.name, got, c.want, c.err)
		}
	}
}

// TestEnableWritesPinnedVersion 连带启用写入 go.mod 的引擎驱动版本等于钉版表
// 内的版本（真跑 Enable 的 go get 与 go mod tidy，需要模块代理）。驱动版本
// 若不取自钉版表（另写一处，或取了 latest），同一版本的 mooth 写入 go.mod
// 的版本就会漂移。
func TestEnableWritesPinnedVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的启用验证")
	}
	dir := writeEnableFixture(t)
	drv := Drivers["kafka"]
	var err error
	captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
	if err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("启用 kafka 失败: %v", err)
	}
	goModSrc, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := goModRequireVersion(string(goModSrc), drv.Pkg)
	if !ok {
		t.Fatalf("启用后 go.mod 应含 %s 依赖行，实际:\n%s", drv.Pkg, goModSrc)
	}
	if got != drv.Version {
		t.Errorf("启用后 go.mod 的 %s 版本为 %s，应等于钉版 %s", drv.Pkg, got, drv.Version)
	}
}

// TestEnableWritesNewPathAndRemovesLegacy 旧布局仓上的写者迁移：仓根还留着
// 旧落点 .mooth-engines.toml 时，Enable 成功后归属写入新落点 .mooth/engines.toml
// （旧落点里的既有登记一并并入），旧落点消失（真跑 go get，需要模块缓存或代理）。
func TestEnableWritesNewPathAndRemovesLegacy(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的启用验证")
	}
	dir := writeEnableFixture(t)
	legacySrc := "[httpsqs]\nmodules = [\"oldmod\"]\n"
	if err := os.WriteFile(filepath.Join(dir, moothpaths.LegacyEnginesFile), []byte(legacySrc), 0o644); err != nil {
		t.Fatal(err)
	}
	var err error
	captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
	if err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("启用 kafka 失败: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, moothpaths.EnginesFile))
	if err != nil {
		t.Fatalf("启用后新落点 %s 应存在: %v", moothpaths.EnginesFile, err)
	}
	if !strings.Contains(string(got), "[kafka]") || !strings.Contains(string(got), `modules = ["demo"]`) {
		t.Errorf("新落点应含新登记 kafka→demo:\n%s", got)
	}
	owners, err := LoadOwners(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Owners{"httpsqs": {"oldmod"}, "kafka": {"demo"}}
	if !reflect.DeepEqual(owners, want) {
		t.Errorf("归属表应含新登记并保留旧落点的既有登记, got %v, 期望 %v", owners, want)
	}
	if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyEnginesFile)); !os.IsNotExist(err) {
		t.Errorf("启用成功后旧落点 %s 应消失, stat err=%v", moothpaths.LegacyEnginesFile, err)
	}
}

// 连带启用最小夹具：module 名与 engines.go 基座文本同模板仓；engines.go 所
// import 的本地包（config / mqhelper）各给一份最小桩，同包的 failedHandler
// 补一份同签名的桩——Enable 的 go mod tidy 要解析全部 import 才能走通。
// config 桩的字段形状同模板仓（消费、生产两侧的 HTTPSQS 字段名不同），mq 与
// mq-redis 的版本取模板仓现行值。
const (
	enableFixtureGoMod = `module server-api

go 1.27

require (
	github.com/gomooth/mq v0.9.2
	github.com/gomooth/mq-redis v0.9.2
)
`
	enableFixtureConfig = `package config

type redisConfig struct {
	Addr     string
	Password string
	DB       int
}

type consumerConfig struct {
	Engine   string
	Redis    redisConfig
	Kafka    struct{ Addrs []string }
	HTTPSQS  struct {
		Addr     string
		Password string
		Timeout  int64
	}
	RabbitMQ struct {
		URL      string
		Exchange string
	}
}

type producerConfig struct {
	Engine   string
	Redis    redisConfig
	Kafka    struct{ Addrs []string }
	HTTPSQS  struct {
		Addr       string
		Password   string
		TimeoutSec int64
	}
	RabbitMQ struct {
		URL      string
		Exchange string
	}
}

type rootConfig struct {
	Consumer consumerConfig
	Producer producerConfig
}

func Current() rootConfig { return rootConfig{} }
`
	enableFixtureMQHelper = `package mqhelper

import "github.com/gomooth/mq"

type EngineFactory func() (mq.IConsumeServer, error)

type ProducerFactory func() (mq.IProducer, error)

func RegisterEngine(name string, factory EngineFactory) {}

func RegisterProducer(name string, factory ProducerFactory) {}
`
	// failedHandler 在模板仓属 queuer 包（与 engines.go 同包，定义在 server.go）
	enableFixtureQueuerServer = `package queuer

import (
	"context"

	"github.com/gomooth/mq"
)

func failedHandler(ctx context.Context, msg mq.Message, err error) {}
`
	// 配置文件夹具与模板一致，以空行结尾（启用再拆除后应回到这一形态）
	enableFixtureConfigToml = "[consumer]\nengine = \"redis\"\n\n[producer]\nengine = \"redis\"\n\n"
)

// writeEnableFixture 在临时目录落最小模板仓夹具，返回仓根。
func writeEnableFixture(t *testing.T) string {
	t.Helper()
	files := map[string]string{
		"go.mod":                             enableFixtureGoMod,
		EnginesRelPath:                       enginesV2Fixture,
		"internal/server/queuer/server.go":   enableFixtureQueuerServer,
		"internal/config/config.go":          enableFixtureConfig,
		"internal/mqhelper/mqhelper.go":      enableFixtureMQHelper,
		"storage/config/config.example.toml": enableFixtureConfigToml,
	}
	dir := t.TempDir()
	for rel, src := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// 下面的 goModRequireVersion 与 internal/preflight/doctor.go 的同名函数逐字
// 一致（internal 包间不导出私有原语，测试自持一份），修改时两处同步。

// goModRequireVersion 读 go.mod 里 pkg 的 require 版本：(版本, 是否依赖)。
// 只有单行 require（「require <pkg> <版本>」）与 require 块（「require (」或
// 括号粘连的「require(」开块，到收块的「)」之间）内的行（「\t<pkg> <版本> //
// indirect」）算依赖行，行尾注释不计；模块路径按整段比较，同前缀的其他模块
// 不算。replace / exclude / retract 等其它指令的块内行一律不算：块内 replace
// 行（「\t<pkg> => ../路径」）与 exclude 行（「\t<pkg> <版本>」）的首字段同样
// 是模块路径，只按首字段匹配会把它们误认成依赖行。
func goModRequireVersion(goModSrc, pkg string) (string, bool) {
	// 所在块的指令名（require / replace / exclude …），空串表示不在块内
	block := ""
	for _, line := range strings.Split(goModSrc, "\n") {
		if before, _, found := strings.Cut(line, "//"); found {
			line = before
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if block != "" {
			switch {
			case fields[0] == ")":
				block = ""
			case block == "require" && fields[0] == pkg && len(fields) >= 2:
				return fields[1], true
			}
			continue
		}
		switch {
		case len(fields) == 2 && fields[1] == "(": // 「<指令> (」开块
			block = fields[0]
		case len(fields) == 1 && strings.HasSuffix(fields[0], "("): // 「<指令>(」括号粘连开块
			if name := strings.TrimSuffix(fields[0], "("); name != "" {
				block = name
			}
		case fields[0] == "require" && len(fields) >= 3 && fields[1] == pkg:
			return fields[2], true
		}
	}
	return "", false
}

// TestGoModRequireVersionGluedBlockOpen 开块括号与指令名粘连（「require(」）
// 时块照常识别：块内行读出版本；replace( / exclude( 粘连开块的块内行不误认
// 成依赖行。用例与 preflight 的 TestEnginePinDeltas 同步（函数本体两处逐字
// 一致，测试也成对维护）。
func TestGoModRequireVersionGluedBlockOpen(t *testing.T) {
	pkg := Drivers["kafka"].Pkg
	cases := []struct {
		name     string
		goModSrc string
		want     string
		ok       bool
	}{
		{"require( 粘连开块", "require(\n\t" + pkg + " v1.2.3 // indirect\n)\n", "v1.2.3", true},
		{"replace( 粘连开块", "replace(\n\t" + pkg + " => ../mq-kafka\n)\n", "", false},
		{"exclude( 粘连开块", "exclude(\n\t" + pkg + " v1.2.3\n)\n", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			version, ok := goModRequireVersion(c.goModSrc, pkg)
			if version != c.want || ok != c.ok {
				t.Errorf("goModRequireVersion = (%q, %v)，期望 (%q, %v)\ngo.mod:\n%s", version, ok, c.want, c.ok, c.goModSrc)
			}
		})
	}
}

// driverEngines 钉版表的引擎名，按名升序（遍历顺序稳定）。
func driverEngines() []string {
	engines := make([]string, 0, len(Drivers))
	for engine := range Drivers {
		engines = append(engines, engine)
	}
	slices.Sort(engines)
	return engines
}

// moduleProbeTimeout 模块解析的时限：代理无响应时不能让用例一直挂着。
const moduleProbeTimeout = 60 * time.Second

// errModuleProbeTimeout 模块解析超时（网络无响应的特征）。
var errModuleProbeTimeout = errors.New("go mod download 超时")

// moduleResolvable 在 dir 执行 go mod download -json <模块>@<版本>，解析失败时
// 返回带原始报错的 error。
func moduleResolvable(dir, pkg, version string) error {
	ctx, cancel := context.WithTimeout(context.Background(), moduleProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "mod", "download", "-json", pkg+"@"+version)
	cmd.Dir = dir
	cmd.Env = proxyOnlyEnv()
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("%w（%s 内无响应）: %s", errModuleProbeTimeout, moduleProbeTimeout, strings.TrimSpace(string(out)))
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// proxyOnlyEnv 模块解析子进程的环境：沿用宿主环境，模块代理列表去掉直连
// 回退（direct）。版本不存在时直连源可能长时间无响应，报错被拖成超时后就
// 与网络故障分不清；只走代理时「版本不存在」稳定表现为 404。宿主未配代理
// （或只配了 direct）时关闭代理查询，已缓存模块照常解析。
func proxyOnlyEnv() []string {
	proxies := goEnvGOPROXY()
	var kept []string
	for _, p := range strings.Split(proxies, ",") {
		if !strings.EqualFold(strings.TrimSpace(p), "direct") {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	if len(kept) == 0 {
		kept = []string{"off"}
	}
	return append(os.Environ(), "GOPROXY="+strings.Join(kept, ","))
}

// goEnvGOPROXY go 工具认定的有效 GOPROXY：go env -w 写进配置文件的值不在
// 进程环境变量里（os.Getenv 读不到），只有 go env 读得到；执行失败或为空时
// 回退进程环境变量。
func goEnvGOPROXY() string {
	if out, err := exec.Command("go", "env", "GOPROXY").Output(); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			return v
		}
	}
	return os.Getenv("GOPROXY")
}

// networkErrMarks 模块代理不可达类报错的特征：命中即视为网络不可用。HTTP
// 状态码带冒号与空格（代理报错写作「reading <url>: 502 Bad Gateway」），不会
// 误中版本号里的数字。表宽窄的两处取舍：
//   - 裸 "EOF" 偏宽（理论上可能命中非网络原因的输出截断），保留是因为代理
//     截断连接的常见形态（unexpected EOF 等）都落在这个词上，收窄成精确清单
//     维护面更大；误命中的代价只是用例被跳过，比把网络抖动判成钉版写错代价低。
//   - 429/500 入表：go 模块代理协议对「版本不存在」规定必须回 404/410，
//     429/500 只会是服务端故障或限流（即时不可用），跳过是正确方向。
var networkErrMarks = []string{
	"dial tcp", "no such host", "i/o timeout", "connection refused",
	"TLS handshake", "EOF", "proxyconnect", "context deadline exceeded",
	"module lookup disabled", ": 408", ": 429", ": 500", ": 502", ": 503", ": 504",
}

// networkFailure 判断依赖模块代理的报错是否源于网络不可用。版本不存在
// （404 / unknown revision）之类的报错不属于此类——钉版写错不得被当成网络
// 问题跳过。
func networkFailure(err error) bool {
	if errors.Is(err, errModuleProbeTimeout) {
		return true
	}
	msg := err.Error()
	return slices.ContainsFunc(networkErrMarks, func(mark string) bool { return strings.Contains(msg, mark) })
}

// captureStdout 在 fn 执行期间接管标准输出（Enable 会打印部署决策提醒，
// 不让它混进测试输出）。fn 正常返回后关闭写端再排空读端；读端 defer 关闭。
func captureStdout(t *testing.T, fn func()) {
	t.Helper()
	saved := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	os.Stdout = w
	defer func() { os.Stdout = saved }()
	fn()
	w.Close()
	_, _ = io.Copy(io.Discard, r)
}

// TestIsEnabled 正反例：基座（redis-only）redis 已接线、其余未接线；无锚文本
// 三引擎均已接线。注释行不得误命中；半接线（仅消费块）按未启用计——
// IsEnabled 要求消费与生产两类注册均在。
func TestIsEnabled(t *testing.T) {
	cases := []struct {
		name, src, engine string
		want              bool
	}{
		{"V2 基座 redis 已接线", enginesV2Fixture, "redis", true},
		{"V2 基座 kafka 未接线", enginesV2Fixture, "kafka", false},
		{"V2 基座 rabbitmq 未接线", enginesV2Fixture, "rabbitmq", false},
		{"无锚形态 kafka 已接线", enginesNoAnchorFixture, "kafka", true},
		{"无锚形态 httpsqs 已接线", enginesNoAnchorFixture, "httpsqs", true},
		{"无锚形态 rabbitmq 已接线", enginesNoAnchorFixture, "rabbitmq", true},
	}
	for _, c := range cases {
		if got := IsEnabled(c.src, c.engine); got != c.want {
			t.Errorf("%s: IsEnabled = %v, 期望 %v", c.name, got, c.want)
		}
	}

	// 注释行不计为已接线（全文子串会被注释文本误命中）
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
// 无锚 fixture 逐字——从 fixture 按行提取对照）；import 行按 gomooth/mq 家族路径序落位；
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
		// 两个注册块各自紧贴标记注释（标记在上、注册块在下）
		for _, block := range []string{consumeBlocks[engine], produceBlocks[engine]} {
			if !strings.Contains(out, "// "+engineMarker(engine)+"\n"+block) {
				t.Errorf("%s 注册块的上一行应是标记注释:\n%s", engine, out)
			}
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
		// 块文本与无锚 fixture 逐字（消费/生产各一）
		if want := extractRefBlock(t, enginesNoAnchorFixture, "mqhelper.RegisterEngine(\""+engine+"\","); !strings.Contains(out, want) {
			t.Errorf("%s 消费注册块与无锚 fixture 不逐字:\n--- 参照块 ---\n%s\n--- 插入结果 ---\n%s", engine, want, out)
		}
		if want := extractRefBlock(t, enginesNoAnchorFixture, "mqhelper.RegisterProducer(\""+engine+"\","); !strings.Contains(out, want) {
			t.Errorf("%s 生产注册块与无锚 fixture 不逐字:\n--- 参照块 ---\n%s\n--- 插入结果 ---\n%s", engine, want, out)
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

// TestInsertEngineBlocksAllEngines 三引擎逐一插入（积累形态）：import 块与全引擎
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
	// 无 std 时即三方段在前、本项目段在后）。注：无锚 fixture 的 import 块
	// 本身非归一序——mq-redis 排在 mq-rabbit 前（字符串序 rabbit < redis）；带
	// 归一校验（importfmt 排序 import 块），故行序以三段制序为准——逐字性
	// 锚定在六个注册块与 import 行文本（别名+路径），非参照的 import 行序。
	wantImportBlock := `import (
	"github.com/gomooth/mq"
	mqhttpsqs "github.com/gomooth/mq-httpsqs"
	mqkafka "github.com/gomooth/mq-kafka"
	mqrabbit "github.com/gomooth/mq-rabbit"
	mqredis "github.com/gomooth/mq-redis"
	goredis "github.com/redis/go-redis/v9"

	"server-api/internal/config"
	"server-api/internal/mqhelper"
)`
	if !strings.Contains(src, wantImportBlock) {
		t.Errorf("三引擎齐后 import 块与全引擎形态不符:\n%s", src)
	}

	// 六注册块逐字（无锚 fixture 提取对照）
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		if want := extractRefBlock(t, enginesNoAnchorFixture, "mqhelper.RegisterEngine(\""+engine+"\","); !strings.Contains(src, want) {
			t.Errorf("%s 消费注册块与无锚 fixture 不逐字", engine)
		}
		if want := extractRefBlock(t, enginesNoAnchorFixture, "mqhelper.RegisterProducer(\""+engine+"\","); !strings.Contains(src, want) {
			t.Errorf("%s 生产注册块与无锚 fixture 不逐字", engine)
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
	// 无锚文本（kafka 已在）再插报错
	if _, err := InsertEngineBlocks("engines.go", enginesNoAnchorFixture, "kafka"); err == nil || !strings.Contains(err.Error(), "已含") {
		t.Errorf("已含引擎再插应报错，得到: %v", err)
	}
	// 未知引擎
	if _, err := InsertEngineBlocks("engines.go", enginesV2Fixture, "nats"); err == nil {
		t.Errorf("未知引擎应报错")
	}
}

// TestConfigSections 配置段 golden 断言（注释风格对齐模板仓 config.example.toml
// 的 [consumer.<engine>]/[producer.<engine>] 段——段内无注释、键对齐；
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
