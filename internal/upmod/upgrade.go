package upmod

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
)

// Options 升级参数。
type Options struct {
	Name       string // 模块名（modules/ 下目录名）
	Version    string // 目标模块版本（空=升到最新发布版；HEAD=主干当前内容）
	Remote     string // 市场仓远端（显式旗标）
	Source     string // 本地市场源路径（显式旗标；优先级最高）
	CacheDir   string // 远端克隆缓存（空=~/.mooth/market；测试注入）
	ModulesDir string // 目标 modules 目录；空串按 newmod.DefaultModulesDir
	ConfigPath string // 目标配置文件；空串按 storage/config/config.toml
	Force      bool   // 显式放弃本地修改
	Merge      bool   // 逐文件三方合并保留本地修改（冲突留标记，以非零结果结束）
	DryRun     bool   // 预演：只输出变更摘要不落盘
	Out        io.Writer
	Verify     func() error // 编译自检（cmd 层注入 finishBuild；nil=跳过）
}

// Upgrade 受守护的市场模块升级：判脏（零网络）→ 破坏闸（模型按结构体名
// 对拍 + 枚举取值/错误码数值/路由路径三类扩展快照）→ 预检 →
// 干净才执行（备份→剥段→装新版→配置值回放→编译自检），任一步失败恢复
// 原样；有本地修改时拒绝并给按 git 状态的出路序列（保留须显式 --merge，
// 放弃须显式 --force）。
func Upgrade(opts Options) error {
	if opts.Name == "" {
		return errors.New("name 必填")
	}
	if !addmod.IsValidName(opts.Name) {
		return fmt.Errorf("非法模块名 %q（小写字母/数字，字母开头）", opts.Name)
	}
	if opts.Force && opts.Merge {
		return errors.New("--force 与 --merge 互斥（放弃与保留不可同时成立）")
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	modulesDir := opts.ModulesDir
	if modulesDir == "" {
		modulesDir = newmod.DefaultModulesDir
	}
	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = filepath.Join("storage", "config", "config.toml")
	}
	targetRoot := filepath.Dir(modulesDir)
	moduleRoot := filepath.Join(modulesDir, opts.Name)

	// 1. 模块不在标准位：非安装器管辖形态（中断残留备份给归还指引）
	if _, err := os.Stat(moduleRoot); err != nil {
		backupRel := moothpaths.ModuleBackupPrefix + opts.Name
		backup := filepath.Join(targetRoot, backupRel)
		if _, berr := os.Stat(backup); berr == nil {
			return fmt.Errorf("模块 %s 不存在，但 %s 存在升级中断的备份（%s）——先移回: mv %s %s，再执行 mooth regen-manifest 修复清单，然后重试升级",
				opts.Name, backupRel, backup, backup, moduleRoot)
		}
		return fmt.Errorf("模块 %s 不存在（升级只管辖 add-module 装出的形态，modules/ 下未见该目录）: %w", opts.Name, err)
	}

	// 出厂模块专属指路（随模板仓演进，非市场安装形态——防 remove+add
	// 把出厂件换成市场镜像；名单单一权威在 addmod.FactoryModules）
	if addmod.FactoryModules[opts.Name] {
		return fmt.Errorf("%s 是模板出厂模块（随模板仓演进，非市场安装形态）——升级模板仓即获得其演进；勿 remove+add 重装（会把出厂件换成市场镜像）", opts.Name)
	}

	// 2. 装时基线
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil {
		return fmt.Errorf("读装时基线失败: %w", err)
	}
	if b == nil {
		return fmt.Errorf("模块 %s 无装时基线（存量安装形态）——remove-module 后 add-module 重装一次获得基线", opts.Name)
	}
	if addmod.IsLocalBaseline(b) {
		return fmt.Errorf("模块 %s 的基线为本地目录形态（%s），无升级基线——remove-module 后改用远端或 git clone 形态源重装", opts.Name, b.Version)
	}

	// 3. 判脏（本地零网络）；--merge 的合并安排在预演分支之后定（预演零副作用）
	dirty, err := CheckDirty(moduleRoot, b)
	if err != nil {
		return err
	}

	// 4. 源组合：CLI 旗标 > 装时记录源（缓存路径归一回远端）> DefaultRemote；
	// 缺省取最新发布版（远端版本发现在这里做一次，目标版传给 Resolve）
	remote, source := opts.Remote, opts.Source
	if source == "" && remote == "" {
		if remote = addmod.NormalizeSource(b.Source); remote == "" {
			// 归一失败不静默：私有市场仓存量基线会拿官方版本表比对，提示显式 --remote
			fmt.Fprintf(out, "⚠️ 模块 %s 的基线源无法归一（缓存已清且非官方市场指纹）——已回退官方市场仓比对；如使用私有市场仓请显式 --remote\n", opts.Name)
			remote = addmod.DefaultRemote
		}
	}
	want := strings.TrimSpace(opts.Version)
	latest := ""
	var tags []string // 市场源的模块版本列表（远端形态做版本发现时取齐，途经版计算复用）
	if source == "" {
		// 远端形态才做版本发现（缺省取最新发布版）；本地源取当前内容语义，
		// 版本发现不适用
		tagsFound, tagsErr := modver.Tags(remote, opts.Name)
		if tagsErr == nil {
			tags = tagsFound
			latest = modver.Latest(tags)
		} else if want == "" {
			return fmt.Errorf("取版本列表失败: %v", tagsErr)
		}
		if want == "" && latest == "" {
			return fmt.Errorf("模块 %s 尚无发布版本（市场仓没有 %s/v* tag）——用 --version HEAD 安装当前主干内容", opts.Name, opts.Name)
		}
	}
	inst := modver.Installed{Name: opts.Name, Version: b.Version, Ref: b.Ref, Format: b.Format}

	// 5. 「已是最新发布版」快速出口（零克隆）：有本地修改而未表态的树先走
	// 下面的判脏拒绝（要目标树对照上游差异），其余在取版之前直出
	refuse := !dirty.Clean() && !opts.Force && !opts.Merge
	if want == "" && latest != "" && !refuse && !modver.IsHead(inst) && b.Ref == modver.Tag(opts.Name, latest) {
		fmt.Fprintf(out, "✅ 模块 %s 已是最新发布版（%s），无需升级\n", opts.Name, latest)
		return nil
	}

	res, err := addmod.Resolve(addmod.Options{
		Name:     opts.Name,
		Remote:   remote,
		Source:   source,
		Version:  targetVersionOf(want, latest),
		CacheDir: opts.CacheDir,
	})
	if err != nil {
		return fmt.Errorf("取目标版源失败: %w", err)
	}
	if res.Temp {
		defer os.RemoveAll(res.Dir)
	}
	srcDir := res.Dir
	targetModuleRoot := filepath.Join(srcDir, "modules", opts.Name)

	// 6. 有本地修改而未加旗标：拒绝——改动清单 + 上游差异概要 + 按 git 状态的出路
	if refuse {
		return fmt.Errorf("%s", dirtyRefusal(opts.Name, moduleRoot, targetModuleRoot, dirty, targetRoot))
	}

	// 7. 文件集哈希（同版判定与未发布内容表态共用，破坏闸之前取齐）
	targetHashes, err := addmod.TreeHashes(targetModuleRoot)
	if err != nil {
		return err
	}

	// 7.5 未发布内容表态：已装为主干内容、缺省目标恰是它声明过的最新发布版
	// 而内容又不一致时，缺省取版会覆盖未发布内容——表态后再升
	if want == "" && modver.IsHead(inst) && latest == b.Version {
		if dirty.Clean() && sameFileSet(b.Files, targetHashes) {
			fmt.Fprintf(out, "✅ 模块 %s 已装内容与最新发布版 %s 一致，无需升级\n", opts.Name, latest)
			return nil
		}
		return fmt.Errorf("模块 %s 已装为未发布内容（%s），与最新发布版 %s 内容不一致，缺省取最新发布版会覆盖它——表态取版再升级:\n  - --version HEAD：以装时主干内容为准（重装即恢复）\n  - --version %s：改取最新发布版", opts.Name, b.Version, latest, latest)
	}

	// 8. 破坏闸：模型（结构体名键）与枚举/错误码/路由三类快照对拍 → 拒绝（宁严勿松）
	targetModels, targetEnums, targetCodes, targetRoutes, err := addmod.SnapshotModels(targetModuleRoot)
	if err != nil {
		return fmt.Errorf("解析目标版快照失败: %w", err)
	}
	modelBreaking, modelNonBreaking := BreakingChanges(b.Models, targetModels)
	breaking := modelBreaking
	breaking = append(breaking, BreakingEnums(b.Enums, targetEnums)...)
	breaking = append(breaking, BreakingCodes(b.Codes, targetCodes)...)
	routeBreaking, routeNonBreaking := BreakingRoutes(b.Routes, targetRoutes)
	breaking = append(breaking, routeBreaking...)
	nonBreaking := append(modelNonBreaking, routeNonBreaking...)
	if len(breaking) > 0 {
		return fmt.Errorf("目标版本含破坏性变更，无自动升级路径——remove-module 后 add-module 重装并自行迁移数据:\n%s", changeReport(breaking, nonBreaking))
	}

	// 9. 预检复跑（特征闸+三方依赖——先于任何写盘；Install 内还会再跑同闸）
	if meta, err := addmod.LoadModuleMeta(targetModuleRoot); err != nil {
		return fmt.Errorf("读模块元数据失败: %w", err)
	} else if meta != nil && len(meta.Requires) > 0 {
		missing, err := addmod.CheckFeatures(targetRoot, meta.Requires)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return fmt.Errorf("目标模板仓缺少新版本所需能力——先升级模板仓再升级模块:\n  缺失: %s", strings.Join(missing, "\n        "))
		}
	}
	if missing, err := addmod.CheckThirdParty(targetModuleRoot, filepath.Join(targetRoot, "go.mod")); err == nil && len(missing) > 0 {
		return fmt.Errorf("新版本引入了目标仓未声明的依赖——先执行:\n  go get %s", strings.Join(missing, " \n  go get "))
	}

	// 10. 同版幂等（文件集哈希为权威）
	if dirty.Clean() && sameFileSet(b.Files, targetHashes) {
		fmt.Fprintf(out, "✅ 模块 %s 已是该版本（%s），无需升级\n", opts.Name,
			modver.Display(modver.Installed{Name: opts.Name, Version: res.Version, Ref: res.Ref}))
		return nil
	}

	// 11. 预演：零写盘（途经各版的变更记录按需取——远端逐版浅取是允许的联网行为）
	if opts.DryRun {
		hdr, releases := dryRunChangelog(opts.Name, b, inst, res, source, remote, tags, targetModuleRoot)
		dryRunReport(out, hdr, releases, moduleRoot, targetModuleRoot, targetHashes, configPath, dirty)
		// 非破坏性变更清单（预演与实际升级共用）：破坏性与非破坏性分两段
		// 报告，使用者能区分必须处理与可选处理的变更
		if len(nonBreaking) > 0 {
			writeChangeSection(out, fmt.Sprintf("非破坏性变更（%d 项，随升级生效）", len(nonBreaking)), nonBreaking)
		}
		return nil
	}

	// 非破坏性变更清单（实际升级）：破坏性与非破坏性分两段报告
	if len(nonBreaking) > 0 {
		writeChangeSection(out, fmt.Sprintf("非破坏性变更（%d 项，随升级生效）", len(nonBreaking)), nonBreaking)
	}

	// 9.5 --merge：合并的前提先查清（只读）——不是 git 仓，或有已改文件取不到装时
	// 内容（项目的 git 历史与市场源里都没有），都在写盘之前拒绝。装时内容在这里
	// 取齐，合并时沿用；合并本身在新版装好之后做（见执行段）
	var postInstall func(backupDir string) (lm localMerge, err error)
	var merged localMerge
	if opts.Merge && !dirty.Clean() {
		modulePath := filepath.ToSlash(filepath.Join("modules", opts.Name))
		if inside, _ := gitState(targetRoot, modulePath); !inside {
			return fmt.Errorf("--merge 需要 git 仓（%s 不是 git 仓）——改用 --force / 手动重放；或先建 git 仓并提交一次，再 --merge", targetRoot)
		}
		plan := splitMergeable(dirty, moduleRoot, targetModuleRoot)
		var missing []string
		var fetchFail string
		plan.bases, missing, fetchFail = installContents(targetRoot, modulePath, plan.mergeable, b, opts.CacheDir)
		if len(missing) > 0 {
			return errMissingBase(missing, b, fetchFail)
		}
		postInstall = func(backupDir string) (localMerge, error) {
			lm, err := mergeBackLocal(moduleRoot, backupDir, dirty, plan, b, targetModuleRoot)
			if err != nil {
				return localMerge{}, err
			}
			merged = lm
			writeMergeReport(out, lm)
			return lm, nil
		}
	}

	// 12. 干净执行（--force 跳过判脏但闸与检测照跑，上方已过）
	if !dirty.Clean() && opts.Force {
		discarded := append(append(append([]string{}, dirty.Changed...), dirty.Extra...), dirty.Removed...)
		fmt.Fprintf(out, "⚠️  --force 将丢弃以下本地修改（%d 项）:\n", len(discarded))
		for _, f := range discarded {
			fmt.Fprintf(out, "  - %s\n", f)
		}
		if inside, uncommitted := gitState(targetRoot, filepath.ToSlash(filepath.Join("modules", opts.Name))); inside && !uncommitted {
			fmt.Fprintln(out, "ℹ️  修改已在 git 历史中，之后可 cherry-pick 捞回")
		}
	}
	err = executeUpgrade(out, opts, res, moduleRoot, modulesDir, configPath, postInstall)
	if err != nil {
		return err
	}
	if b.Format < addmod.BaselineSnapshotFormat {
		fmt.Fprintf(out, "ℹ️  装时基线已按新格式写回（format=%d，记录模块版本与取版 ref）\n", addmod.BaselineSnapshotFormat)
	}
	if len(merged.conflicted) > 0 {
		version := opts.Version
		if installed, err := addmod.LoadBaseline(moduleRoot); err == nil && installed != nil {
			version = installed.Version
		}
		return errMergeConflicts(merged, version)
	}
	return nil
}

