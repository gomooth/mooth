package preflight

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/engineenable"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
)

// copyFixture 复制 fixture 到临时目录（doctor 检查只读，但变异用例要改文件，
// 不动 testdata 原件）。
func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := filepath.Join("testdata", "qst")
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// statusOf 取指定检查项状态。
func statusOf(t *testing.T, rep Report, check string) (Status, string) {
	t.Helper()
	for _, c := range rep.Checks {
		if c.Check == check {
			return c.Status, c.Detail
		}
	}
	t.Fatalf("检查项 %q 不存在: %+v", check, rep.Checks)
	return "", ""
}

// TestDoctorHealthy 正常基座：全 ok、HasFail false（编译检查真跑 fixture）；
// build 项成功文案点名自检的两步（构建与静态检查），不得只提构建。
func TestDoctorHealthy(t *testing.T) {
	rep := RunDoctor(copyFixture(t), DoctorOptions{})
	for _, check := range []string{"repo", "layout", "config", "engines", "build"} {
		if st, detail := statusOf(t, rep, check); st != StatusOK {
			t.Errorf("%s 应 ok，实际 %s: %s", check, st, detail)
		}
	}
	if _, detail := statusOf(t, rep, "build"); !strings.Contains(detail, buildStep) || !strings.Contains(detail, vetStep) {
		t.Errorf("build 成功文案应点名两步自检（%s 与 %s），实际: %s", buildStep, vetStep, detail)
	}
	if rep.HasFail() {
		t.Error("健康基座不应有 fail")
	}
}

// TestDoctorVirginClone fresh clone 无 config.toml（storage/.gitignore=*）：
// config 项 warn 且指路 cp、engines 项 warn 并说明仅检查依赖行（不跳过）、
// 编译照跑 ok、退出码语义（HasFail）为 false——「全绿 = exit 0 允许 warn」。
func TestDoctorVirginClone(t *testing.T) {
	dir := copyFixture(t)
	if err := os.Remove(filepath.Join(dir, "storage", "config", "config.toml")); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	st, detail := statusOf(t, rep, "config")
	if st != StatusWarn || !strings.Contains(detail, "cp storage/config") {
		t.Errorf("virgin config 应 warn 且指路 cp，实际 %s: %s", st, detail)
	}
	if st, detail := statusOf(t, rep, "engines"); st != StatusWarn || !strings.Contains(detail, "配置文件不存在") {
		t.Errorf("virgin engines 应 warn 并说明仅检查依赖行（不跳过），实际 %s: %s", st, detail)
	}
	if st, _ := statusOf(t, rep, "build"); st != StatusOK {
		t.Errorf("virgin 编译应照跑 ok，实际 %s", st)
	}
	if rep.HasFail() {
		t.Error("virgin clone 无 fail（exit 0 语义）")
	}
}

// TestDoctorMissingProducerSegment config 缺 [producer] 段：可选段缺失合法
// （懒构造，模板仓自身工作 config 就缺此段）→ config ok 且说明未配；
// producer 引擎值无源 → engines detail 该侧「未配（懒构造）」（[producer]
// 是可选段，缺它不算配置告警）。
func TestDoctorMissingProducerSegment(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "[producer]\nengine = \"redis\"\n", ""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	st, detail := statusOf(t, rep, "config")
	if st != StatusOK || !strings.Contains(detail, "producer") {
		t.Errorf("缺可选段 [producer] 应 ok 且说明懒构造，实际 %s: %s", st, detail)
	}
	if st, detail := statusOf(t, rep, "engines"); st != StatusOK || !strings.Contains(detail, "producer") {
		t.Errorf("producer 无值应 ok 且 detail 说明懒构造，实际 %s: %s", st, detail)
	}
	if rep.HasFail() {
		t.Error("缺可选段不应 fail")
	}
}

