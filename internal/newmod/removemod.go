package newmod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/engineenable"
	"github.com/gomooth/mooth/internal/moothpaths"
)

// StripModuleConfigSection 清理配置文件的 [modules.<name>] 段（段边界
// 精确：从段声明行到下一个 [ 段前；无段零动作幂等；无文件零动作）。
// remove-module 与升级链共用的单一剥段实现（路径注入口径——升级链带
// Options.ConfigPath，remove-module 走 cwd 相对缺省）。
func StripModuleConfigSection(name, configPath string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 无本地配置零动作
		}
		return fmt.Errorf("读配置文件失败: %w", err)
	}
	src := string(data)
	section := "\n[modules." + name + "]\n"
	idx := strings.Index(src, section)
	if idx < 0 {
		return nil // 无段零动作
	}
	rest := src[idx+len(section):]
	end := strings.Index(rest, "\n[")
	if end < 0 {
		rest = ""
	} else {
		rest = rest[end:]
	}
	if err := os.WriteFile(configPath, []byte(src[:idx]+rest), 0o644); err != nil {
		return fmt.Errorf("写配置文件失败: %w", err)
	}
	return nil
}

// RemoveOptions remove-module 的编排选项。
type RemoveOptions struct {
	// Name 模块名（= modules/ 下目录名）。
	Name string
	// ModulesDir 目标 modules 目录；空串按 DefaultModulesDir。
	ModulesDir string
	// DryRun 预演：只打印将执行的删除与依赖状态，零写入。
	DryRun bool
	// Out 输出目标；nil 缺省 os.Stdout。
	Out io.Writer
}

// RemoveModule 模块退役编排：名字校验（validateName 防路径穿越）→ 存在性
// （ReadDir 精确目录名匹配，防大小写不敏感 FS 上 os.Stat 误判）→ 引擎接线
// 归属读取 → AST 依赖扫描 → 删除树 → 重生成清单 → 引擎接线处置。
// 依赖非零：真实执行报错列调用方（先解除引用再退役）；DryRun 只注明
// 「实际执行将拒绝删除」（预演的职责是展示，不是拦截）。
// rm 成功而清单重生成失败时如实报半途态并指路 mooth regen-manifest
// （两命令互为救生索）。
//
// 引擎接线处置：该模块登记过使用方的引擎逐个释放归属，归属清空（没有别的
// 模块在用）的引擎拆除接线（engineenable.Disable）；已接线但没有归属记录的
// 引擎（手工接线或旧版 mooth 留下）不拆，报告列出与手工步骤。归属只认
// .mooth/engines.toml（仓根旧落点 .mooth-engines.toml 兼容读），不从配置或
// 代码推断。归属文件读不懂，或待拆引擎的接线在
// engines.go 里定位不到注册块（文件语法非法、标记注释的位置不对）时，在删除
// 任何东西之前报错——不留「模块已删、接线拆不了」的半成品。拆除到一半失败
// 的引擎不回滚：报告写出原因与手工步骤，其余引擎照常处理，最后汇总报错。
// DryRun 只列处置清单。
func RemoveModule(opts RemoveOptions) error {
	return removeModule(opts, engineenable.DisableTo)
}