// targetVersionOf 取版目标：显式版本优先，缺省取最新发布版（HEAD 形态原样
// 传递给 Resolve 归一）。
func targetVersionOf(want, latest string) string {
	if want != "" {
		return want
	}
	return latest
}

// executeUpgrade 执行段：捕获配置原文 → 备份旧树 → 剥段 → 装新版 →
// 配置值回放 → （--merge：把备份里的本地修改合回新版）→ 编译自检；任一步
// 失败恢复原样（树/配置/清单）。postInstall 为 nil 时没有合并这一步；它返回合并
// 的结果——有文件留着冲突标记时不做编译自检，备份目录也保留下来。
func executeUpgrade(out io.Writer, opts Options, res addmod.Resolved, moduleRoot, modulesDir, configPath string, postInstall func(backupDir string) (localMerge, error)) error {

	section, hasSection := CaptureSection(opts.Name, configPath)
	vals := map[string]string{}
	if hasSection {
		vals = ParseUserValues(section)
	}

	// 备份位：modules/ 之外（防清单重生成把备份树当模块扫进 modules.go——
	// 备份内含 module.go 标记）；同卷 rename 原子
	backupRoot := filepath.Dir(modulesDir)
	backupRel := moothpaths.ModuleBackupPrefix + opts.Name
	backupDir := filepath.Join(backupRoot, backupRel)
	// .mooth/upgrade/ 先于 rename 建立（rename 需要目标父目录在盘上）；目录自身
	// 不留 .gitignore——升级收尾备份被清掉后不残留任何文件，git 忽略规则由
	// 保留形态的备份目录自带（见 noteKeptBackup）
	if err := os.MkdirAll(filepath.Join(backupRoot, moothpaths.UpgradeDir), 0o755); err != nil {
		return fmt.Errorf("创建备份目录失败: %w", err)
	}
	_ = os.RemoveAll(backupDir) // 上次异常残留防御
	if err := os.Rename(moduleRoot, backupDir); err != nil {
		return fmt.Errorf("备份旧模块树失败: %w", err)
	}

	restore := func(cause error) error {
		_ = os.RemoveAll(moduleRoot)
		if err := os.Rename(backupDir, moduleRoot); err != nil {
			return fmt.Errorf("升级失败且恢复受阻（旧树备份在 %s，请手动移回 %s）: %v（原始错误: %v）",
				backupDir, moduleRoot, err, cause)
		}
		// 无条件剥段（幂等）：原段存在则回写原文；不存在则清掉 install
		// 追加的缺省段——「已恢复升级前状态」零残留
		if err := newmod.StripModuleConfigSection(opts.Name, configPath); err != nil {
			return fmt.Errorf("升级失败且配置恢复受阻: %v（原始错误: %v）", err, cause)
		}
		if hasSection {
			if err := appendSectionText(configPath, section); err != nil {
				return fmt.Errorf("升级失败且配置恢复受阻: %v（原始错误: %v）", err, cause)
			}
		}
		if err := newmod.RegenManifest(modulesDir); err != nil {
			return fmt.Errorf("升级失败，树与配置已恢复但清单重生成失败——执行 mooth regen-manifest 修复: %v（原始错误: %v）", err, cause)
		}
		return fmt.Errorf("升级失败，已恢复升级前状态: %w", cause)
	}

	if err := newmod.StripModuleConfigSection(opts.Name, configPath); err != nil {
		return restore(err)
	}
	if err := addmod.Install(addmod.Options{
		Name:       opts.Name,
		Source:     res.Dir,
		Resolved:   &res,
		ModulesDir: modulesDir,
		ConfigPath: configPath,
		CacheDir:   opts.CacheDir,
	}); err != nil {
		return restore(err)
	}
	if len(vals) > 0 {
		replayed, dropped, err := ReplayUserValues(opts.Name, configPath, vals)
		if err != nil {
			return restore(err)
		}
		for _, k := range dropped {
			fmt.Fprintf(out, "⚠️  配置键 %s 未在新版声明，未回写（请自行确认是否仍需要）\n", k)
		}
		for _, k := range replayed {
			fmt.Fprintf(out, "✅ 配置用户值已保留: %s\n", k)
		}
	}
	var lm localMerge // 合并结果；没有合并这一步时为零值
	if postInstall != nil {
		var err error
		if lm, err = postInstall(backupDir); err != nil {
			return restore(err)
		}
	}
	switch {
	case lm.hasConflictMarkers():
		// 留着冲突标记的树编译必败；自检失败会回滚整个升级，而冲突要留给使用者解决
		fmt.Fprintln(out, "⚠️  存在合并冲突，未做编译自检——解决冲突后请自行运行 go build ./... 与 go vet ./...")
	case opts.Verify != nil:
		if err := opts.Verify(); err != nil {
			return restore(fmt.Errorf("编译自检失败: %w", err))
		}
	}

	// 有文件需要人工处理时命令以非零退出码结束（见 Upgrade），这几种情形不报「升级完成」
	switch {
	case lm.hasConflictMarkers():
		// 备份目录里是升级前的工作区原样（含未提交的修改）。文件里留着冲突标记时
		// 保留它：处理冲突期间可以据此找回升级前的内容
		fmt.Fprintf(out, "ℹ️  模块 %s 已升到新版，有 %d 个文件留有冲突标记，待处理\n", opts.Name, lm.markerCount())
		noteKeptBackup(out, backupRoot, backupRel)
		fmt.Fprintf(out, "🎉 收尾: 解决合并冲突 → 重启服务（AutoMigrate 补列）→ 跑 %s 自举命令（如 sync-permissions）→ 提交一次获得新基线\n", opts.Name)
	case len(lm.conflicted) > 0:
		_ = os.RemoveAll(backupDir)
		fmt.Fprintf(out, "ℹ️  模块 %s 已升到新版，有 %d 个文件需要人工处理\n", opts.Name, len(lm.conflicted))
		fmt.Fprintf(out, "🎉 收尾: 处理需要人工处理的文件 → 重启服务（AutoMigrate 补列）→ 跑 %s 自举命令（如 sync-permissions）→ 提交一次获得新基线\n", opts.Name)
	default:
		_ = os.RemoveAll(backupDir)
		fmt.Fprintf(out, "✅ 模块 %s 已升到 %s\n", opts.Name,
			modver.Display(modver.Installed{Name: opts.Name, Version: res.Version, Ref: res.Ref}))
		fmt.Fprintf(out, "🎉 收尾: 重启服务（AutoMigrate 补列）→ 跑 %s 自举命令（如 sync-permissions）→ 建议提交一次获得新基线\n", opts.Name)
	}
	return nil
}

