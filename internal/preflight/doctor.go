// doctor 一键体检：八检查编排——mooth 自身 / 模板仓识别 / layout
// 对拍（复用甲）/ config 完整性 / 引擎接线一致性 / 编译（复用乙）/ 已装市场
// 模块更新检查 / 旧落点残留。只读零写入。
// 分级总原则：运行时确定红 = fail；上手未完成 / 运行时可容错 = warn；检查
// 无对象 = skip（doctor 不越权做配置校验器——启动报错归平台层）。退出码语义
// （cmd 层落）：有 fail → 1，仅 warn/skip → 0。
package preflight

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/engineenable"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/moothpaths"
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

// DoctorOptions 体检运行选项：Offline 跳过市场模块的联网更新检查；
// Inspect 注入已装模块巡检替身（nil 时用 addmod.Inspect——测试不联网）。
// 巡检替身与 Inspect 同签名：状态列 + 警告行（归一失败等非致命事项）。
type DoctorOptions struct {
	Offline bool
	Inspect func([]addmod.Installed, string) ([]modver.Status, []string)
}

// RunDoctor 在 repoRoot 跑八检查并返回报告（各检查自吞错转 fail/warn，
// 顶层无 error）。检查顺序：mooth → repo 识别（失败则下游全 skip）→ layout →
// config → engines（config 缺失时只核对依赖行与驱动钉版，不跳过）→ build →
// modules（已装市场模块更新检查，永不 fail）→ legacy（旧落点与旧备份目录
// 残留，永不 fail）。
func RunDoctor(repoRoot string, opts DoctorOptions) Report {
	rep := Report{Mooth: MoothInfo{
		ModuleVersion: ResolveModuleVersion(),
		LayoutVersion: newmod.TemplateLayoutVersion,
	}}
	rep.add("mooth", StatusOK, fmt.Sprintf("mooth %s / %s", rep.Mooth.ModuleVersion, rep.Mooth.LayoutVersion))

	// ① 模板仓识别：engines.go 存在 + go.mod module 名（engineenable 判据沿用）
	enginesPath := filepath.Join(repoRoot, engineenable.EnginesRelPath)
	_, statErr := os.Stat(enginesPath)
	if statErr != nil || modulePath(filepath.Join(repoRoot, "go.mod")) != qstModule {
		rep.add("repo", StatusFail, "非模板仓根（找不到 internal/server/queuer/engines.go 或 go.mod module 名非 "+qstModule+"）——doctor 须在 quick-server-template 根目录执行")
		for _, n := range []string{"layout", "config", "engines", "build", "modules", "legacy"} {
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

	// ③ config 完整性 + ④ 引擎接线一致性。config 缺失或读不到时引擎项不跳过：
	// 引擎值无从查起，但 engines.go 已注册引擎的依赖行与 go.mod 里的驱动版本
	// 不依赖配置，照常核对。
	enginesSrc, _ := os.ReadFile(enginesPath)
	goModSrc, _ := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	cfgSrc, cfgErr := os.ReadFile(filepath.Join(repoRoot, "storage", "config", "config.toml"))
	switch {
	case os.IsNotExist(cfgErr):
		rep.add("config", StatusWarn, "未找到 storage/config/config.toml（fresh clone 上手第一步）——执行 cp storage/config/config.example.toml storage/config/config.toml")
	case cfgErr != nil:
		rep.add("config", StatusFail, "读 config.toml 失败: "+cfgErr.Error())
	default:
		st, detail := configCheck(string(cfgSrc))
		rep.add("config", st, detail)
	}
	st, detail := enginesCheck(string(cfgSrc), cfgErr, string(enginesSrc), string(goModSrc))
	rep.add("engines", st, detail)

	// ⑤ 编译（复用乙原语，真跑）
	if err := BuildVerify(repoRoot); err != nil {
		rep.add("build", StatusFail, err.Error())
	} else {
		rep.add("build", StatusOK, buildStep+" 与 "+vetStep+" 均通过")
	}

	// ⑥ 已装市场模块更新检查（doctor 在模板仓根执行，modules 目录即 repoRoot/modules）
	st, detail = modulesCheck(filepath.Join(repoRoot, "modules"), opts)
	rep.add("modules", st, detail)

	// ⑦ 旧落点残留（只读零写入，永不 fail——迁移归 upgrade-template 的成功
	// 收尾，doctor 只把状态摆上台面）
	st, detail = legacyCheck(repoRoot)
	rep.add("legacy", st, detail)
	return rep
}

// legacyPairs 旧落点与 .mooth/ 新落点的成对清单（origin/layout/engines）。
var legacyPairs = []struct{ legacy, fresh string }{
	{moothpaths.LegacyOriginFile, moothpaths.OriginFile},
	{moothpaths.LegacyLayoutFile, moothpaths.LayoutFile},
	{moothpaths.LegacyEnginesFile, moothpaths.EnginesFile},
}

// legacyCheck 旧布局落点与旧备份目录残留检查（只读零写入，永不 fail——
// 迁移归 upgrade-template 的成功收尾、删除归使用者，doctor 不越权）：
//
//   - 仓根旧落点存在（.mooth-origin/.mooth-layout/.mooth-engines.toml）→
//     提示运行 mooth upgrade-template 迁移到 .mooth/；
//   - 旧落点与 .mooth/ 新落点并存（迁移半途形态，新落点为准）→ 残留提示
//     并点名两个路径；
//   - 仓根残留旧版备份目录（.mooth-upgrade-backup/、.mooth-upgrade-backup-*/
//     、.mooth-gen-backup/）→ 可删提示（不代删）。
//
// 均无 → skip（检查无对象）。
func legacyCheck(repoRoot string) (Status, string) {
	var legacyOnly, both []string
	for _, p := range legacyPairs {
		_, legacyErr := os.Stat(filepath.Join(repoRoot, p.legacy))
		_, freshErr := os.Stat(filepath.Join(repoRoot, p.fresh))
		switch {
		case legacyErr == nil && freshErr == nil:
			both = append(both, p.legacy+" 与 "+p.fresh+" 并存（新落点为准，可删除旧落点）")
		case legacyErr == nil:
			legacyOnly = append(legacyOnly, p.legacy)
		}
	}
	var parts []string
	if len(legacyOnly) > 0 {
		parts = append(parts, "检测到旧落点: "+strings.Join(legacyOnly, "、")+"（运行 mooth upgrade-template 迁移到 .mooth/）")
	}
	if len(both) > 0 {
		parts = append(parts, "新旧落点并存残留: "+strings.Join(both, "、"))
	}
	if dirs := legacyBackupDirs(repoRoot); len(dirs) > 0 {
		parts = append(parts, "旧版备份目录残留，可删除: "+strings.Join(dirs, "、"))
	}
	if len(parts) == 0 {
		return StatusSkip, "旧落点无残留"
	}
	return StatusWarn, strings.Join(parts, "；")
}

// legacyBackupDirs 仓根残留的旧版备份目录名（.mooth-upgrade-backup、
// .mooth-upgrade-backup-*、.mooth-gen-backup；只列目录不列同名普通文件）。
func legacyBackupDirs(repoRoot string) []string {
	candidates := []string{moothpaths.LegacyBackupDir, moothpaths.LegacyGenBackupDir}
	matches, _ := filepath.Glob(filepath.Join(repoRoot, moothpaths.LegacyModuleBackupPrefix+"*"))
	for _, m := range matches {
		candidates = append(candidates, filepath.Base(m))
	}
	var dirs []string
	for _, name := range candidates {
		if info, err := os.Stat(filepath.Join(repoRoot, name)); err == nil && info.IsDir() {
			dirs = append(dirs, name)
		}
	}
	slices.Sort(dirs)
	return dirs
}

// modulesCheck 已装市场模块巡检（只读零写入，永不 fail——模块更新的处置归
// add-module/upgrade-module 通道，doctor 只把状态摆上台面）：
//
//   - 无已装（无基线且无损坏）→ skip。
//   - Offline 且已装 → ok「--offline，未检查更新」，不触网（Inspect 不被调用）。
//   - 有损坏基线 / 有未能检查（unknown）/ 有可升级（behind、unreleased、legacy）
//     → warn，逐项点名；全为最新发布版 → ok。
func modulesCheck(modulesDir string, opts DoctorOptions) (Status, string) {
	installed, corrupt := addmod.LoadInstalled(modulesDir)
	if len(installed) == 0 && len(corrupt) == 0 {
		return StatusSkip, "未安装市场模块"
	}
	names := make([]string, 0, len(installed))
	for _, it := range installed {
		names = append(names, it.Name)
	}

	// 损坏基线先摆上台面（offline 分支同样要看见——损坏是本机事实、与网络无关）
	var parts []string
	warn := false
	if len(corrupt) > 0 {
		warn = true
		parts = append(parts, "安装基线损坏（remove-module 后 add-module 重装获得基线）: "+strings.Join(corrupt, "、"))
	}

	if opts.Offline {
		detail := fmt.Sprintf("已装 %d 个市场模块（--offline，未检查更新）: %s", len(installed), strings.Join(names, "、"))
		if warn {
			return StatusWarn, detail + "；" + strings.Join(parts, "；")
		}
		return StatusOK, detail
	}

	inspect := opts.Inspect
	if inspect == nil {
		inspect = addmod.Inspect
	}
	var unknown, upgradable []string
	statuses, warnings := inspect(installed, "")
	for _, w := range warnings {
		warn = true
		parts = append(parts, w)
	}
	for _, st := range statuses {
		switch st.State {
		case modver.StateLatest:
			// 已最新，不占文案
		case modver.StateUnknown:
			unknown = append(unknown, st.Module)
		default: // behind / unreleased / legacy：可升级
			upgradable = append(upgradable, fmt.Sprintf("%s %s → %s（%s）", st.Module, st.Version, st.Latest, modver.Describe(st)))
		}
	}
	if len(unknown) > 0 {
		warn = true
		parts = append(parts, "未能检查模块更新: "+strings.Join(unknown, "、"))
	}
	if len(upgradable) > 0 {
		warn = true
		parts = append(parts, "有可升级模块: "+strings.Join(upgradable, "；"))
	}
	if warn {
		return StatusWarn, strings.Join(parts, "；")
	}
	return StatusOK, fmt.Sprintf("已装 %d 个市场模块，均为最新发布版: %s", len(installed), strings.Join(names, "、"))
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

// enginesCheck 引擎接线一致性，结论由三部分组成，项级状态取其中最严重的
// 一个（各部分结论按序写进 detail；JSON 消费者看整体状态足够决策）：
//
//   - 有配置时的接线核对（configuredEngineWiring）+ 配置未引用引擎的依赖行
//     核对（registeredEngineDeps）。
//   - 配置缺失 / 读取失败 / 存在但为空时只核对依赖行（registeredEngineDeps），
//     不跳过：引擎值无从查起按 warn 计，但 engines.go 已注册引擎的 go.mod
//     依赖行不依赖配置，跳过会让编译即红的缺口在补上配置之前无人发现。
//     文案按 cfgErr 区分成「文件不存在 / 读取失败 / 存在但无引擎段」。
//   - 驱动钉版（两种情况都查，enginePinDeltas）：go.mod 里的引擎驱动版本与
//     mooth 钉版不一致时提示。只告警不判失败——已接线的驱动照常可用，差异
//     只说明它与同一版本 mooth 下次连带启用会写入的版本不同。
func enginesCheck(cfg string, cfgErr error, enginesSrc, goModSrc string) (Status, string) {
	var (
		parts  []string
		status Status
	)
	switch {
	case cfgErr != nil && os.IsNotExist(cfgErr):
		depStatus, depParts := registeredEngineDeps(enginesSrc, goModSrc, nil)
		status = atLeastWarn(depStatus) // 配置缺失至少告警；缺依赖的失败保持
		parts = append(parts, "配置文件不存在，仅检查依赖行")
		parts = append(parts, depParts...)
	case cfgErr != nil:
		depStatus, depParts := registeredEngineDeps(enginesSrc, goModSrc, nil)
		status = atLeastWarn(depStatus)
		parts = append(parts, "读取 config.toml 失败（"+cfgErr.Error()+"），仅检查依赖行")
		parts = append(parts, depParts...)
	case cfg == "":
		depStatus, depParts := registeredEngineDeps(enginesSrc, goModSrc, nil)
		status = atLeastWarn(depStatus)
		parts = append(parts, "配置存在但无引擎段（文件为空），仅检查依赖行")
		parts = append(parts, depParts...)
	default:
		status, parts = configuredEngineWiring(cfg, enginesSrc, goModSrc)
		// 配置未引用的已注册引擎不在接线核对范围内，依赖行照常核对：注册了
		// 没依赖编译即红。只报缺口（齐备的结论接线部分已给）；配置已引用的
		// 引擎接线核对已覆盖，跳过以免同缺口报两遍。
		if depStatus, depParts := registeredEngineDeps(enginesSrc, goModSrc, configReferencedEngines(cfg)); depStatus == StatusFail {
			status = StatusFail
			parts = append(parts, depParts...)
		}
	}
	if deltas := enginePinDeltas(goModSrc); len(deltas) > 0 {
		status = atLeastWarn(status)
		parts = append(parts, "引擎驱动版本与 mooth 钉版不一致（提示不报错，升级驱动时按 mooth 钉版对齐）: "+strings.Join(deltas, "、"))
	}
	return status, strings.Join(parts, "；")
}

// configReferencedEngines 配置里引用的非 redis 引擎名（消费与生产两侧，小写
// 归一后）：这些引擎的 go.mod 依赖行由接线核对（engineWiringGaps）覆盖，
// registeredEngineDeps 跳过它们，同一缺口不报两遍。
func configReferencedEngines(cfg string) map[string]bool {
	consumer, _ := readEngineValue(cfg, "consumer")
	producer, _ := readEngineValue(cfg, "producer")
	exclude := map[string]bool{}
	for _, engine := range []string{strings.ToLower(consumer), strings.ToLower(producer)} {
		if engine != "" && engine != "redis" {
			exclude[engine] = true
		}
	}
	return exclude
}

// atLeastWarn 状态为 ok 时升为 warn；warn 与 fail 原样返回（只升不降）。
func atLeastWarn(st Status) Status {
	if st == StatusOK {
		return StatusWarn
	}
	return st
}

// configuredEngineWiring 有配置时的接线核对，消费、生产两侧各按引擎值给结论：
// consumer 空 = ok（运行时 normalizeEngine 归一 redis，与平台行为一致）；
// producer 空或未配 = 懒构造合法——**无运行时归一**（qst mqhelper GetProducer
// 对空 engine 返回 ErrProducerNotConfigured，doctor 不得称已归一接线，结论
// 须与运行时一致）；非 redis 引擎三落点核对——engines.go 注册行 + go.mod
// 依赖 + config 段，缺口 fail 且点名（运行时确定红：启动即报错，doctor 把
// 「启动才发现」提前到「上手第一天」）。httpsqs 三落点齐备时追加投递语义
// 警示（at-most-once：破坏性读无备份协议，崩溃窗口丢消息——语义事实非接线
// 缺陷，warn 放行不阻断）。
func configuredEngineWiring(cfg, enginesSrc, goModSrc string) (Status, []string) {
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
		status = atLeastWarn(status)
		parts = append(parts, httpsqsSemanticsWarn)
	}
	return status, parts
}

// redisWord 空值/redis 的展示词（空=运行时归一 redis，与平台行为一致）。
func redisWord(engine string) string {
	if engine == "" {
		return "redis（空值运行时归一）"
	}
	return engine
}

// registeredEngineDeps 已注册引擎的依赖行核对：engines.go 有注册行（消费或
// 生产任一）的引擎，go.mod 须有对应的驱动依赖——注册了却没有依赖，编译即
// 红，判失败并点名；没有缺口时给出核对结论。exclude 里的引擎跳过（配置已
// 引用、接线核对已覆盖的引擎，避免同缺口报两遍）。缺省引擎 redis 不在核对
// 范围（模板恒已接线，不在钉版表内）。
func registeredEngineDeps(enginesSrc, goModSrc string, exclude map[string]bool) (Status, []string) {
	var wired, missing []string
	for _, engine := range driverEngines() {
		if exclude[engine] {
			continue
		}
		if !engineRegistered(enginesSrc, engine) {
			continue
		}
		drv := engineenable.Drivers[engine]
		wired = append(wired, engine)
		if _, ok := goModRequireVersion(goModSrc, drv.Pkg); !ok {
			missing = append(missing, engine+"（"+drv.Pkg+"）")
		}
	}
	switch {
	case len(missing) > 0:
		return StatusFail, []string{"engines.go 已注册但 go.mod 缺依赖: " + strings.Join(missing, "、")}
	case len(wired) > 0:
		return StatusOK, []string{"已接线引擎依赖行齐备: " + strings.Join(wired, "、")}
	default:
		return StatusOK, []string{"engines.go 未注册缺省引擎之外的引擎"}
	}
}

// engineRegistered engines.go 是否有该引擎的注册行（消费或生产任一）。
func engineRegistered(enginesSrc, engine string) bool {
	return containsLineMark(enginesSrc, `mqhelper.RegisterEngine("`+engine+`"`) ||
		containsLineMark(enginesSrc, `mqhelper.RegisterProducer("`+engine+`"`)
}

// enginePinDeltas 逐引擎比较 go.mod 里的驱动版本与 mooth 钉版
// （engineenable.Drivers）：go.mod 依赖了该引擎的驱动、且版本不等于钉版时，
// 返回一条「引擎: go.mod 版本，mooth 钉 版本」；版本一致、或 go.mod 没有依赖
// 该引擎的，不出现在结果里。按引擎名升序。
func enginePinDeltas(goModSrc string) []string {
	var deltas []string
	for _, engine := range driverEngines() {
		drv := engineenable.Drivers[engine]
		version, ok := goModRequireVersion(goModSrc, drv.Pkg)
		if !ok || version == drv.Version {
			continue
		}
		deltas = append(deltas, fmt.Sprintf("%s: go.mod %s，mooth 钉 %s", engine, version, drv.Version))
	}
	return deltas
}

// driverEngines 钉版表的引擎名，按名升序（map 遍历顺序不定，排序后输出可复现）。
func driverEngines() []string {
	engines := make([]string, 0, len(engineenable.Drivers))
	for engine := range engineenable.Drivers {
		engines = append(engines, engine)
	}
	slices.Sort(engines)
	return engines
}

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
	} else if _, ok := goModRequireVersion(goModSrc, drv.Pkg); !ok {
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