// removeModule RemoveModule 的实现；disable 是拆除引擎接线的函数，RemoveModule
// 固定传 engineenable.DisableTo，用例借这个参数注入拆除失败。
func removeModule(opts RemoveOptions, disable func(out io.Writer, repoRoot, engine string) error) error {
	if err := validateName(opts.Name); err != nil {
		return err
	}

	modulesDir := opts.ModulesDir
	if modulesDir == "" {
		modulesDir = DefaultModulesDir
	}
	absModules, err := filepath.Abs(modulesDir)
	if err != nil {
		return fmt.Errorf("定位模块目录失败: %w", err)
	}
	moduleDir := filepath.Join(absModules, opts.Name)

	// 存在性：ReadDir 精确目录名（os.Stat 在大小写不敏感 FS 会误判存在）。
	entries, err := os.ReadDir(absModules)
	if err != nil {
		return fmt.Errorf("读取模块目录 %s 失败: %w", modulesDir, err)
	}
	exists := false
	var present []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		present = append(present, e.Name())
		if e.Name() == opts.Name {
			exists = true
		}
	}
	if !exists {
		sort.Strings(present)
		return fmt.Errorf("模块 %s 不存在, 现有模块: %s", opts.Name, strings.Join(present, "、"))
	}

	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	// rootDir = 模块目录父目录（模板仓根）
	rootDir := filepath.Dir(absModules)

	// 引擎接线归属先于一切改动读取：归属文件损坏时报错退出，模块树、清单与
	// 接线都不动。
	owners, err := engineenable.LoadOwners(rootDir)
	if err != nil {
		return fmt.Errorf("%w（未做任何改动）", err)
	}
	owned := owners.EnginesOf(opts.Name)
	unowned, err := unownedWiredEngines(rootDir, owners)
	if err != nil {
		return fmt.Errorf("%w（未做任何改动）", err)
	}

	// 依赖扫描：modulesDir 显式传 absModules（支持 ModulesDir 覆盖语义，基名非
	// modules 亦正确）。
	refs, err := ScanModuleRefs(rootDir, absModules, opts.Name)
	if err != nil {
		return fmt.Errorf("依赖扫描失败: %w", err)
	}

	// 预演：零写入，如实展示依赖状态（文件数/字节数，spec 口径）。
	if opts.DryRun {
		files, bytes := treeStats(moduleDir)
		fmt.Fprintf(out, "🔍 预演: 将删除模块树 %s（%d 个文件, %d 字节）并重生成模块清单\n",
			filepath.ToSlash(moduleDir), files, bytes)
		if len(refs) > 0 {
			fmt.Fprintf(out, "⚠️ 模块被 %d 处外围 import, 实际执行将拒绝删除（先解除引用再退役）:\n", len(refs))
			for _, r := range refs {
				fmt.Fprintf(out, "  - %s\n", r)
			}
		} else {
			fmt.Fprintln(out, "✅ 依赖扫描: 无外围引用, 删除后项目编译不受影响")
		}
		describeEnginePlan(out, rootDir, opts.Name, owned, owners, unowned)
		return nil
	}

	if len(refs) > 0 {
		return fmt.Errorf("模块 %s 被 %d 处外围 import, 先解除引用再退役:\n  %s",
			opts.Name, len(refs), strings.Join(refs, "\n  "))
	}

	// 待拆接线的引擎先过拆除前校验：拆除定位不到注册块时报错且不改文件，而它
	// 排在删除之后——不先校验，报错时模块树已删、归属已释放，接线却原地留下。
	if err := checkEngineTeardown(rootDir, opts.Name, owned, owners); err != nil {
		return fmt.Errorf("%w（未做任何改动）", err)
	}

	if err := os.RemoveAll(moduleDir); err != nil {
		return fmt.Errorf("删除模块树 %s 失败: %w", moduleDir, err)
	}
	fmt.Fprintf(out, "✅ 模块树已删除: %s\n", filepath.ToSlash(moduleDir))

	if err := RegenManifest(modulesDir); err != nil {
		return fmt.Errorf("模块 %s 树已删除, 但清单重生成失败: %w; 执行 mooth regen-manifest 修复清单（引擎接线未处理，归属登记 %s 仍含该模块；regen-manifest 也失败时，手工从 modules/modules.go 删除该模块的注册行）",
			opts.Name, err, engineenable.OwnersFile)
	}

	// 配置段清理（[modules.<name>]——装时追加段的对称退役；幂等；
	// 失败仅警告——树已删，段残留可人工清，不反向报失败）
	if err := StripModuleConfigSection(opts.Name, filepath.Join("storage", "config", "config.toml")); err != nil {
		fmt.Fprintf(out, "⚠️  配置段清理失败: %v\n", err)
	}
	fmt.Fprintf(out, "✅ 模块清单已重生成: %s\n", filepath.Join(modulesDir, ManifestFile))

	// 引擎接线处置在删树与清单重生成之后：拆除接线要跑 go mod tidy，清单须已
	// 不再引用被删的模块。
	if err := retireEngines(out, rootDir, opts.Name, owned, owners, unowned, disable); err != nil {
		return err
	}
	fmt.Fprintf(out, "🎉 模块 %s 退役完成（ecode 号段随删除自动释放）\n", opts.Name)
	return nil
}