// noteKeptBackup 备份目录保留下来时提示它的位置。目录的 .gitignore 经
// moothpaths.EnsureIgnoredDir 写入内容为 * 的忽略规则（已有文件不覆盖）：
// 备份不出现在 git status 里，不会被连同升级结果一并提交。备份是模块整树
// rename——模块自带根级 .gitignore 已在备份根时保持原样（此时目录内容是否
// 被 git 忽略以模块自己的规则为准）。
func noteKeptBackup(out io.Writer, backupRoot, backupRel string) {
	backupDir := filepath.Join(backupRoot, backupRel)
	gitignore := filepath.Join(backupDir, ".gitignore")
	if _, err := os.Stat(gitignore); err != nil {
		if err := moothpaths.EnsureIgnoredDir(backupRoot, backupRel); err != nil {
			fmt.Fprintf(out, "ℹ️  升级前的工作区备份在 %s（含未提交的修改；不要提交这个目录，确认不再需要后可删除）\n", backupDir)
			return
		}
		fmt.Fprintf(out, "ℹ️  升级前的工作区备份在 %s（含未提交的修改；该目录不会出现在 git status 里，确认不再需要后可删除）\n", backupDir)
		return
	}
	fmt.Fprintf(out, "ℹ️  升级前的工作区备份在 %s（含未提交的修改；模块自带的 .gitignore 随备份保留，目录内容是否被 git 忽略以它为准；不要提交这个目录，确认不再需要后可删除）\n", backupDir)
}