// TestDoctorEngineWiringGap 配置切 kafka 但 engines.go 无注册：fail 且 detail
// 点名缺哪个落点（运行时确定红——启动即报错，doctor 价值即把「启动才发现」
// 提前到「上手第一天」）。
func TestDoctorEngineWiringGap(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "[consumer]\nengine = \"redis\"", "[consumer]\nengine = \"kafka\""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	st, detail := statusOf(t, rep, "engines")
	if st != StatusFail {
		t.Fatalf("切 kafka 未接线应 fail，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "kafka") || !strings.Contains(detail, "engines.go") {
		t.Errorf("fail detail 应点名 kafka 与 engines.go 落点，实际: %s", detail)
	}
	if !rep.HasFail() {
		t.Error("接线缺口应使 HasFail 为真（exit 1）")
	}
}

// TestDoctorEngineEmptySemantics consumer engine 空 = ok（运行时归一 redis，
// 与平台行为一致）；producer engine 空 = skip（懒构造：不产消息的项目合法
// 不配）。
func TestDoctorEngineEmptySemantics(t *testing.T) {
	dir := copyFixture(t)
	cfg := filepath.Join(dir, "storage", "config", "config.toml")
	data, _ := os.ReadFile(cfg)
	data = []byte(strings.ReplaceAll(string(data), "engine = \"redis\"", "engine = \"\""))
	if err := os.WriteFile(cfg, data, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	// consumer 空 → ok（归一）；producer 空 → ok 但 detail 必须说懒构造
	// 未配（producer 无运行时归一——qst mqhelper
	// GetProducer 对空 engine 返回 ErrProducerNotConfigured，doctor 若称
	// 「redis 归一恒已接线」则结论与运行时相反）
	st, detail := statusOf(t, rep, "engines")
	if st != StatusOK {
		t.Errorf("consumer/producer 空值语义不应整体 fail，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "consumer: redis（空值运行时归一）") {
		t.Errorf("consumer 空值应显示归一语义，实际: %s", detail)
	}
	if !strings.Contains(detail, "producer") || !strings.Contains(detail, "懒构造") || !strings.Contains(detail, "ErrProducerNotConfigured") {
		t.Errorf("producer 空值应显示懒构造未配语义（GetProducer 将报 ErrProducerNotConfigured），实际: %s", detail)
	}
	if strings.Contains(detail, "producer: redis") {
		t.Errorf("producer 空值不得称已归一接线（与运行时相反），实际: %s", detail)
	}
	if rep.HasFail() {
		t.Error("空值合法场景无 fail")
	}
}

// TestEnginesCheckHttpsqSemanticsWarn httpsqs 投递语义警示：三落点
// 齐备时接线本身无缺口，但 httpsqs 是破坏性读无备份协议（at-most-once，
// 崩溃窗口丢消息）——engines 项升 warn 放行并输出警示行（语义事实非接线
// 缺陷，不阻断 exit 0）；接线有缺口时仍 fail 且不叠加警示行。
func TestEnginesCheckHttpsqSemanticsWarn(t *testing.T) {
	enginesSrc := "mqhelper.RegisterEngine(\"httpsqs\", nil)\n"
	// 驱动版本取钉版表的值：本用例只看投递语义警示，不夹带版本差异
	goModSrc := "require github.com/gomooth/mq-httpsqs " + engineenable.Drivers["httpsqs"].Version + "\n"
	cfg := "[consumer]\nengine = \"httpsqs\"\n\n[consumer.httpsqs]\naddr = \"http://localhost:1218\"\n"
	warnLine := "httpsqs 引擎投递语义为至多一次，崩溃窗口可能丢消息"

	t.Run("wired httpsqs warns semantics", func(t *testing.T) {
		st, detail := enginesCheck(cfg, nil, enginesSrc, goModSrc)
		if st != StatusWarn {
			t.Errorf("httpsqs 接线齐备应因投递语义警示为 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, warnLine) {
			t.Errorf("detail 应含 httpsqs 投递语义警示行，实际: %s", detail)
		}
		if strings.Contains(detail, "未接线") {
			t.Errorf("三落点齐备不应报接线缺口，实际: %s", detail)
		}
		if strings.Contains(detail, "钉版") {
			t.Errorf("驱动版本与钉版一致时不应出现版本差异提示，实际: %s", detail)
		}
	})

	t.Run("wiring gap stays fail without semantics line", func(t *testing.T) {
		st, detail := enginesCheck(cfg, nil, "mqhelper.RegisterEngine(\"redis\", nil)\n", goModSrc)
		if st != StatusFail {
			t.Errorf("缺 engines.go 注册块应 fail，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "未接线") || !strings.Contains(detail, "engines.go") {
			t.Errorf("fail detail 应点名接线缺口，实际: %s", detail)
		}
		if strings.Contains(detail, warnLine) {
			t.Errorf("未接线不应叠加投递语义警示行，实际: %s", detail)
		}
	})
}

// staleVersion 任意一个不等于钉版的驱动版本，作 go.mod 一侧的落后取值。
const staleVersion = "v0.7.0"

// aheadVersion 高于全部钉版的驱动版本，作 go.mod 一侧的超前取值。
const aheadVersion = "v99.0.0"

// staleDiffersFromPins 夹具前提：落后取值与各引擎的当前钉版都不同，否则
// 「版本落后」的断言失去意义。
func staleDiffersFromPins(t *testing.T) {
	t.Helper()
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		if engineenable.Drivers[engine].Version == staleVersion {
			t.Fatalf("夹具失效：落后取值 %s 等于 %s 的当前钉版", staleVersion, engine)
		}
	}
}

// aheadDiffersFromPins 夹具前提：超前取值与各引擎的当前钉版都不同，否则
// 「版本超前」的断言失去意义。
func aheadDiffersFromPins(t *testing.T) {
	t.Helper()
	for _, engine := range []string{"kafka", "httpsqs", "rabbitmq"} {
		if engineenable.Drivers[engine].Version == aheadVersion {
			t.Fatalf("夹具失效：超前取值 %s 等于 %s 的当前钉版", aheadVersion, engine)
		}
	}
}

// pinnedRequire 生成「驱动依赖行版本与钉版一致」的 go.mod 文本（单行 require）。
func pinnedRequire(engine string) string {
	return "require " + engineenable.Drivers[engine].Pkg + " " + engineenable.Drivers[engine].Version + "\n"
}

// staleRequire 生成「驱动依赖行版本落后于钉版」的 go.mod 文本（单行 require）。
func staleRequire(engine string) string {
	return "require " + engineenable.Drivers[engine].Pkg + " " + staleVersion + "\n"
}

// aheadRequire 生成「驱动依赖行版本高于钉版」的 go.mod 文本（单行 require）。
func aheadRequire(engine string) string {
	return "require " + engineenable.Drivers[engine].Pkg + " " + aheadVersion + "\n"
}

// TestEnginePinDeltas 逐引擎比较 go.mod 驱动版本与 mooth 钉版：版本一致、
// 或 go.mod 未依赖该引擎的，不出现在结果里；不一致的每个引擎一条
// 「引擎: go.mod 版本，mooth 钉 版本」。块内行与单行 require 都要认得，
// 模块路径按整段匹配（同前缀的其他模块不算），多个引擎按引擎名升序。
// 依赖行只认 require 的单行与块内行：replace / exclude 块内行的首字段同样
// 是模块路径，不得读出版本、不得算作已依赖——否则 go.mod 里只剩 replace
// 块（如引擎移除后 go mod tidy 删掉 require、保留 replace）时，会提示一条
// 不存在的版本差异。
func TestEnginePinDeltas(t *testing.T) {
	staleDiffersFromPins(t)
	aheadDiffersFromPins(t)
	kafka := engineenable.Drivers["kafka"]
	// staleDelta 该引擎版本落后时应有的一条差异
	staleDelta := func(engine string) string {
		return engine + ": go.mod " + staleVersion + "，mooth 钉 " + engineenable.Drivers[engine].Version
	}
	// aheadDelta 该引擎版本超前时应有的一条差异（方向无关：与钉版不同即提示）
	aheadDelta := func(engine string) string {
		return engine + ": go.mod " + aheadVersion + "，mooth 钉 " + engineenable.Drivers[engine].Version
	}
	// 块内行首字段是驱动模块路径的 replace / exclude 块，以及对照用的 require 块
	replaceBlock := "replace (\n\t" + kafka.Pkg + " => ../mq-kafka\n)\n"
	versionedReplaceBlock := "replace (\n\t" + kafka.Pkg + " " + staleVersion + " => ../mq-kafka\n)\n"
	excludeBlock := "exclude (\n\t" + kafka.Pkg + " " + staleVersion + "\n)\n"
	pinnedBlock := "require (\n\t" + kafka.Pkg + " " + kafka.Version + " // indirect\n)\n"
	// 开块括号与指令名粘连的形态（手写 go.mod 常见）
	gluedRequireBlock := "require(\n\t" + kafka.Pkg + " " + staleVersion + " // indirect\n)\n"
	gluedReplaceBlock := "replace(\n\t" + kafka.Pkg + " => ../mq-kafka\n)\n"
	gluedExcludeBlock := "exclude(\n\t" + kafka.Pkg + " " + staleVersion + "\n)\n"

	cases := []struct {
		name     string
		goModSrc string
		want     []string
	}{
		{"无引擎驱动依赖", "module server-api\n\ngo 1.27\n", nil},
		{"版本一致", pinnedRequire("kafka"), nil},
		{"单行 require 版本落后", staleRequire("kafka"), []string{staleDelta("kafka")}},
		{"单行 require 版本超前", aheadRequire("kafka"), []string{aheadDelta("kafka")}},
		{"块内行带行尾注释",
			"module server-api\n\nrequire (\n\t" + kafka.Pkg + " " + staleVersion + " // indirect\n)\n",
			[]string{staleDelta("kafka")}},
		{"一致与落后并存", pinnedRequire("httpsqs") + staleRequire("kafka"), []string{staleDelta("kafka")}},
		{"多引擎按引擎名升序", staleRequire("rabbitmq") + staleRequire("kafka") + staleRequire("httpsqs"),
			[]string{staleDelta("httpsqs"), staleDelta("kafka"), staleDelta("rabbitmq")}},
		{"同前缀的其他模块不算该引擎", "require " + kafka.Pkg + "-extra " + staleVersion + "\n", nil},
		{"replace 与 exclude 行不算依赖行",
			"replace " + kafka.Pkg + " => ../mq-kafka\n\nexclude " + kafka.Pkg + " " + staleVersion + "\n", nil},
		{"只有 replace 块、没有该依赖", replaceBlock, nil},
		{"replace 块排在 require 之前", replaceBlock + "\n" + pinnedBlock, nil},
		{"replace 块内带旧版本的行不算依赖行", versionedReplaceBlock, nil},
		{"exclude 块内的行不算依赖行", excludeBlock, nil},
		{"require( 粘连开块的块内行读出版本", gluedRequireBlock, []string{staleDelta("kafka")}},
		{"replace( 粘连开块的块内行不算依赖行", gluedReplaceBlock, nil},
		{"exclude( 粘连开块的块内行不算依赖行", gluedExcludeBlock, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := enginePinDeltas(c.goModSrc)
			if !slices.Equal(got, c.want) {
				t.Errorf("enginePinDeltas 结果不符:\n得到: %q\n期望: %q\ngo.mod:\n%s", got, c.want, c.goModSrc)
			}
		})
	}

	// 依赖行的判定：版本差异与「是否已依赖」同出 goModRequireVersion 一处。
	// replace / exclude 块内的行不得读出版本，也不得算作已依赖；replace 块
	// 之后的 require 块照常识别。
	depCases := []struct {
		name     string
		goModSrc string
		want     string
		ok       bool
	}{
		{"只有 replace 块", replaceBlock, "", false},
		{"replace 块内带旧版本的行", versionedReplaceBlock, "", false},
		{"只有 exclude 块", excludeBlock, "", false},
		{"replace 块排在 require 之前", replaceBlock + "\n" + pinnedBlock, kafka.Version, true},
		{"require( 粘连开块", gluedRequireBlock, staleVersion, true},
		{"replace( 粘连开块", gluedReplaceBlock, "", false},
		{"exclude( 粘连开块", gluedExcludeBlock, "", false},
	}
	for _, c := range depCases {
		t.Run("依赖行判定/"+c.name, func(t *testing.T) {
			version, ok := goModRequireVersion(c.goModSrc, kafka.Pkg)
			if version != c.want || ok != c.ok {
				t.Errorf("goModRequireVersion = (%q, %v)，期望 (%q, %v)\ngo.mod:\n%s", version, ok, c.want, c.ok, c.goModSrc)
			}
		})
	}
}

// TestEnginesCheckReportsStalePin go.mod 里的引擎驱动版本与 mooth 钉版不一致：
// 接线本身没有缺口时不判失败，升为告警并在详情里点名引擎与两个版本——已接线
// 的驱动照常可用，但同一版本的 mooth 下次连带启用会写入另一个版本。版本
// 比较不依赖配置，配置缺失时同样提示。
func TestEnginesCheckReportsStalePin(t *testing.T) {
	staleDiffersFromPins(t)
	aheadDiffersFromPins(t)
	enginesSrc := "mqhelper.RegisterEngine(\"kafka\", nil)\nmqhelper.RegisterProducer(\"kafka\", nil)\n"
	cfg := "[consumer]\nengine = \"kafka\"\n\n[consumer.kafka]\naddrs = [\"127.0.0.1:9092\"]\n"
	pinned := engineenable.Drivers["kafka"].Version

	for name, tc := range map[string]struct {
		cfg    string
		cfgErr error
	}{"有配置": {cfg, nil}, "配置缺失": {"", os.ErrNotExist}} {
		t.Run(name+"时提示版本落后", func(t *testing.T) {
			st, detail := enginesCheck(tc.cfg, tc.cfgErr, enginesSrc, staleRequire("kafka"))
			if st != StatusWarn {
				t.Errorf("驱动版本落后于钉版应 warn，实际 %s: %s", st, detail)
			}
			if !strings.Contains(detail, "kafka") || !strings.Contains(detail, pinned) {
				t.Errorf("详情应点名引擎 kafka 与钉版 %s，实际: %s", pinned, detail)
			}
			if strings.Contains(detail, "未接线") {
				t.Errorf("版本差异不是接线缺口，实际: %s", detail)
			}
		})
	}

	// 版本超前（go.mod 高于钉版）与落后方向相同：只告警不判失败，点名对齐
	t.Run("版本超前时同样提示", func(t *testing.T) {
		st, detail := enginesCheck(cfg, nil, enginesSrc, aheadRequire("kafka"))
		if st != StatusWarn {
			t.Errorf("驱动版本超前于钉版应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "kafka") || !strings.Contains(detail, pinned) {
			t.Errorf("详情应点名引擎 kafka 与钉版 %s，实际: %s", pinned, detail)
		}
		if strings.Contains(detail, "未接线") {
			t.Errorf("版本差异不是接线缺口，实际: %s", detail)
		}
	})

	t.Run("版本一致时不提示", func(t *testing.T) {
		st, detail := enginesCheck(cfg, nil, enginesSrc, pinnedRequire("kafka"))
		if st != StatusOK {
			t.Errorf("接线齐备且驱动版本与钉版一致应 ok，实际 %s: %s", st, detail)
		}
		if strings.Contains(detail, "钉版") {
			t.Errorf("版本一致时不应出现版本差异提示，实际: %s", detail)
		}
	})
}

// TestEnginesCheckWithoutConfig 配置缺失时引擎检查不跳过：引擎值无从查起，
// 配置缺失本身按告警计；engines.go 已注册引擎的 go.mod 依赖行与驱动钉版
// 不依赖配置，照常核对——缺依赖行判失败（编译即红），其余给出核对结论。
func TestEnginesCheckWithoutConfig(t *testing.T) {
	staleDiffersFromPins(t)
	kafkaSrc := "mqhelper.RegisterEngine(\"kafka\", nil)\nmqhelper.RegisterProducer(\"kafka\", nil)\n"
	pinned := engineenable.Drivers["kafka"].Version

	t.Run("配置文件不存在", func(t *testing.T) {
		st, detail := enginesCheck("", os.ErrNotExist, "mqhelper.RegisterEngine(\"redis\", nil)\n", "module server-api\n\ngo 1.27\n")
		if st != StatusWarn {
			t.Errorf("配置文件不存在应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "配置文件不存在，仅检查依赖行") {
			t.Errorf("详情应说明配置文件不存在时仅检查依赖行，实际: %s", detail)
		}
	})

	t.Run("配置读取失败", func(t *testing.T) {
		st, detail := enginesCheck("", errors.New("permission denied"), "mqhelper.RegisterEngine(\"redis\", nil)\n", "module server-api\n\ngo 1.27\n")
		if st != StatusWarn {
			t.Errorf("配置读取失败应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "读取 config.toml 失败") || !strings.Contains(detail, "permission denied") {
			t.Errorf("详情应说明读取失败并带原因，实际: %s", detail)
		}
	})

	t.Run("配置存在但为空", func(t *testing.T) {
		st, detail := enginesCheck("", nil, "mqhelper.RegisterEngine(\"redis\", nil)\n", "module server-api\n\ngo 1.27\n")
		if st != StatusWarn {
			t.Errorf("配置为空应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "配置存在但无引擎段") || !strings.Contains(detail, "仅检查依赖行") {
			t.Errorf("详情应说明配置存在但无引擎段、仅检查依赖行，实际: %s", detail)
		}
	})

	t.Run("已接线引擎依赖行齐备", func(t *testing.T) {
		st, detail := enginesCheck("", os.ErrNotExist, kafkaSrc, pinnedRequire("kafka"))
		if st != StatusWarn {
			t.Errorf("配置缺失且依赖行齐备应 warn（告警只来自配置缺失），实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "配置文件不存在") || !strings.Contains(detail, "kafka") {
			t.Errorf("详情应说明配置文件不存在并点名已核对的引擎 kafka，实际: %s", detail)
		}
		if strings.Contains(detail, "缺依赖") || strings.Contains(detail, "钉版") {
			t.Errorf("依赖行齐备且版本一致时不应报缺口或版本差异，实际: %s", detail)
		}
	})

	t.Run("已接线引擎缺依赖行", func(t *testing.T) {
		st, detail := enginesCheck("", os.ErrNotExist, kafkaSrc, "module server-api\n\ngo 1.27\n")
		if st != StatusFail {
			t.Errorf("engines.go 已注册的引擎缺 go.mod 依赖应 fail，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "kafka") || !strings.Contains(detail, "go.mod") {
			t.Errorf("详情应点名引擎 kafka 与 go.mod 依赖，实际: %s", detail)
		}
	})

	t.Run("驱动版本落后于钉版", func(t *testing.T) {
		st, detail := enginesCheck("", os.ErrNotExist, kafkaSrc, staleRequire("kafka"))
		if st != StatusWarn {
			t.Errorf("配置缺失且版本落后应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "配置文件不存在") || !strings.Contains(detail, "kafka") || !strings.Contains(detail, pinned) {
			t.Errorf("详情应含配置文件不存在说明与 kafka 的钉版 %s，实际: %s", pinned, detail)
		}
	})

	// 有配置时接线核对只覆盖配置引用的引擎：engines.go 里另注册的引擎
	// 依赖行照常核对（注册了没依赖编译即红），缺口判失败并点名。
	t.Run("有配置时也核对未配置引擎的依赖行", func(t *testing.T) {
		cfg := "[consumer]\nengine = \"redis\"\n\n[producer]\nengine = \"redis\"\n"
		st, detail := enginesCheck(cfg, nil, "mqhelper.RegisterEngine(\"redis\", nil)\nmqhelper.RegisterEngine(\"kafka\", nil)\n", "module server-api\n\ngo 1.27\n")
		if st != StatusFail {
			t.Errorf("engines.go 已注册但配置未引用的引擎缺依赖应 fail，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "kafka") || !strings.Contains(detail, "缺依赖") {
			t.Errorf("详情应点名 kafka 的缺依赖缺口，实际: %s", detail)
		}
	})

	// 配置已引用的引擎由接线核对覆盖：依赖行核对跳过它，同缺口不报两遍。
	t.Run("配置已引用的引擎不重复报依赖缺口", func(t *testing.T) {
		cfg := "[consumer]\nengine = \"kafka\"\n\n[consumer.kafka]\naddrs = [\"127.0.0.1:9092\"]\n"
		st, detail := enginesCheck(cfg, nil, kafkaSrc, "module server-api\n\ngo 1.27\n")
		if st != StatusFail {
			t.Errorf("kafka 缺依赖应 fail，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "未接线") {
			t.Errorf("详情应含接线核对的缺口行，实际: %s", detail)
		}
		if strings.Contains(detail, "已注册但 go.mod 缺依赖") {
			t.Errorf("配置已引用的引擎由接线核对覆盖，依赖行核对不应重复报同缺口，实际: %s", detail)
		}
	})
}

// TestDoctorNotQstRoot go.mod module 名不符：repo 项 fail、下游四项 skip
// （不误报一堆下游红）。
func TestDoctorNotQstRoot(t *testing.T) {
	dir := copyFixture(t)
	gm := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(gm, []byte("module foo\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	if st, _ := statusOf(t, rep, "repo"); st != StatusFail {
		t.Errorf("非模板根 repo 应 fail")
	}
	for _, check := range []string{"layout", "config", "engines", "build", "modules"} {
		if st, _ := statusOf(t, rep, check); st != StatusSkip {
			t.Errorf("%s 应 skip（依赖模板仓识别），实际 %s", check, st)
		}
	}
	if !rep.HasFail() {
		t.Error("非模板根 HasFail 为真")
	}
}

// TestDoctorLayoutDrift 模板 V7 > mooth V6：layout fail 且 detail 含可粘贴
// 重装指令全串。
func TestDoctorLayoutDrift(t *testing.T) {
	dir := copyFixture(t)
	// 夹具是旧布局（仓根 .mooth-layout），漂移标记写同一落点（双读取旧的兜底面）
	if err := os.WriteFile(filepath.Join(dir, moothpaths.LegacyLayoutFile), []byte("TEMPLATE_LAYOUT_V7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	st, detail := statusOf(t, rep, "layout")
	if st != StatusFail || !strings.Contains(detail, InstallHint) {
		t.Errorf("升级方向 layout 应 fail 且含重装指令，实际 %s: %s", st, detail)
	}
}

// TestDoctorJSONSchema --json 消费契约：字段名与 status 枚举稳定（AI 消费）。
func TestDoctorJSONSchema(t *testing.T) {
	rep := RunDoctor(copyFixture(t), DoctorOptions{})
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Mooth struct {
			ModuleVersion string `json:"module_version"`
			LayoutVersion string `json:"layout_version"`
		} `json:"mooth"`
		Checks []struct {
			Check  string `json:"check"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Mooth.LayoutVersion != newmod.TemplateLayoutVersion {
		t.Errorf("mooth.layout_version 应为 %s，实际 %q", newmod.TemplateLayoutVersion, back.Mooth.LayoutVersion)
	}
	if len(back.Checks) < 7 {
		t.Errorf("checks 应含至少七项，实际 %d", len(back.Checks))
	}
	valid := map[string]bool{"ok": true, "warn": true, "fail": true, "skip": true}
	for _, c := range back.Checks {
		if !valid[c.Status] {
			t.Errorf("status %q 不在 ok|warn|fail|skip 枚举", c.Status)
		}
	}
}

// installBaselineInFixture 在夹具 modules/ 下造一个带安装基线的市场模块
// （doctor 的 modules 检查只读基线文件，无需真实模块树——手写最小 TOML 基线）。
func installBaselineInFixture(t *testing.T, dir, name string) {
	t.Helper()
	root := filepath.Join(dir, "modules", name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	baseline := "version = \"0.1.0\"\n" +
		"ref = \"" + name + "/v0.1.0\"\n" +
		"source = \"github.com/gomooth/market\"\n" +
		"installed_at = \"2026-12-11T00:00:00Z\"\n" +
		"files = {}\n" +
		"format = 3\n"
	if err := os.WriteFile(filepath.Join(root, addmod.BaselineFile), []byte(baseline), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestDoctorModulesSkipWithoutInstalled 无已装市场模块：modules 项 skip
// （检查无对象，doctor 不误报）。
func TestDoctorModulesSkipWithoutInstalled(t *testing.T) {
	rep := RunDoctor(copyFixture(t), DoctorOptions{})
	st, detail := statusOf(t, rep, "modules")
	if st != StatusSkip || !strings.Contains(detail, "未安装市场模块") {
		t.Errorf("无已装模块应 skip 且说明未安装市场模块，实际 %s: %s", st, detail)
	}
}

// TestDoctorModulesStates 注入 Inspect 替身（不联网）的状态取舍：
// 全 latest → ok；含 behind → warn 且点名「rbac 0.1.0 → 0.2.0」；
// 含 unknown → warn 且说明未能检查模块更新。
func TestDoctorModulesStates(t *testing.T) {
	dir := copyFixture(t)
	installBaselineInFixture(t, dir, "rbac")

	latest := []modver.Status{{Module: "rbac", Version: "0.1.0", Latest: "0.1.0", State: modver.StateLatest, Behind: 0}}
	behind := []modver.Status{{Module: "rbac", Version: "0.1.0", Latest: "0.2.0", State: modver.StateBehind, Behind: 1}}
	unknown := []modver.Status{{Module: "rbac", Version: "0.1.0", State: modver.StateUnknown}}

	t.Run("全最新发布版为 ok", func(t *testing.T) {
		rep := RunDoctor(dir, DoctorOptions{Inspect: func([]addmod.Installed, string) ([]modver.Status, []string) { return latest, nil }})
		st, detail := statusOf(t, rep, "modules")
		if st != StatusOK || !strings.Contains(detail, "均为最新发布版") {
			t.Errorf("全 latest 应 ok 且说明均为最新发布版，实际 %s: %s", st, detail)
		}
		if rep.HasFail() {
			t.Error("modules 检查不应产生 fail")
		}
	})

	t.Run("可升级为 warn", func(t *testing.T) {
		rep := RunDoctor(dir, DoctorOptions{Inspect: func([]addmod.Installed, string) ([]modver.Status, []string) { return behind, nil }})
		st, detail := statusOf(t, rep, "modules")
		if st != StatusWarn {
			t.Errorf("可升级应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "rbac 0.1.0 → 0.2.0") {
			t.Errorf("detail 应点名「rbac 0.1.0 → 0.2.0」，实际: %s", detail)
		}
	})

	t.Run("未能检查为 warn", func(t *testing.T) {
		rep := RunDoctor(dir, DoctorOptions{Inspect: func([]addmod.Installed, string) ([]modver.Status, []string) { return unknown, nil }})
		st, detail := statusOf(t, rep, "modules")
		if st != StatusWarn {
			t.Errorf("unknown 应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, "未能检查模块更新") {
			t.Errorf("detail 应说明未能检查模块更新，实际: %s", detail)
		}
	})
}

// TestDoctorModulesCorruptBaseline 基线文件损坏：warn 且文案含「重装」
// （损坏是本机事实、与网络无关，永不 fail——重装归升级链修复通道）。
func TestDoctorModulesCorruptBaseline(t *testing.T) {
	dir := copyFixture(t)
	installBaselineInFixture(t, dir, "rbac")
	path := filepath.Join(dir, "modules", "rbac", addmod.BaselineFile)
	if err := os.WriteFile(path, []byte("broken_key = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{})
	st, detail := statusOf(t, rep, "modules")
	if st != StatusWarn {
		t.Errorf("基线损坏应 warn，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "重装") {
		t.Errorf("detail 应指路重装，实际: %s", detail)
	}
	if rep.HasFail() {
		t.Error("基线损坏不应产生 fail（modules 检查永不 fail）")
	}
}

// TestDoctorModulesOffline 离线模式：已装 → ok 且文案含 "--offline"；
// 注入的 Inspect 不被调用（离线承诺：不触网）。
func TestDoctorModulesOffline(t *testing.T) {
	dir := copyFixture(t)
	installBaselineInFixture(t, dir, "rbac")
	called := false
	rep := RunDoctor(dir, DoctorOptions{
		Offline: true,
		Inspect: func([]addmod.Installed, string) ([]modver.Status, []string) {
			called = true
			return nil, nil
		},
	})
	st, detail := statusOf(t, rep, "modules")
	if st != StatusOK || !strings.Contains(detail, "--offline") {
		t.Errorf("离线且已装应 ok 且文案含 --offline，实际 %s: %s", st, detail)
	}
	if called {
		t.Error("离线模式不应调用 Inspect（不触网）")
	}
}

// TestDoctorModulesOfflineShowsCorrupt 离线模式不吞损坏基线：损坏是本机事实、
// 与网络无关——offline 分支同样 warn 点名（文案与在线分支同口径）。
func TestDoctorModulesOfflineShowsCorrupt(t *testing.T) {
	dir := copyFixture(t)
	installBaselineInFixture(t, dir, "rbac")
	path := filepath.Join(dir, "modules", "rbac", addmod.BaselineFile)
	if err := os.WriteFile(path, []byte("broken_key = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := RunDoctor(dir, DoctorOptions{Offline: true})
	st, detail := statusOf(t, rep, "modules")
	if st != StatusWarn {
		t.Errorf("offline + 基线损坏应 warn，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "--offline") || !strings.Contains(detail, "重装") {
		t.Errorf("detail 应既保留 offline 说明又点名损坏: %s", detail)
	}
	if rep.HasFail() {
		t.Error("基线损坏不应产生 fail（modules 检查永不 fail）")
	}
}

// TestDoctorLegacyHints 旧落点提示（非失败级）：任一根旧落点存在 → warn
// 提示运行 upgrade-template 迁移到 .mooth/；旧落点与 .mooth/ 新落点并存 →
// 残留提示并点名两个路径；旧版备份目录残留 → 可删提示（不代删）；均无 →
// skip 且不产生 fail。
func TestDoctorLegacyHints(t *testing.T) {
	t.Run("根旧落点存在提示迁移", func(t *testing.T) {
		dir := copyFixture(t) // 夹具自带根 .mooth-layout
		for _, rel := range []string{moothpaths.LegacyOriginFile, moothpaths.LegacyEnginesFile} {
			if err := os.WriteFile(filepath.Join(dir, rel), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rep := RunDoctor(dir, DoctorOptions{})
		st, detail := statusOf(t, rep, "legacy")
		if st != StatusWarn || !strings.Contains(detail, "运行 mooth upgrade-template 迁移到 .mooth/") {
			t.Errorf("根旧落点应 warn 并提示迁移，实际 %s: %s", st, detail)
		}
		for _, rel := range []string{moothpaths.LegacyOriginFile, moothpaths.LegacyLayoutFile, moothpaths.LegacyEnginesFile} {
			if !strings.Contains(detail, rel) {
				t.Errorf("detail 应点名旧落点 %s，实际: %s", rel, detail)
			}
		}
		if rep.HasFail() {
			t.Error("旧落点提示不应产生 fail")
		}
	})

	t.Run("新旧并存提示残留", func(t *testing.T) {
		dir := copyFixture(t) // 根 .mooth-layout 已在
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\n", true)
		rep := RunDoctor(dir, DoctorOptions{})
		st, detail := statusOf(t, rep, "legacy")
		if st != StatusWarn {
			t.Errorf("新旧落点并存应 warn，实际 %s: %s", st, detail)
		}
		if !strings.Contains(detail, moothpaths.LegacyLayoutFile) || !strings.Contains(detail, moothpaths.LayoutFile) {
			t.Errorf("残留提示应点名两个路径，实际: %s", detail)
		}
		if strings.Contains(detail, "运行 mooth upgrade-template") {
			t.Errorf("并存落点归残留提示，不应再提示整体迁移，实际: %s", detail)
		}
		if rep.HasFail() {
			t.Error("残留提示不应产生 fail")
		}
	})

	t.Run("旧备份目录残留提示可删", func(t *testing.T) {
		dir := copyFixture(t)
		legacyDirs := []string{moothpaths.LegacyBackupDir, moothpaths.LegacyModuleBackupPrefix + "rbac", moothpaths.LegacyGenBackupDir}
		for _, name := range legacyDirs {
			if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		rep := RunDoctor(dir, DoctorOptions{})
		st, detail := statusOf(t, rep, "legacy")
		if st != StatusWarn || !strings.Contains(detail, "旧版备份目录残留，可删除") {
			t.Errorf("旧备份目录应 warn 提示可删，实际 %s: %s", st, detail)
		}
		for _, name := range legacyDirs {
			if !strings.Contains(detail, name) {
				t.Errorf("detail 应点名残留目录 %s，实际: %s", name, detail)
			}
		}
		if rep.HasFail() {
			t.Error("旧备份目录提示不应产生 fail")
		}
	})

	t.Run("均无残留为skip且无fail", func(t *testing.T) {
		dir := copyFixture(t)
		if err := os.Remove(filepath.Join(dir, moothpaths.LegacyLayoutFile)); err != nil {
			t.Fatal(err)
		}
		rep := RunDoctor(dir, DoctorOptions{})
		st, detail := statusOf(t, rep, "legacy")
		if st != StatusSkip {
			t.Errorf("无残留应 skip（检查无对象），实际 %s: %s", st, detail)
		}
		if rep.HasFail() {
			t.Error("无残留不应产生 fail")
		}
	})
}

// TestDoctorModulesInspectWarnings 巡检警告（基线源归一失败等）进报告：
// warn 状态且文案逐条点名，不静默丢弃。
func TestDoctorModulesInspectWarnings(t *testing.T) {
	dir := copyFixture(t)
	installBaselineInFixture(t, dir, "rbac")
	rep := RunDoctor(dir, DoctorOptions{
		Inspect: func(list []addmod.Installed, _ string) ([]modver.Status, []string) {
			sts := make([]modver.Status, 0, len(list))
			for _, it := range list {
				sts = append(sts, modver.Status{Module: it.Name, State: modver.StateLatest})
			}
			return sts, []string{"模块 rbac 的基线源无法归一（缓存已清且非官方市场指纹）——已回退官方市场仓比对；如使用私有市场仓请显式 --remote"}
		},
	})
	st, detail := statusOf(t, rep, "modules")
	if st != StatusWarn {
		t.Errorf("有巡检警告应 warn，实际 %s: %s", st, detail)
	}
	if !strings.Contains(detail, "--remote") {
		t.Errorf("detail 应含警告原文: %s", detail)
	}
}
