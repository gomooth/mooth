// doctor 一键体检：六检查编排——mooth 自身 / 模板仓识别 / layout
// 对拍（复用甲）/ config 完整性 / 引擎接线一致性 / 编译（复用乙）。只读零写入。
// 分级总原则：运行时确定红 = fail；上手未完成 / 运行时可容错 = warn；检查
// 无对象 = skip（doctor 不越权做配置校验器——启动报错归平台层）。退出码语义
// （cmd 层落）：有 fail → 1，仅 warn/skip → 0。
package preflight

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/engineenable"
	"github.com/gomooth/mooth/internal/newmod"
)

// Status 检查项状态（--json 直映，AI 消费契约：枚举稳定）。
type Status string

// 四态：ok 正常 / warn 放行警告 / fail 阻断（exit 1）/ skip 无对象。
const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
	StatusSkip Status = "skip"
)

// CheckItem 单项检查结果。
type CheckItem struct {
	Check  string `json:"check"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
}

// MoothInfo mooth 自身信息（module 版本 + 模板结构配套版本）。
type MoothInfo struct {
	ModuleVersion string `json:"module_version"`
	LayoutVersion string `json:"layout_version"`
}

// Report doctor 体检报告。
type Report struct {
	Mooth  MoothInfo   `json:"mooth"`
	Checks []CheckItem `json:"checks"`
}

// HasFail 任一检查 fail（cmd 层 exit 1 判据）。
func (r Report) HasFail() bool {
	for _, c := range r.Checks {
		if c.Status == StatusFail {
			return true
		}
	}
	return false
}

func (r *Report) add(check string, st Status, detail string) {
	r.Checks = append(r.Checks, CheckItem{Check: check, Status: st, Detail: detail})
}

// qstModule 模板仓 go.mod 的 module 名（与 mooth 生成物 import 前缀、
// regenmanifest 的 moduleImportRe 硬编码契约一致）。
const qstModule = "server-api"

// requiredConfigSections 启动必需段（[producer] 懒构造可选：不产消息的项目
// 合法不配——模板仓自身工作 config 就缺此段）。
var requiredConfigSections = []string{"[server]", "[app]", "[data]", "[consumer]"}

// RunDoctor 在 repoRoot 跑六检查并返回报告（各检查自吞错转 fail/warn，
// 顶层无 error）。检查顺序：mooth → repo 识别（失败则下游全 skip）→ layout →
// config（缺失则 engines skip）→ engines → build。
func RunDoctor(repoRoot string) Report {
	rep := Report{Mooth: MoothInfo{
		ModuleVersion: ResolveModuleVersion(),
		LayoutVersion: newmod.TemplateLayoutVersion,
	}}
	rep.add("mooth", StatusOK, fmt.Sprintf("mooth %s / %s", rep.Mooth.ModuleVersion, rep.Mooth.LayoutVersion))

	// ① 模板仓识别：engines.go 存在 + go.mod module 名（engineenable 判据沿用）
	enginesPath := filepath.Join(repoRoot, engineenable.EnginesRelPath)
	_, statErr := os.Stat(enginesPath)
	if statErr != nil || readGoModModule(filepath.Join(repoRoot, "go.mod")) != qstModule {
		rep.add("repo", StatusFail, "非模板仓根（找不到 internal/server/queuer/engines.go 或 go.mod module 名非 "+qstModule+"）——doctor 须在 quick-server-template 根目录执行")
		for _, n := range []string{"layout", "config", "engines", "build"} {
			rep.add(n, StatusSkip, "依赖模板仓识别")
		}
		return rep
	}
	rep.add("repo", StatusOK, "模板仓根识别（engines.go + module "+qstModule+"）")

	// ② layout 对拍（复用甲原语）
	warning, err := EnsureLayoutCompatible(repoRoot)
	switch {
	case err != nil:
		rep.add("layout", StatusFail, err.Error())
	case warning != "":
		rep.add("layout", StatusWarn, warning)
	default:
		rep.add("layout", StatusOK, fmt.Sprintf("模板仓声明与 mooth 支持一致（%s）", newmod.TemplateLayoutVersion))
	}

	// ③ config 完整性 + ④ 引擎接线一致性（config 缺失 → engines skip）
	enginesSrc, _ := os.ReadFile(enginesPath)
	goModSrc, _ := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	cfgPath := filepath.Join(repoRoot, "storage", "config", "config.toml")
	cfgSrc, cfgErr := os.ReadFile(cfgPath)
	if os.IsNotExist(cfgErr) {
		rep.add("config", StatusWarn, "未找到 storage/config/config.toml（fresh clone 上手第一步）——执行 cp storage/config/config.example.toml storage/config/config.toml")
		rep.add("engines", StatusSkip, "config.toml 缺失，无引擎值可查")
	} else if cfgErr != nil {
		rep.add("config", StatusFail, "读 config.toml 失败: "+cfgErr.Error())
		rep.add("engines", StatusSkip, "config.toml 不可读")
	} else {
		cfg := string(cfgSrc)
		st, detail := configCheck(cfg)
		rep.add("config", st, detail)
		st, detail = enginesCheck(cfg, string(enginesSrc), string(goModSrc))
		rep.add("engines", st, detail)
	}

	// ⑤ 编译（复用乙原语，真跑）
	if err := BuildVerify(repoRoot); err != nil {
		rep.add("build", StatusFail, err.Error())
	} else {
		rep.add("build", StatusOK, "go build ./... 通过")
	}
	return rep
}

// configCheck 段完整性：必需段缺谁列谁（warn——运行时容错归一是平台行为，
// doctor 不判死）；[producer] 可选段缺失 = ok（懒构造合法，模板仓自身工作
// config 就缺此段）。全齐 → ok 五段文案。
func configCheck(cfg string) (Status, string) {
	var missing []string
	for _, section := range requiredConfigSections {
		if !hasTomlSection(cfg, section) {
			missing = append(missing, section)
		}
	}
	if len(missing) > 0 {
		return StatusWarn, "config.toml 缺段: " + strings.Join(missing, ", ") + "（对照 config.example.toml 补）"
	}
	if hasTomlSection(cfg, "[producer]") {
		return StatusOK, "config.toml 五段齐备"
	}
	return StatusOK, "config.toml 必需段齐备（[producer] 未配：懒构造，不产消息的项目合法）"
}

// enginesCheck 引擎接线一致性：consumer 空 = ok（运行时 normalizeEngine 归一
// redis，与平台行为一致）；producer 空或未配 = 懒构造合法——**无运行时归一**
// （qst mqhelper GetProducer 对空 engine 返回 ErrProducerNotConfigured，
// doctor 不得称已归一接线，结论须与运行时一致）；非 redis
// 引擎三落点核对——engines.go 注册行 + go.mod 依赖 + config 段，缺口 fail 且
// 点名（运行时确定红：启动即报错，doctor 把「启动才发现」提前到「上手第一
// 天」）。httpsqs 三落点齐备时追加投递语义警示（at-most-once：破坏性读无
// 备份协议，崩溃窗口丢消息——语义事实非接线缺陷，warn 放行不阻断）。
// 单检查项承载双侧语义（Ruling：side 级状态入 detail，项级状态取
// 最坏——JSON 消费者看整体状态足够决策）。
func enginesCheck(cfg, enginesSrc, goModSrc string) (Status, string) {
	consumer, _ := readEngineValue(cfg, "consumer")
	producer, producerFound := readEngineValue(cfg, "producer")

	// httpsqs 投递语义警示（去重：双侧同引擎只输出一行）
	const httpsqsSemanticsWarn = "httpsqs 引擎投递语义为至多一次，崩溃窗口可能丢消息"

	var parts []string
	status := StatusOK
	warnSemantics := false
	for _, side := range []struct {
		name      string
		engine    string // 已归一小写（平台 normalizeEngine 大小写不敏感）
		found     bool
		regMark   string
		normalize bool // 空值是否运行时归一（consumer 归一 / producer 报错）
	}{
		{"consumer", strings.ToLower(consumer), true, `mqhelper.RegisterEngine("`, true},
		{"producer", strings.ToLower(producer), producerFound, `mqhelper.RegisterProducer("`, false},
	} {
		switch {
		case !side.found || (side.engine == "" && !side.normalize):
			parts = append(parts, side.name+": 未配（懒构造，合法；GetProducer 将报 ErrProducerNotConfigured）")
		case side.engine == "" || side.engine == "redis":
			parts = append(parts, side.name+": "+redisWord(side.engine)+"（恒已接线）")
		default:
			gaps := engineWiringGaps(side.name, side.engine, side.regMark, enginesSrc, goModSrc, cfg)
			if len(gaps) > 0 {
				status = StatusFail
				parts = append(parts, side.name+": "+side.engine+" 未接线——缺 "+strings.Join(gaps, "、"))
			} else {
				parts = append(parts, side.name+": "+side.engine+" 三落点齐备")
				if side.engine == "httpsqs" {
					warnSemantics = true
				}
			}
		}
	}
	if warnSemantics {
		if status == StatusOK {
			status = StatusWarn
		}
		parts = append(parts, httpsqsSemanticsWarn)
	}
	return status, strings.Join(parts, "；")
}