// dirtyRefusal 有本地修改而未加旗标时的拒绝报文：改动清单 + 上游差异概要 + 按
// git 状态的出路。
func dirtyRefusal(name, moduleRoot, targetModuleRoot string, dirty DirtyReport, targetRoot string) string {
	var msg strings.Builder
	fmt.Fprintf(&msg, "模块 %s 有本地修改，拒绝升级（修改权归你——自动放弃须显式 --force）:\n", name)
	writeList(&msg, "已改", dirty.Changed)
	writeList(&msg, "新增", dirty.Extra)
	writeList(&msg, "删除", dirty.Removed)
	if installed, err := addmod.TreeHashes(moduleRoot); err == nil {
		if target, err := addmod.TreeHashes(targetModuleRoot); err == nil {
			added, removed, changed := diffFiles(installed, target)
			if len(added)+len(removed)+len(changed) > 0 {
				fmt.Fprintf(&msg, "上游变更（%s → 目标版）: +%d 改 %d 删 %d\n", name, len(added), len(changed), len(removed))
			}
		}
	}
	msg.WriteString(escapeAdvice(targetRoot, filepath.Join("modules", name)))
	return msg.String()
}

// changeReport 变更报告文本：破坏性段必列，非破坏性段有内容才列
// （拒绝报文两段齐全——使用者能完整对照新版改了什么再决定出路）。
func changeReport(breaking, nonBreaking []string) string {
	var msg strings.Builder
	writeChangeSection(&msg, "破坏性", breaking)
	if len(nonBreaking) > 0 {
		writeChangeSection(&msg, "非破坏性变更", nonBreaking)
	}
	return msg.String()
}