// unownedWiredEngines 已接线却没有归属记录的引擎（字母序）：手工接线或旧版
// mooth 留下的接线。mooth 无从知道还有没有模块在用，模块退役时不自动拆。
func unownedWiredEngines(rootDir string, owners engineenable.Owners) ([]string, error) {
	wired, err := engineenable.WiredEngines(rootDir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(wired, func(engine string) bool { return len(owners[engine]) > 0 }), nil
}

// otherOwners 引擎的使用方里除去 module 之外的模块（「仍被谁使用」的说明用）。
func otherOwners(modules []string, module string) []string {
	return slices.DeleteFunc(slices.Clone(modules), func(m string) bool { return m == module })
}

// liveOwners 把使用方清单按「模块目录是否还在盘上」分两半：绕过 mooth 删除的
// 模块会在归属表里留下残登记——目录已不在的登记不算「仍被使用」（接线该拆
// 就拆），调用方对 gone 部分单独提示（手工清理或重装获得一致归属）。
func liveOwners(rootDir string, modules []string) (live, gone []string) {
	for _, m := range modules {
		if _, err := os.Stat(filepath.Join(rootDir, "modules", m)); err == nil {
			live = append(live, m)
		} else {
			gone = append(gone, m)
		}
	}
	return live, gone
}

// warnStaleOwners 归属表里有已不存在模块的登记时提示（接线处置与残留并存）。
func warnStaleOwners(out io.Writer, gone []string) {
	if len(gone) > 0 {
		fmt.Fprintf(out, "⚠️  归属表里仍有已不存在模块的登记: %s（绕过 mooth 删除的残留——它们不算「仍被使用」，可手工从 %s 清理）\n",
			strings.Join(gone, "、"), engineenable.OwnersFile)
	}
}

// describeEnginePlan 预演的引擎接线清单：模块登记过的引擎逐个写明退役后的
// 处置（按 engines.go 的现状：带标记的注册块拆得掉，不带标记的拆不掉，定位
// 不到注册块的接线异常），另列已接线但没有归属记录、不会自动拆除的引擎。
// 退役后不再在注册表里的引擎，部署配置仍选中它时列出取值核对项——接线拆除
// 后下次启动会因引擎未注册而失败。
func describeEnginePlan(out io.Writer, rootDir, module string, owned []string, owners engineenable.Owners, unowned []string) {
	if len(owned) == 0 && len(unowned) == 0 {
		fmt.Fprintf(out, "🔗 引擎接线: 模块 %s 未登记引擎归属，接线不受影响\n", module)
		return
	}
	fmt.Fprintln(out, "🔗 引擎接线:")
	for _, engine := range owned {
		live, gone := liveOwners(rootDir, otherOwners(owners[engine], module))
		warnStaleOwners(out, gone)
		if len(live) > 0 {
			fmt.Fprintf(out, "  - %s: 仍被模块 %s 使用，接线保留\n", engine, strings.Join(live, "、"))
			continue
		}
		desc, unwired := describeTeardown(rootDir, engine)
		fmt.Fprintf(out, "  - %s: %s\n", engine, desc)
		if unwired {
			warnDeployedSelection(out, rootDir, engine)
		}
	}
	for _, engine := range unowned {
		fmt.Fprintf(out, "  - %s: 已接线但没有归属记录（手工接线或旧版 mooth 留下），不会自动拆除\n", engine)
	}
}

// describeTeardown 退役模块是引擎最后一个使用方时，接线实际会怎么处置
// （预演清单的一行）。第二个返回值：拆除后引擎是否不在注册表里——部署配置
// 仍选中它的引擎，预演据此列出取值核对项。拆除前校验通不过的引擎如实写成
// 接线异常——实际执行会在删除模块之前报错，不会走到拆除。
func describeTeardown(rootDir, engine string) (desc string, unwired bool) {
	marked, unmarked, err := engineTeardownState(rootDir, engine)
	switch {
	case err != nil:
		return fmt.Sprintf("接线异常，实际执行会在删除前报错（%v）", err), false
	case marked > 0:
		// 部分注册块不带标记（unmarked > 0）时引擎没有彻底离线，注册表里仍有它
		return fmt.Sprintf("模块退役后没有模块使用它，将拆除接线（%s 的 %d 个带标记注册块及其 import 行、两份配置文件的 [consumer.%s]/[producer.%s] 段、go mod tidy）",
			engineenable.EnginesRelPath, marked, engine, engine), unmarked == 0
	case unmarked > 0:
		return "注册块不带 mooth 标记（手工接线或旧版 mooth 留下），不会自动拆除", false
	default:
		return "接线已不在（engines.go 没有它的注册块），只清理遗留的配置段与驱动依赖", true
	}
}

// warnDeployedSelection 预演对退役后不再在注册表里的引擎核对部署配置：
// storage/config/config.toml 的取值仍选中它时列入清单（接线拆除后下次启动
// 会因引擎未注册而失败）。只提示不改，与拆除侧同一口径；部署配置不存在或
// 读不了时跳过。
func warnDeployedSelection(out io.Writer, rootDir, engine string) {
	data, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(engineenable.DeployConfigRelPath)))
	if err != nil {
		return
	}
	hits := engineenable.DeployedEngineSelections(string(data), engine)
	if len(hits) == 0 {
		return
	}
	fmt.Fprintf(out, "    ⚠️  部署配置 %s 的 %s 仍选中该引擎，接线拆除后下次启动会因引擎未注册而失败；请改回已接线的引擎或删掉该取值\n",
		engineenable.DeployConfigRelPath, strings.Join(hits, "、"))
}