// redisWord 空值/redis 的展示词（空=运行时归一 redis，与平台行为一致）。
func redisWord(engine string) string {
	if engine == "" {
		return "redis（空值运行时归一）"
	}
	return engine
}

// engineWiringGaps 非 redis 引擎的三落点缺口清单：engines.go 注册行 /
// go.mod 依赖行 / config 对应段。
func engineWiringGaps(side, engine, regMark, enginesSrc, goModSrc, cfg string) []string {
	var gaps []string
	if !containsLineMark(enginesSrc, regMark+engine+`"`) {
		gaps = append(gaps, "engines.go "+side+" 注册块")
	}
	drv, ok := engineenable.Drivers[engine]
	if !ok {
		gaps = append(gaps, "未知引擎（合法: kafka, httpsqs, rabbitmq）")
	} else if !containsLineMark(goModSrc, drv.Pkg) {
		gaps = append(gaps, "go.mod 依赖 "+drv.Pkg)
	}
	if !hasTomlSection(cfg, "["+side+"."+engine+"]") {
		gaps = append(gaps, "config 段 ["+side+"."+engine+"]")
	}
	return gaps
}

// containsLineMark 行级子串（非注释行；engineenable.containsLineMark 同语义
// 自持——internal 包间不导出私有原语）。
func containsLineMark(src, mark string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		if strings.Contains(line, mark) {
			return true
		}
	}
	return false
}

// readGoModModule 读 go.mod 的 module 行值（无 module 行返回空串）。
func readGoModModule(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "module "))
		}
	}
	return ""
}