// writeChangeSection 输出一段变更清单（标题行 + 缩进条目行）。
func writeChangeSection(w io.Writer, title string, items []string) {
	fmt.Fprintf(w, "%s:\n", title)
	for _, item := range items {
		fmt.Fprintf(w, "  - %s\n", item)
	}
}

// writeList 列表行（空清单零行）。
func writeList(msg *strings.Builder, label string, items []string) {
	for _, f := range items {
		fmt.Fprintf(msg, "  %s: %s\n", label, f)
	}
}

// escapeAdvice 按 git 状态给可照抄的出路序列。--merge 逐文件三方合并，已提交与
// 未提交的本地修改同样适用；它的基准（装时内容）取自项目的 git 历史或市场源的
// 已装版本，不是 git 仓时用不了。
func escapeAdvice(targetRoot, modulePath string) string {
	inside, uncommitted := gitState(targetRoot, modulePath)
	const merge = "  - mooth upgrade-module <name> --merge（逐文件三方合并，保留本地修改；冲突标记留在工作区，用你自己的 git 解决）\n"
	var b strings.Builder
	b.WriteString("出路:\n")
	switch {
	case !inside:
		b.WriteString("  - revert 本地修改后重跑升级\n  - mooth upgrade-module <name> --force 显式放弃修改\n  - 手动对照上游差异重放你的修改\n")
		b.WriteString("  - 要用 --merge：需要 git 仓\n")
	case uncommitted:
		b.WriteString(merge)
		b.WriteString("  - mooth upgrade-module <name> --force 显式放弃修改\n  - revert 本地修改后重跑升级\n")
	default:
		b.WriteString(merge)
		fmt.Fprintf(&b, "  - mooth upgrade-module <name> --force 后 git cherry-pick 你的修改提交（修改在 git 历史不丢）\n  - 手动对照上游差异重放\n  - 源文件在 %s\n", modulePath)
	}
	return b.String()
}