// checkEngineTeardown 拆除引擎接线之前的定位校验，在删除模块之前执行：退役后
// 无人使用的引擎，拆除时要能在 engines.go 里定位到它的注册块（文件读得到、
// 语法合法、标记注释下方是该引擎的注册块）。这些情形下拆除报错且不改任何
// 文件，而拆除排在删除模块树之后——校验前移，不留「模块已删、接线拆不了」
// 的半成品。
func checkEngineTeardown(rootDir, module string, owned []string, owners engineenable.Owners) error {
	for _, engine := range owned {
		// 与预演同口径：残登记（模块目录已不在）不算「仍被使用」——否则残登记
		// 加接线异常时校验被跳过，实际执行删了模块树才在拆线时报错（半成品）。
		if live, _ := liveOwners(rootDir, otherOwners(owners[engine], module)); len(live) > 0 {
			continue // 仍有模块使用，接线保留，不拆
		}
		if _, _, err := engineTeardownState(rootDir, engine); err != nil {
			return fmt.Errorf("引擎 %s 的接线异常，未删除模块 %s: %w；修正后重新执行", engine, module, err)
		}
	}
	return nil
}

// engineTeardownState 引擎接线拆除前的状态：注册块带标记、不带标记各几处
// （预演清单与删除前校验共用，两处看到的是同一份 engines.go）。engines.go
// 读不到、语法非法、标记注释的位置不对时报错——这些情形下拆除报错且不改
// 任何文件。
func engineTeardownState(rootDir, engine string) (marked, unmarked int, err error) {
	src, err := readEngines(rootDir)
	if err != nil {
		return 0, 0, err
	}
	return engineenable.MarkedBlocks(src, engine)
}

// readEngines 读仓根 engines.go 的源文本；文件不存在按非模板仓根报错，与拆除
// 接线时的报错口径一致。
func readEngines(rootDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(rootDir, engineenable.EnginesRelPath))
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("找不到 %s（非模板仓根）", engineenable.EnginesRelPath)
		}
		return "", fmt.Errorf("读 %s 失败: %w", engineenable.EnginesRelPath, err)
	}
	return string(data), nil
}