// dryRunChangelog 预演的标题素材与途经各版的变更记录：已装为格式 3 的发布版
// （非 HEAD、非 local、非 legacy）时途经版取市场源版本列表里严格晚于已装版的
// 正式版，追加目标版（已在列不重复）；否则途经版为空——标题行不带括注，仅列
// 目标版。远端形态复用版本发现已取的版本列表；本地 git 源历史完整，直接读它
// 的版本列表。
func dryRunChangelog(name string, b *addmod.Baseline, inst modver.Installed, res addmod.Resolved, source, remote string, tags []string, targetModuleRoot string) (reportHeader, []modver.Release) {
	from := modver.Display(inst)
	if b.Format < addmod.BaselineSnapshotFormat {
		from = "旧格式基线（" + b.Version + "）"
	}
	var via []string
	if b.Format >= addmod.BaselineSnapshotFormat && !modver.IsHead(inst) {
		if res.Local {
			if localTags, err := modver.Tags(source, name); err == nil {
				tags = localTags
			}
		}
		via = modver.Since(tags, b.Version)
		if res.Version != "" && !slices.Contains(via, res.Version) {
			via = append(via, res.Version)
		}
	}
	viaForRead := via
	if len(viaForRead) == 0 {
		viaForRead = []string{res.Version}
	}
	cs := changelogSource{}
	if res.Local {
		cs.localDir = source
	} else {
		cs.remote = remote
	}
	// 目标展示形态与 From 同源：HEAD 目标（ref 非 tag）带 +head 后缀
	to := modver.Display(modver.Installed{Name: name, Version: res.Version, Ref: res.Ref})
	return reportHeader{Name: name, From: from, To: to, Via: via, Head: modver.IsHead(modver.Installed{Name: name, Version: res.Version, Ref: res.Ref})}, cs.releases(name, viaForRead, res.Version, targetModuleRoot)
}

// dryRunReport 预演摘要（零写盘）：标题行 + 途经各版的变更记录 + 文件变更 +
// 配置段提示 + 脏树提示。
func dryRunReport(out io.Writer, hdr reportHeader, releases []modver.Release, moduleRoot, targetModuleRoot string, targetHashes map[string]string, configPath string, dirty DirtyReport) {
	installed, err := addmod.TreeHashes(moduleRoot)
	if err != nil {
		fmt.Fprintf(out, "🔍 预演失败: 读已装树出错 %v\n", err)
		return
	}
	fmt.Fprintln(out, hdr.line())
	if len(hdr.Via) == 0 {
		if hdr.Head {
			fmt.Fprintln(out, "（目标为主干当前内容，无途经版本）")
		} else {
			fmt.Fprintln(out, "（途经版本无法确定，仅列目标版）")
		}
	}
	// 变更记录块：按途经版逐个渲染；某版取不到变更记录时占位「（无变更记录）」，
	// 不让它从输出里消失（数据层 skip 语义不变，占位只在渲染层补）
	display := hdr.Via
	if len(display) > maxChangelogReleases {
		display = display[len(display)-maxChangelogReleases:]
	}
	if len(display) == 0 {
		for _, r := range releases {
			display = append(display, r.Version)
		}
	}
	if len(display) > 0 {
		fmt.Fprintln(out, "变更记录:")
		for _, v := range display {
			idx := slices.IndexFunc(releases, func(r modver.Release) bool { return r.Version == v })
			if idx < 0 {
				fmt.Fprintf(out, "  %s\n    （无变更记录）\n", v)
				continue
			}
			for _, line := range strings.Split(strings.TrimRight(modver.RenderRelease(releases[idx]), "\n"), "\n") {
				fmt.Fprintf(out, "  %s\n", line)
			}
		}
	}
	added, removed, changed := diffFiles(installed, targetHashes)
	fmt.Fprintf(out, "文件变更（%d 个: 增 %d / 改 %d / 删 %d）:\n",
		len(added)+len(changed)+len(removed), len(added), len(changed), len(removed))
	for _, f := range changed {
		fmt.Fprintf(out, "  改: %s\n", f)
	}
	for _, f := range added {
		fmt.Fprintf(out, "  增: %s\n", f)
	}
	for _, f := range removed {
		fmt.Fprintf(out, "  删: %s\n", f)
	}
	if section, ok := CaptureSection(hdr.Name, configPath); ok {
		vals := ParseUserValues(section)
		if len(vals) > 0 {
			keys := make([]string, 0, len(vals))
			for k := range vals {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			fmt.Fprintf(out, "  配置用户值将尝试保留: %s\n", strings.Join(keys, "、"))
		}
		var newKeys []string
		for _, k := range addmod.DefaultSectionKeys() {
			if _, set := vals[k]; !set {
				newKeys = append(newKeys, k)
			}
		}
		if len(newKeys) > 0 {
			fmt.Fprintf(out, "  配置段新增键（将落缺省值）: %s\n", strings.Join(newKeys, "、"))
		}
	} else {
		if keys := addmod.DefaultSectionKeys(); len(keys) > 0 {
			fmt.Fprintf(out, "  配置段新增键（将落缺省值）: %s\n", strings.Join(keys, "、"))
		}
	}
	if !dirty.Clean() {
		fmt.Fprintf(out, "⚠️  当前树有本地修改（%d 项），不加旗标时实际升级会被拒绝:\n", len(dirty.Changed)+len(dirty.Extra)+len(dirty.Removed))
		fmt.Fprintln(out, "  加 --merge：本地修改逐文件三方合并回新版，合并干净的保留；有冲突的把冲突标记留在工作区，命令以非零退出码结束并列出这些文件")
		fmt.Fprintln(out, "        （合并的基准是装时内容，从 git 历史里找，取不到时从市场源的已装版本取；都取不到的文件不合并，命令同样以非零退出码结束并列出这些文件）")
		fmt.Fprintln(out, "  加 --force：放弃以上修改后升级")
	}
}

// sameFileSet 两哈希清单全等。
func sameFileSet(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// diffFiles 哈希清单差异：目标相对已装的增/删/改。
func diffFiles(installed, target map[string]string) (added, removed, changed []string) {
	for f := range target {
		if _, ok := installed[f]; !ok {
			added = append(added, f)
		} else if installed[f] != target[f] {
			changed = append(changed, f)
		}
	}
	for f := range installed {
		if _, ok := target[f]; !ok {
			removed = append(removed, f)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	sort.Strings(changed)
	return
}

// appendSectionText 把原文段追加回配置文件（升级失败恢复——内容保真，
// 段位置移至文件尾，TOML 语义等价）。
func appendSectionText(configPath, section string) error {
	f, err := os.OpenFile(configPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开配置文件失败: %w", err)
	}
	defer func() { _ = f.Close() }()
	text := section
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if _, err := f.WriteString("\n" + text); err != nil {
		return fmt.Errorf("写配置文件失败: %w", err)
	}
	return nil
}

// gitState 目标仓 git 状态探测（脏树出路序列用）：inside=是否 git 仓；
// uncommitted=模块路径是否有未提交修改（已提交修改在 git 历史不丢）。
func gitState(repoRoot, modulePath string) (inside, uncommitted bool) {
	if err := exec.Command("git", "-C", repoRoot, "rev-parse", "--is-inside-work-tree").Run(); err != nil {
		return false, false
	}
	out, err := exec.Command("git", "-C", repoRoot, "status", "--porcelain", "--", modulePath).CombinedOutput()
	if err != nil {
		return true, false
	}
	return true, strings.TrimSpace(string(out)) != ""
}