// retireEngines 模块删除后的引擎接线处置（清单见 RemoveModule 注释）：
// 释放归属，归属清空的引擎拆除接线（disable）并把拆除报告写进 out；没有归属
// 记录的已接线引擎只报告。归属释放失败不影响模块退役的结果（接线未动，报告
// 指路手工处理）。接线拆除失败的引擎同样已经释放归属——归属文件里不留已
// 删除模块的登记——报告写出原因与手工步骤后继续处理其余引擎，最后汇总报错：
// 此时 engines.go、配置段或依赖可能已被改动，必须让调用方看到。
func retireEngines(out io.Writer, rootDir, module string, owned []string, owners engineenable.Owners, unowned []string, disable func(io.Writer, string, string) error) error {
	var (
		failed []string // 拆除未完成的引擎（处理顺序）
		causes []error  // 与 failed 一一对应的失败原因
	)
	for _, engine := range owned {
		remaining, err := engineenable.ReleaseOwner(rootDir, engine, module)
		if err != nil {
			fmt.Fprintf(out, "⚠️  引擎 %s 的归属释放失败，接线未改动: %v\n", engine, err)
			printManualTeardown(out, engine, "如已无人使用请手工拆除")
			continue
		}
		live, gone := liveOwners(rootDir, otherOwners(owners[engine], module))
		warnStaleOwners(out, gone)
		if remaining > 0 && len(live) > 0 {
			fmt.Fprintf(out, "🔗 引擎 %s 接线保留（仍被模块 %s 使用）\n", engine, strings.Join(live, "、"))
			continue
		}
		if err := disable(out, rootDir, engine); err != nil {
			fmt.Fprintf(out, "⚠️  引擎 %s 的接线拆除未完成: %v\n", engine, err)
			printManualTeardown(out, engine, "接线可能只拆了一部分，请按下列步骤核对并手工处理")
			failed = append(failed, engine)
			causes = append(causes, err)
		}
	}
	// 无归属的已接线引擎：每引擎一行列出（不逐引擎重复三步手工说明——
	// 旧模板形态三个引擎都在时，报告会被同一段步骤拉长三倍），步骤按
	// <引擎> 占位列一次。
	if len(unowned) > 0 {
		fmt.Fprintf(out, "⚠️  %d 个引擎已接线但没有归属记录（手工接线或旧版 mooth 留下），不会自动拆除: %s\n",
			len(unowned), strings.Join(unowned, "、"))
		fmt.Fprintf(out, "   如已无人使用请逐引擎手工拆除（<引擎> 代入各引擎名）:\n")
		for i, step := range genericManualTeardownSteps() {
			fmt.Fprintf(out, "   %d. %s\n", i+1, step)
		}
	}
	switch len(failed) {
	case 0:
		// 退役成功收尾的写者迁移：仓根旧落点的归属文件迁入 .mooth/（读侧双读
		// 兜底，命令成功时收编旧文件）。旧文件不在则无事；失败不回滚——模块与
		// 接线都已处置完，只剩旧文件清理，报错指路手工删除。
		if err := engineenable.MigrateLegacyOwners(rootDir); err != nil {
			return fmt.Errorf("模块 %s 已删除且接线处置已完成，但旧归属文件（%s）迁入 %s 失败: %w（可手工删除 %s）",
				module, moothpaths.LegacyEnginesFile, moothpaths.EnginesFile, err, moothpaths.LegacyEnginesFile)
		}
		return nil
	case 1:
		return fmt.Errorf("模块 %s 已删除，但引擎 %s 的接线拆除未完成: %w", module, failed[0], causes[0])
	}
	// 多个引擎失败时原因逐个带上引擎名，各占一行
	named := make([]error, len(failed))
	for i, engine := range failed {
		named[i] = fmt.Errorf("%s: %w", engine, causes[i])
	}
	return fmt.Errorf("模块 %s 已删除，但引擎 %s 的接线拆除未完成:\n%w", module, strings.Join(failed, "、"), errors.Join(named...))
}

// printManualTeardown 报告里的手工拆除步骤：引导语一行，步骤逐条缩进列出。
func printManualTeardown(out io.Writer, engine, lead string) {
	fmt.Fprintf(out, "   %s:\n", lead)
	for i, step := range engineenable.ManualTeardownSteps(engine) {
		fmt.Fprintf(out, "   %d. %s\n", i+1, step)
	}
}

// genericManualTeardownSteps 多个无归属引擎共用一份手工步骤（<引擎> 为占位，
// 逐个代入）——内容与 engineenable.ManualTeardownSteps 逐条对应。
func genericManualTeardownSteps() []string {
	return []string{
		"删除 " + engineenable.EnginesRelPath + " 中各引擎的消费与生产两个注册块及其 import 行",
		"删除 storage/config/config.example.toml 与 storage/config/config.toml 中的 [consumer.<引擎>] 与 [producer.<引擎>] 段",
		"执行 go mod tidy",
	}
}

// treeStats 统计目录树内文件数与总字节数（预演展示用）。
func treeStats(dir string) (files, totalBytes int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		files++
		if info, err := d.Info(); err == nil {
			totalBytes += int(info.Size())
		}
		return nil
	})
	return files, totalBytes
}
