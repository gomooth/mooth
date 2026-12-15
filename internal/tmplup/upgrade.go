package tmplup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/gomooth/mooth/internal/preflight"
)

// Options 模板升级选项。
type Options struct {
	Source         string   // 上游源（本地路径或 git URL；缺省官方模板仓）
	Tag            string   // target tag（缺省=标准流程取最新 tag；自举取 HEAD）
	Branch         string   // 显式分支 target（自举基线标注）
	ReceiveModule  []string // 自举跳过的新模板模块显式接收
	DryRun         bool     // 全量计算+报告+零写盘
	Yes            bool     // 首跑自举的显式确认（无 --yes 时自举仅报告不写盘）
	Force          bool     // 判脏文件（本地与上游都改过）显式覆盖为上游版
	Merge          bool     // 判脏文件（本地与上游都改过）走 git 三方合并（冲突留标记）
	AllowDowngrade bool     // 目标提交低于已装基线时仍然升级（缺省拒绝）
	Out            io.Writer
	Verify         func() error // 编译自检钩子（cmd 层注入；nil 跳过）
}

// DefaultSource 官方模板仓。
const DefaultSource = "https://github.com/gomooth/quick-server-template.git"

// Upgrade 模板升级总编排：标准流程（origin 有 base）与自举流程（origin
// 缺位，全量对拍后立基线）。
func Upgrade(repoRoot string, opts Options) error {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Source == "" {
		opts.Source = DefaultSource
	}

	// 入口闸：模块名（改名支持未实现，判等地基是 import 前缀一致性）
	name, err := ReadModuleName(repoRoot)
	if err != nil {
		return err
	}
	if name != "server-api" {
		return fmt.Errorf("目标仓模块名为 %q（非 server-api）：模块改名暂不支持，请保留模板模块名（升级通道的三方判等以 import 前缀一致为前提）", name)
	}

	origin, found, err := ReadOrigin(repoRoot)
	if err != nil {
		return err
	}
	if !found {
		return bootstrapUpgrade(repoRoot, opts)
	}
	return standardUpgrade(repoRoot, opts, origin)
}

// resolveTarget 解析 target 检出目录与 origin 推进值。
type targetRef struct {
	dir     string
	sha     string
	ref     string // tag 名或 branch=<名>
	cleanup func()
}

// resolveTargetByTag 按 tag 解析（标准流程）。缺省取最新 tag；显式 tag
// 先确认上游有它（没有时点名报错，早于克隆）。
func resolveTargetByTag(source, tag string) (*targetRef, error) {
	if tag == "" {
		t, _, err := LatestTag(source)
		if err != nil {
			return nil, err
		}
		tag = t
	} else if _, err := tagSha(source, tag); err != nil {
		return nil, err
	}
	return cloneTarget(source, tag)
}

// tagSha 查 tag 指向的提交 sha（注释 tag 取解引用后的提交，不取 tag 对象）。
func tagSha(source, tag string) (string, error) {
	tags, err := remoteTags(source)
	if err != nil {
		return "", err
	}
	t, ok := tags[tag]
	if !ok {
		return "", fmt.Errorf("上游无 tag %s", tag)
	}
	return t.commit(), nil
}

// resolveTargetByHead 按分支 HEAD 解析（自举流程）。branch 为空走默认
// 分支 HEAD；非空时解析 refs/heads/<branch> 并按分支克隆。sha 取**实际
// 检出树**的 rev-parse 值（ls-remote 与 clone 两步间上游可能移动——
// 记录值与树内容必须同源，防假基线）。
func resolveTargetByHead(source, branch string) (*targetRef, error) {
	if branch == "" {
		_, err := LatestHead(source)
		if err != nil {
			return nil, err
		}
		dir, cleanup, err := ResolveUpstream(source, "")
		if err != nil {
			return nil, err
		}
		sha, err := treeHead(dir)
		if err != nil {
			cleanup()
			return nil, err
		}
		return &targetRef{dir, sha, "branch=main", cleanup}, nil
	}
	_, err := branchHead(source, branch)
	if err != nil {
		return nil, err
	}
	dir, cleanup, err := cloneBranch(source, branch)
	if err != nil {
		return nil, err
	}
	sha, err := treeHead(dir)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &targetRef{dir, sha, "branch=" + branch, cleanup}, nil
}

// treeHead 检出树的真实 HEAD sha（本地源为源仓 HEAD；克隆为检出 HEAD）。
func treeHead(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("取检出树 HEAD 失败: %w\n%s", err, out)
	}
	return strings.TrimSpace(out), nil
}

// warnLocalSourceDirty 本地源含未提交变更时提示（target=源仓工作树
// 实况——未提交变更会随之送达）。
func warnLocalSourceDirty(w io.Writer, source, dir string) {
	out, err := runGit(dir, "status", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return
	}
	fmt.Fprintf(w, "⚠️ 本地源含未提交变更（target 为源仓工作树实况，未提交内容将随之送达）\n")
}

// cloneTarget 按 tag 克隆检出。sha 取检出树的 HEAD（tag 指向的提交）：基线
// 记录必须与送达的树同源，不取 ls-remote 的值——两次调用之间上游可能移动
// tag，注释 tag 在 ls-remote 原行里的也是 tag 对象而非提交。
func cloneTarget(source, tag string) (*targetRef, error) {
	dir, cleanup, err := ResolveUpstream(source, tag)
	if err != nil {
		return nil, err
	}
	sha, err := treeHead(dir)
	if err != nil {
		cleanup()
		return nil, err
	}
	return &targetRef{dir, sha, tag, cleanup}, nil
}

// standardUpgrade 标准流程：三方八象限合并。
func standardUpgrade(repoRoot string, opts Options, origin Origin) error {
	if opts.Branch != "" {
		return fmt.Errorf("--branch 仅适用于首跑基线（无 .mooth/origin 时）；标准升级以 tag 为 target，请用 --tag")
	}
	tgt, err := resolveTargetByTag(opts.Source, opts.Tag)
	if err != nil {
		return err
	}
	defer tgt.cleanup()

	baseDir, baseSHA, baseCleanup, err := resolveBase(opts.Out, opts.Source, origin)
	if err != nil {
		return err
	}
	defer baseCleanup()

	// 降级闸：目标提交早于已装基线时拒绝。先于一切写盘——备份、合并、
	// 预演报告都还没发生。返回值记录本次是否真降级，成功文案据此区分。
	downgraded, err := refuseDowngrade(baseDir, baseSHA, origin.Ref, tgt, opts.AllowDowngrade)
	if err != nil {
		return err
	}

	return executeUpgrade(repoRoot, opts, baseDir, tgt, false, downgraded)
}

// resolveBase 取装时基线树（三方合并的 base），返回检出目录与基线提交——
// 取检出树的 HEAD：记录的 sha 多数时候就是提交，旧版本 mooth 对注释 tag
// 记下的是 tag 对象的 sha，检出后 HEAD 同样落在它指向的提交上。
//
// 一次完整克隆服务两次检出：先按记录的 sha 检出，不可达时改按记录的 tag
// 检出（refs/tags/<ref> 全称——上游有同名分支与 tag 时不受 git 消歧规则
// 影响）：tag 被删掉重建后旧 tag 对象取不到了，tag 名指向的仍是装时的提交。
// 记录的是分支时不这样取（分支头会移动，取回的不是装时的树）；tag 也不在
// 时无从解析，sha 与 tag 两次失败的错误一并报出。
func resolveBase(w io.Writer, source string, origin Origin) (dir, sha string, cleanup func(), err error) {
	dir, cleanup, err = cloneBaseTree(source)
	if err != nil {
		return "", "", nil, err
	}
	if err = checkoutTree(dir, origin.SHA); err != nil {
		unreachable := fmt.Errorf("取装时基线树失败（origin %s——多为上游历史被改写致旧提交不可达；可用 --source 指向仍含该提交的本地仓逃生）: %w", origin.Ref, err)
		if strings.HasPrefix(origin.Ref, "branch=") {
			cleanup()
			return "", "", nil, unreachable
		}
		if ferr := checkoutTree(dir, "refs/tags/"+origin.Ref); ferr != nil {
			cleanup()
			return "", "", nil, errors.Join(unreachable,
				fmt.Errorf("按记录的 tag %s 取装时基线失败: %w", origin.Ref, ferr))
		}
		fmt.Fprintf(w, "⚠️ 基线记录的 %s 在上游不可达，已改按 tag %s 取装时基线（该 tag 若被重新打过，对拍可能有偏差，请核对报告）\n", origin.SHA, origin.Ref)
	}
	if sha, err = treeHead(dir); err != nil {
		cleanup()
		return "", "", nil, err
	}
	return dir, sha, cleanup, nil
}

// cloneBaseTree 为取装时基线克隆上游完整历史（本地源也克隆到临时目录——
// 检出基线提交不得动源仓的 HEAD）。一次克隆，sha 与 tag 两次检出共用。
func cloneBaseTree(source string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mooth-upstream-*")
	if err != nil {
		return "", nil, err
	}
	if out, err := runGitNoC("clone", "-q", source, dir); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("克隆上游失败: %w\n%s", err, out)
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

// checkoutTree 检出 ref（失败带原始输出，指明目标不可达）。
func checkoutTree(dir, ref string) error {
	if out, err := runGit(dir, "checkout", "-q", ref); err != nil {
		return fmt.Errorf("检出 %s 失败（上游不含该提交）: %w\n%s", ref, err, out)
	}
	return nil
}

// refuseDowngrade 降级闸：目标提交是已装基线的祖先时返回错误，allow 为真
// 时放行并返回 downgraded=true。上游删掉了较高的 tag、--tag 指向了旧版本，
// 或基线立在上游分支 HEAD（mooth init --branch）而其已高于最新 tag 时，
// 解析到的目标早于基线，缺省升级（取最新 tag）会被判为降级。
//
// 先后用 git merge-base --is-ancestor 两个方向各比一次，目标早于基线、且
// 基线不早于目标才算降级。两个方向都为真是同一个提交（同一条命令对相同
// 的两个提交也返回真）——重复升级到同一版本不算降级；两个方向都为假是
// 上游历史分叉，目标并不在基线之前，同样放行。
//
// gitDir 须同时含有这两个提交的历史，取基线树的克隆（完整克隆；按 tag
// 检出的目标树可能是浅克隆，没有可比的历史）。baseSHA 是基线提交，baseRef
// 是它的标注（报错时点名已装的版本）。
func refuseDowngrade(gitDir, baseSHA, baseRef string, tgt *targetRef, allow bool) (downgraded bool, err error) {
	targetOlder, err := isAncestor(gitDir, tgt.sha, baseSHA)
	if err != nil {
		return false, err
	}
	if !targetOlder {
		return false, nil
	}
	baseOlder, err := isAncestor(gitDir, baseSHA, tgt.sha)
	if err != nil {
		return false, err
	}
	if baseOlder {
		return false, nil // 同一提交
	}
	if allow {
		return true, nil
	}
	return true, fmt.Errorf("目标提交低于已装基线（目标 %s 早于已装的 %s），升级不做降级：核对 --tag 是否指向了旧版本、上游是否删掉了较高的 tag，或基线是否立在上游分支 HEAD（mooth init --branch）而其已高于最新 tag；确实要回到旧版本请加 --allow-downgrade", tgt.ref, baseRef)
}

// isAncestor ancestor 是否为 descendant 的祖先（git merge-base
// --is-ancestor；两者是同一个提交时也为真）。退出码 0 为是、1 为否；其余
// 退出码多因提交不在这份历史里，先后无从比起，报错。
func isAncestor(gitDir, ancestor, descendant string) (bool, error) {
	out, err := runGit(gitDir, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("比较目标提交与已装基线的先后失败: %w\n%s（无法确认目标是否早于已装基线；确认要继续可加 --allow-downgrade 跳过这项检查）", err, out)
}

// bootstrapUpgrade 自举流程：base 缺位，全量对拍后立基线。
func bootstrapUpgrade(repoRoot string, opts Options) error {
	var tgt *targetRef
	var err error
	if opts.Tag != "" {
		tgt, err = resolveTargetByTag(opts.Source, opts.Tag)
	} else {
		tgt, err = resolveTargetByHead(opts.Source, opts.Branch)
	}
	if err != nil {
		return err
	}
	defer tgt.cleanup()
	warnLocalSourceDirty(opts.Out, opts.Source, tgt.dir)
	return executeUpgrade(repoRoot, opts, "", tgt, true, false)
}

// executeUpgrade 流程主体（自举与标准共用，差异经 bootstrap 旗标传递）。
// downgraded 为真表示本次是 --allow-downgrade 放行的真降级（成功文案据此
// 区分「基线推进」与「基线更新」）。
func executeUpgrade(repoRoot string, opts Options, baseDir string, tgt *targetRef, bootstrap, downgraded bool) error {
	w := opts.Out

	// layout 闸：target 结构版本高于本 mooth 支持 → 硬报错重装指路
	// （自举与标准流程都必须拦——旧 mooth 不懂新结构）
	if warn, err := preflight.EnsureLayoutCompatible(tgt.dir); err != nil {
		return err
	} else if warn != "" {
		fmt.Fprintf(w, "⚠️ %s\n", warn)
	}

	// 工作树干净闸（执行与预演同一口径，先于读树——升级做了删除传播之后
	// 未提交就重跑时，被删文件已不在磁盘上却仍在 git 索引里，读树会直接
	// 报错）：备份恢复链对未提交改动语义含混（--merge 的文件级三方合并
	// 处理的是已提交修改，未提交一律先 commit）
	if dirty, err := worktreeDirty(repoRoot); err == nil && dirty {
		return errors.New(dirtyWorktreeHint(bootstrap))
	}

	ours, err := LoadTree(repoRoot)
	if err != nil {
		return err
	}
	base := map[string]string{}
	if !bootstrap {
		base, err = LoadTree(baseDir)
		if err != nil {
			return err
		}
	}
	target, err := LoadTree(tgt.dir)
	if err != nil {
		return err
	}

	cls := Classify(base, ours, target, ClassifyOptions{Bootstrap: bootstrap})

	// 所有权改写：项目权威路径只认使用者现状（保留本地/跳过不复活），先于
	// 一切闸与出路——显式接收、判脏收集、判脏出路都在改写后的决策上运作
	applyOwnership(&cls, base, ours, target)

	// 显式接收：自举跳过的新模板模块 / 标准流程使用者已删的模块，经
	// --receive-module 翻转为接收（死锁出路——自举跳过的模块二次升级
	// 恒入不复活分支，不显式动作永远收不到）
	if len(opts.ReceiveModule) > 0 {
		want := map[string]bool{}
		for _, m := range opts.ReceiveModule {
			want[m] = true
		}
		for i, d := range cls.Decisions {
			if d.Action == ActSkip && want[moduleNameOfPath(d.Path)] {
				cls.Decisions[i].Action = ActReceive
			}
		}
	}

	// 自举确认闸：共有差异是「未拒绝全接收」（含你提交过的本地修改——
	// base 缺位区分不了改动来源），无 --yes 时仅报告不写盘
	if bootstrap && !opts.DryRun && !opts.Yes {
		// 追加友好文件（.gitignore）首跑恒保留本地版（上游增量另行对照并入，
		// 见 autoMergeAppendFriendly 的 noBase 分支）——不进「将接收」清单与
		// 计数，单独列明去向。Q8（本地没有的上游新增）不在此列：那是真接收。
		var receives, appendKeeps []string
		for _, d := range cls.Decisions {
			if d.Action != ActReceive {
				continue
			}
			if OwnershipOf(d.Path) == OwnAppend && d.Q == Q6 {
				appendKeeps = append(appendKeeps, d.Path)
				continue
			}
			receives = append(receives, d.Path)
		}
		fmt.Fprintf(w, "首跑对拍：接收 %d 个与上游不同的文件、保留 %d 个你独有的文件；新模板模块 %d 个默认跳过。\n",
			len(receives), countAction(cls, ActKeep), len(cls.NewTemplateModules))
		for _, p := range receives {
			fmt.Fprintf(w, "  将接收: %s\n", p)
		}
		if len(appendKeeps) > 0 {
			fmt.Fprintf(w, "  追加友好保留: %s（本地版保留，上游增量请对照上游同名文件手工并入）\n", strings.Join(appendKeeps, ", "))
		}
		fmt.Fprintln(w, "确认接收请加 --yes（预演可 --dry-run；执行后可用 git 恢复）")
		return nil
	}

	// 判脏收集（预演与执行共享——预演报告同样列明闸下文件）。判脏只含
	// 本地与上游都改过的文件；仅本地改过而上游未改的文件（KeptLocal）
	// 已是保留动作，--force 与 --merge 都不触碰。
	var dirtyFiles []string
	for _, d := range cls.Decisions {
		if d.Action == ActDirty {
			dirtyFiles = append(dirtyFiles, d.Path)
		}
	}
	// 闸行按所有权口径计数：追加友好文件（.gitignore）随后走自动三方合并
	// ——合净与无基线保留都不再是判脏，冲突的留在报告判脏清单与追加友好
	// 段各归其位——不进闸行清单与计数，终端闸行与报告判脏数才是同一本账
	gateDirty := make([]string, 0, len(dirtyFiles))
	for _, f := range dirtyFiles {
		if OwnershipOf(f) != OwnAppend {
			gateDirty = append(gateDirty, f)
		}
	}
	if len(gateDirty) > 0 {
		fmt.Fprintf(w, "⚠️ 判脏 %d 文件（本地与上游都改过，处置见出路）\n", len(gateDirty))
		for _, f := range gateDirty {
			fmt.Fprintf(w, "  %s\n", f)
		}
	}

	// 判脏出路：--force 显式覆盖；--merge 文件级三方合并（后置处理）；
	// 默认跳过（保留使用者改动）
	if len(dirtyFiles) > 0 && opts.Force {
		for i, d := range cls.Decisions {
			if d.Action == ActDirty {
				cls.Decisions[i].Action = ActReceive
			}
		}
	} else if len(dirtyFiles) > 0 && !opts.Merge && !opts.DryRun {
		for i, d := range cls.Decisions {
			// 追加友好文件（.gitignore）不在此翻转：留在 ActDirty 走备份后的
			// 自动三方合并（autoMergeAppendFriendly）；--force 仍照旧覆盖
			if d.Action == ActDirty && OwnershipOf(d.Path) != OwnAppend {
				cls.Decisions[i].Action = ActKeep
			}
		}
		fmt.Fprintf(w, "出路：--merge 文件级三方合并（冲突留标记自行解决）/ --force 这些文件改用上游版（放弃其本地修改）/ 保持现状跳过（已保留本地修改）\n")
	}

	if opts.DryRun {
		// 追加友好文件（.gitignore）自动三方合并的预演：merge-file -p 试算、
		// 零写盘，判脏数与执行形态同口径（合净的不计判脏）
		appendMerged, appendConflict, appendNoBase := autoMergeAppendFriendly(repoRoot, baseDir, tgt.dir, &cls, true, !bootstrap)
		dirtyFiles = dropAppendResolved(dirtyFiles, appendMerged, appendNoBase)
		changelogBrief, changelogFull := changelogReport(baseDir, tgt.dir, true, tgt.ref)
		rc := reportContext{bootstrap: bootstrap, dryRun: true, dirty: dirtyFiles,
			appendMerged: appendMerged, appendConflict: appendConflict, appendNoBase: appendNoBase,
			changelogBrief: changelogBrief, changelogFull: changelogFull,
			ref: tgt.ref, projectStale: cls.ProjectOwnedStale,
			staleDiff: lineDiffOf(baseDir, tgt.dir, cls.ProjectOwnedStale),
			// 预演零写盘：副本目录留空，报告指向上游 ref 的同名文件
			upstreamCopyDir: "",
			changelogHint:   changelogHintFor(repoRoot, baseDir)}
		if opts.Merge {
			// 预演试算合并冲突：git merge-file -p 把合并结果打到 stdout
			// 不落盘，冲突清单与执行形态同一来源（预演零写盘不破）
			rc.merging = true
			rc.conflicts, rc.degrades = mergeDecisions(repoRoot, baseDir, tgt.dir, &cls, true)
		}
		res, err := Apply(repoRoot, tgt.dir, cls, ApplyOptions{DryRun: true})
		if err != nil {
			return err
		}
		// 预演零写盘：报告只打到终端，不落盘
		writeReport(w, cls, res, rc)
		fmt.Fprintln(w, "（预演完成，未写盘）")
		return nil
	}

	// 备份：受影响文件（上游真实变更）+ 判脏文件（--merge/--force 下都会
	// 被写盘）+ 结构化特例。上游未改的文件不会被写盘，不入备份。
	// 备份集在判脏出路翻转之前统一计算——merge 路径的文件不在「翻转后的
	// 接收集」里，漏备会在恢复链中被误删。使用者的配置文件不入备份（含
	// 密钥，不落副本）：回放追加的配置段靠截回原长度撤销。
	backupPaths := map[string]bool{"go.mod": true, "go.sum": true, "modules/modules.go": true}
	for _, d := range cls.Decisions {
		switch d.Action {
		case ActReceive, ActDelete, ActDirty:
			backupPaths[d.Path] = true
		}
	}
	backupDir, err := BackupTree(repoRoot, mapKeysSorted(backupPaths))
	if err != nil {
		return err
	}

	// 追加友好文件（.gitignore）的自动三方合并：排在备份之后（备份留的是
	// 合并前内容）、--merge 的判脏合并之前。合净的翻 ActMerged（Apply 不再
	// 覆盖、不再计判脏）；冲突未合净的保持 ActDirty 交原有判脏出路——默认
	// 模式保留本地版（同其它判脏文件），--merge 由 mergeDecisions 留冲突
	// 标记，--force 已在前面翻成接收覆盖。
	appendMerged, appendConflict, appendNoBase := autoMergeAppendFriendly(repoRoot, baseDir, tgt.dir, &cls, false, !bootstrap)
	// 冲突未合净的：mergeFile 执行形态已把冲突标记写进本地文件，从备份树
	// 拷回合并前的本地内容——默认模式下「保留本地」保的是真本地版；--merge
	// 的留标记由 mergeDecisions 在干净本地版上重做
	for _, p := range appendConflict {
		src := filepath.Join(backupDir, backupTreeDir, filepath.FromSlash(p))
		if err := copyFile(src, filepath.Join(repoRoot, filepath.FromSlash(p))); err != nil {
			return fmt.Errorf("追加友好文件 %s 合并冲突，拷回本地版失败: %w（备份在 %s）", p, err, backupDir)
		}
	}
	if !opts.Merge {
		for i := range cls.Decisions {
			if d := &cls.Decisions[i]; d.Action == ActDirty && OwnershipOf(d.Path) == OwnAppend {
				d.Action = ActKeep // 冲突未合净：与其它判脏文件同出路（保留本地版）
			}
		}
	}
	dirtyFiles = dropAppendResolved(dirtyFiles, appendMerged, appendNoBase)

	// --merge：判脏文件 git 三方合并就地写盘（用户行与上游行并存，冲突
	// 留标记）；决策翻为 ActMerged——Apply 不再覆盖合并结果。
	// 无 base 的撞名文件（本地与上游都新增、没有共同祖先基线）合并不了，
	// 降级为跳过+报告（不中断整批）。
	changelogBrief, changelogFull := changelogReport(baseDir, tgt.dir, false, tgt.ref)
	rc := reportContext{bootstrap: bootstrap, dirty: dirtyFiles,
		appendMerged: appendMerged, appendConflict: appendConflict, appendNoBase: appendNoBase,
		changelogBrief: changelogBrief, changelogFull: changelogFull,
		ref: tgt.ref, projectStale: cls.ProjectOwnedStale,
		staleDiff:     lineDiffOf(baseDir, tgt.dir, cls.ProjectOwnedStale),
		changelogHint: changelogHintFor(repoRoot, baseDir)}
	if opts.Merge {
		rc.merging = true
		rc.conflicts, rc.degrades = mergeDecisions(repoRoot, baseDir, tgt.dir, &cls, false)
		if len(rc.degrades) > 0 {
			fmt.Fprintf(w, "⚠️ 合并降级 %d 文件:\n", len(rc.degrades))
			for _, e := range rc.degrades {
				fmt.Fprintf(w, "  %s\n", e)
			}
		}
	}

	var res ApplyResult
	var appends []ConfigAppend // 配置回放的追加记录——恢复时据此截回

	// restore 升级中途失败后的恢复：树回到升级前形态后返回「<阶段>失败已
	// 恢复升级前状态」加上原因；恢复受阻时，原因、恢复错误与备份目录位置
	// 一并报出（备份目录保留，供手工核对）。
	restore := func(stage string, cause error) error {
		if err := RestoreTree(repoRoot, backupDir, res.Received, appends); err != nil {
			return fmt.Errorf("%s失败（%w）且恢复失败（%v）——备份在 %s，请手工核对", stage, cause, err, backupDir)
		}
		noteBackupDir(w, backupDir)
		return fmt.Errorf("%s失败已恢复升级前状态: %w", stage, cause)
	}

	res, err = Apply(repoRoot, tgt.dir, cls, ApplyOptions{})
	if err != nil {
		return restore("应用上游变更", err)
	}

	appends, err = ReplayConfigValues(repoRoot, tgt.dir)
	if err != nil {
		return restore("回放配置段", err)
	}

	// tidy：非致命（编译自检兜底）
	if out, err := runCmd(repoRoot, "go", "mod", "tidy"); err != nil {
		fmt.Fprintf(w, "⚠️ go mod tidy 失败（可稍后手动执行）: %v\n%s", err, out)
	}

	// 编译自检：失败恢复升级前形态。有文件留了冲突标记时跳过——这样的树
	// 编译必败，而自检失败会回滚整个升级（冲突要留给使用者解决，基线
	// 照常推进）。
	if rc.hasConflictMarkers() {
		fmt.Fprintln(w, "⚠️ 存在合并冲突，未做编译自检——解决冲突后请自行运行 go build ./... 与 go vet ./...")
	} else if opts.Verify != nil {
		if err := opts.Verify(); err != nil {
			return restore("编译自检", err)
		}
	}

	// 上游副本：项目权威且上游本版改过的文件，把上游版落到 .mooth/upgrade/
	// upstream/<ts>/ 供对照（报告点名路径）。排在报告之前——报告要点名一个
	// 已经存在的路径；写入失败不阻断升级（报告还有行数差对照），副本目录
	// 留空、报告改指上游 ref 的同名文件
	if copyDir, err := writeUpstreamCopies(repoRoot, tgt.dir, cls.ProjectOwnedStale); err != nil {
		fmt.Fprintf(w, "⚠️ 上游副本写入失败: %v（报告仍可用行数差对照）\n", err)
	} else {
		rc.upstreamCopyDir = copyDir
	}

	// 报告先于写基线记录打印：写记录失败时，冲突清单与统计已在终端与落盘
	// 报告里——带冲突标记的文件已在盘上，使用者必须能看到清单
	writeReport(w, cls, res, rc)
	writeReportFile(repoRoot, cls, res, rc)
	if err := WriteOrigin(repoRoot, Origin{SHA: tgt.sha, Ref: tgt.ref}); err != nil {
		noteBackupDir(w, backupDir)
		return fmt.Errorf("升级完成但写基线记录失败: %w（下次升级将走自举对拍）", err)
	}
	// 成功收尾顺带迁移旧布局落点（写者收尾删旧——本次升级就是迁移通道）
	if err := migrateLegacyLayout(repoRoot, w); err != nil {
		return fmt.Errorf("升级完成但迁移旧布局文件失败: %w（可重跑 upgrade-template 完成迁移）", err)
	}
	// 成功清理备份目录（失败路径保留作恢复证据，并提示位置；残留不阻断
	// 下次升级——工作树闸对该目录豁免）
	os.RemoveAll(backupDir)
	if len(rc.conflicts) > 0 {
		return errMergeConflicts(rc.conflicts, tgt.ref)
	}
	if downgraded {
		fmt.Fprintf(w, "✅ 模板升级完成（--allow-downgrade 降级，基线更新到 %s）\n", tgt.ref)
	} else {
		fmt.Fprintf(w, "✅ 模板升级完成（基线推进到 %s）\n", tgt.ref)
	}
	return nil
}

// migrateLegacyLayout 升级成功收尾的旧布局迁移（旧布局仓的最后一棒）：
// 装自记录已由 WriteOrigin 写入新落点并清理旧落点（不在此重复）；这里把
// 仓根旧落点的引擎归属文件迁入 .mooth/engines.toml（新落点已在则只删旧、
// 以新为准，措辞作「已归一」——删旧不是搬运），并在新布局标记 .mooth/
// layout 在场时删掉仓根旧标记 .mooth-layout——自举流程里旧标记按 Q7 保留
// 到收尾（没有 base 区分不出改动来源），标准流程里它多已随删除传播离场，
// 此处兜底；目标仍是旧布局时（旧→旧升级、--allow-downgrade 到旧布局 tag、
// 自举自旧布局源等）不删，仓库不能两处均无布局标记。迁移/归一了哪些项就
// 提示哪些项（ℹ️ 一行；无迁移项不打印——全新布局仓的成功升级零提示）。
func migrateLegacyLayout(repoRoot string, w io.Writer) error {
	var moved, merged []string
	if _, err := os.Stat(filepath.Join(repoRoot, moothpaths.LegacyEnginesFile)); err == nil {
		_, freshErr := os.Stat(filepath.Join(repoRoot, moothpaths.EnginesFile))
		if err := moothpaths.MigrateLegacy(repoRoot, moothpaths.EnginesFile, moothpaths.LegacyEnginesFile); err != nil {
			return err
		}
		if freshErr == nil {
			merged = append(merged, "engines.toml")
		} else {
			moved = append(moved, "engines.toml")
		}
	}
	// 守卫：收到新布局标记才删根旧标记——目标仍是旧布局时根标记刚被写回
	// 或保留，删掉会让仓库两处均无布局标记，版本对拍退化为「缺失」警告放行
	if _, err := os.Stat(filepath.Join(repoRoot, moothpaths.LayoutFile)); err == nil {
		if err := os.Remove(filepath.Join(repoRoot, moothpaths.LegacyLayoutFile)); err == nil {
			moved = append(moved, "layout")
		} else if !os.IsNotExist(err) {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if len(moved) > 0 {
		fmt.Fprintf(w, "ℹ️ 已迁移到 .mooth/：%s\n", strings.Join(moved, "、"))
	}
	if len(merged) > 0 {
		fmt.Fprintf(w, "ℹ️ 已归一到 .mooth/：%s（新旧并存，以新落点为准）\n", strings.Join(merged, "、"))
	}
	return nil
}

// noteBackupDir 备份目录保留下来时提示它的位置：目录自带 .gitignore，
// 不会出现在 git status 里，不提示就无从发现。
func noteBackupDir(w io.Writer, backupDir string) {
	fmt.Fprintf(w, "ℹ️  升级前的文件备份在 %s（该目录不会出现在 git status 里）\n", backupDir)
}

// dirtyWorktreeHint 工作树有未提交改动时的提示（执行与预演同一口径）。
// 首行说明闸的由来，两种流程相同；出路按流程给——标准流程下未提交的
// 多是上次升级的变更，首跑自举还没有「上次升级」，未提交的只能是使用者
// 自己的在途改动。
func dirtyWorktreeHint(bootstrap bool) string {
	hint := "工作树有未提交改动——升级前请先提交或用 git 恢复（升级会重写平台文件，未提交改动无法安全恢复；--dry-run 预演同样要求工作树无未提交改动）。\n"
	if bootstrap {
		return hint + "首跑对拍前：这些改动确认无误就先提交（git add -A && git commit）；还在修改中的用 git stash -u 暂存（未跟踪的文件也算未提交改动，不带 -u 暂存不了），对拍结束后 git stash pop 取回"
	}
	return hint + "上次升级的变更尚未提交时：确认无误就提交（git add -A && git commit）；不打算保留这些变更就恢复到升级前（git reset --hard HEAD && git clean -fd，会一并丢弃其他未提交改动）"
}

// errMergeConflicts 冲突随错误返回。清单已在报告段列出（终端与落盘报告同一
// 份），错误只保留一句结论——命令层经 errors.Is（ErrMergeConflicts）识别冲突、
// 给独立退出码，文件清单不再重复一遍。
func errMergeConflicts(conflicts []mergeConflict, ref string) error {
	return fmt.Errorf("%w: %d 个文件需要人工处理（清单见上方报告段与落盘报告；基线已推进到 %s，解决后再提交）",
		ErrMergeConflicts, len(conflicts), ref)
}

// moduleNameOfPath 决策路径的模块名（非模块路径返回空）。
func moduleNameOfPath(p string) string {
	if name, ok := moduleNameOf(p); ok {
		return name
	}
	return ""
}

// worktreeDirty 工作树是否有未提交改动。mooth 自身产物豁免（都不是
// 使用者改动，只豁免未跟踪行）：.mooth/ 整目录折叠行、装自记录新旧两落
// 点的未跟踪行（零提交写入，幂等重跑场景）、升级备份目录新旧两落点
// （上次中断升级的恢复证据——备份目录现在自带 .gitignore，git 已不再
// 列出它；豁免留给旧版本留下的无 .gitignore 的残留目录）。其余一律算脏：
// 含已跟踪 .mooth/origin 的改写（基线推进须随升级产物一并提交）与
// .mooth/ 下其他未跟踪文件（如 .mooth/layout）。
func worktreeDirty(repoRoot string) (bool, error) {
	out, err := runGit(repoRoot, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		status, pathField := splitPorcelain(line)
		if status == "??" && untrackedMoothArtifact(pathField) {
			continue
		}
		return true, nil
	}
	return false, nil
}

// untrackedMoothArtifact 未跟踪路径是否 mooth 自留产物（工作树闸的豁免
// 面）：.mooth/ 目录折叠行、装自记录新旧落点、升级备份目录新旧落点及其
// 内容。目录行以尾斜杠折叠（?? .mooth/），先去掉再比对。
func untrackedMoothArtifact(pathField string) bool {
	path := strings.TrimSuffix(pathField, "/")
	switch path {
	case moothpaths.Dir, moothpaths.OriginFile, moothpaths.LegacyOriginFile,
		moothpaths.BackupDir, moothpaths.LegacyBackupDir:
		return true
	}
	return strings.HasPrefix(path, moothpaths.BackupDir+"/") ||
		strings.HasPrefix(path, moothpaths.LegacyBackupDir+"/")
}

// splitPorcelain 拆 porcelain 行为状态码与路径字段（重命名形态取箭头后）。
func splitPorcelain(line string) (string, string) {
	fields := strings.SplitN(line, " ", 2)
	if len(fields) != 2 {
		return line, ""
	}
	status := strings.TrimSpace(fields[0])
	path := strings.TrimSpace(fields[1])
	if idx := strings.Index(path, " -> "); idx >= 0 {
		path = path[idx+4:]
	}
	return status, path
}

// ErrMergeConflicts --merge 有文件没能自动合并干净：冲突标记留在文件里
// （非文本文件则保留本地版）、基线已推进，需要人工解决后再提交。命令层据此
// 以非零退出码结束并打印冲突文件清单。
var ErrMergeConflicts = errors.New("合并存在冲突")

// mergeConflict --merge 下没能自动合并干净、需要人工处理的文件。
type mergeConflict struct {
	path   string
	merged bool // true：合并过，冲突标记留在文件里；false：非文本文件，未合并，本地版原样
}

// String 清单条目（文件与具体情形）。
func (c mergeConflict) String() string {
	if c.merged {
		return c.path + "（冲突标记已留在文件里，解决后再提交）"
	}
	return c.path + "（非文本文件，未合并，本地版保留）"
}

// errNotText 非文本文件（含 NUL 字节）：行级三方合并对它没有意义。
var errNotText = errors.New("非文本文件")

// mergeDecisions 判脏文件的三方合并（--merge）：执行形态就地写盘、冲突留
// 标记；预演形态用 git merge-file -p 试算、零写盘。返回冲突清单与降级清单
// （无装时基线可比、合并失败的文件——保留本地版，进报告并计入合并总数）。
// 两种形态都翻决策（合并过的为 ActMerged、降级与未合并非文本为 ActKeep，
// Apply 不再覆盖、报告计数同源）；预演的 Apply 只看接收与删除，翻转无副作用。
func mergeDecisions(repoRoot, baseDir, targetDir string, cls *Classification, dryRun bool) ([]mergeConflict, []string) {
	var conflicts []mergeConflict
	var degrades []string
	for i, d := range cls.Decisions {
		if d.Action != ActDirty {
			continue
		}
		if _, err := os.Stat(filepath.Join(baseDir, filepath.FromSlash(d.Path))); err != nil {
			cls.Decisions[i].Action = ActKeep
			degrades = append(degrades, fmt.Sprintf("%s（无装时基线可比对，已保留本地版）", d.Path))
			continue
		}
		c, err := mergeFile(repoRoot, baseDir, targetDir, d.Path, dryRun)
		switch {
		case errors.Is(err, errNotText):
			// 非文本文件不合并：本地版原样，计入冲突清单
			cls.Decisions[i].Action = ActKeep
			conflicts = append(conflicts, mergeConflict{path: d.Path})
		case err != nil:
			cls.Decisions[i].Action = ActKeep
			degrades = append(degrades, fmt.Sprintf("%s（合并失败已保留本地版: %v）", d.Path, err))
		default:
			cls.Decisions[i].Action = ActMerged
			if c > 0 {
				conflicts = append(conflicts, mergeConflict{path: d.Path, merged: true})
			}
		}
	}
	return conflicts, degrades
}

// mergeFile 单文件三方合并（git merge-file ours base target）。dryRun 为真时
// 加 -p：合并结果打到 stdout 不落盘（预演试算）。执行形态结果就地写回本地
// 文件。返回值 conflicts 是冲突块数（大于 0 时冲突标记留在文件里，不算失败，
// 由使用者自行解决）。非文本文件不合并、不改动任何文件，返回 errNotText——
// 调用方把它计入冲突清单、保留本地版。
func mergeFile(repoRoot, baseDir, targetDir, rel string, dryRun bool) (conflicts int, err error) {
	oursPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
	basePath := filepath.Join(baseDir, filepath.FromSlash(rel))
	targetPath := filepath.Join(targetDir, filepath.FromSlash(rel))
	if _, err := os.Stat(basePath); err != nil {
		return 0, fmt.Errorf("base 缺 %s", rel)
	}
	for _, p := range []string{oursPath, basePath, targetPath} {
		text, err := isTextFile(p)
		if err != nil {
			return 0, fmt.Errorf("读 %s 失败: %w", rel, err)
		}
		if !text {
			return 0, errNotText
		}
	}
	args := []string{"merge-file", "-L", "本地修改", "-L", "装时基线", "-L", "上游新版"}
	if dryRun {
		args = append(args, "-p") // 试算：不落盘
	}
	args = append(args, oursPath, basePath, targetPath)
	cmd := exec.Command("git", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return 0, fmt.Errorf("%v\n%s", err, out)
		}
		// 退出码即冲突块数（上限 127）；出错时为负数（进程退出状态里是 255）
		if code := ee.ExitCode(); code < 0 || code > 127 {
			return 0, fmt.Errorf("git merge-file 失败（退出码 %d）: %v\n%s", code, err, out)
		}
		return ee.ExitCode(), nil
	}
	return 0, nil
}

// textSniffLen 判定文本文件时检查的开头字节数（与 git 的二进制判定同口径）。
const textSniffLen = 8000

// isTextFile 文件开头不含 NUL 字节即视为文本（git 的二进制判定口径）。
func isTextFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, textSniffLen)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	return bytes.IndexByte(buf[:n], 0) < 0, nil
}

// runCmd 在 dir 跑命令。
func runCmd(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// reportContext 一次升级的报告输入里不在 Classification 与 ApplyResult 中的
// 部分。终端报告与落盘报告取同一份——判脏数、冲突清单不会两处对不上。
type reportContext struct {
	bootstrap       bool
	dryRun          bool
	dirty           []string          // 判脏闸下的文件（本地与上游都改过）
	merging         bool              // 本次升级带 --merge
	conflicts       []mergeConflict   // 没能自动合并干净的文件（留冲突标记的，或未合并的非文本文件）
	degrades        []string          // 合并降级的文件与原因（无基线可比、合并失败——保留本地版）
	appendMerged    []string          // 追加友好文件自动三方合并合净的（见 autoMergeAppendFriendly）
	appendConflict  []string          // 追加友好文件双边改到同一处、交判脏出路处理的
	appendNoBase    []string          // 追加友好文件无基线可比、保留本地版的
	changelogBrief  string            // 上游变更说明概览（终端报告头部；破坏性变更单列）
	changelogFull   string            // 上游变更说明全文（落盘报告同位置；见 changelogReport）
	ref             string            // target 的 tag 名或 branch=<名>（stale 文件指向上游同名文件时点名）
	projectStale    []string          // 项目权威且上游本版也改过的文件（= cls.ProjectOwnedStale，见 ownership.go）
	staleDiff       map[string]string // stale 文件的行数差对照（路径 → 「+N −M」，见 lineDiff）
	upstreamCopyDir string            // stale 文件上游副本目录（执行形态才有；预演为空）
	changelogHint   string            // CHANGELOG.md 迁移提示（见 changelogMigrationHint；空串不打印）
}

// hasConflictMarkers 是否有文件留着冲突标记（这样的树编译必败）。
func (rc reportContext) hasConflictMarkers() bool {
	for _, c := range rc.conflicts {
		if c.merged {
			return true
		}
	}
	return false
}

// writeReport 报告主输出。判脏清单与 Q3/Q7 的「保留」分开计数（前者是闸、
// 后者是删除传播/自有文件）；仅本地改过而上游未改的文件（KeptLocal）与
// 项目权威的保留（ProjectOwned——所有权裁决，不是八象限结论）同样不计入
// 「保留」。判脏清单里平台权威的 .claude 树模板维护文件行尾带去向提示；
// 项目权威且上游本版改过的文件（ProjectOwnedStale）单列对照去向；本地
// CHANGELOG.md 滞留模板版本节时给出迁移提示。
func writeReport(w io.Writer, cls Classification, res ApplyResult, rc reportContext) {
	title := "模板升级报告"
	if rc.bootstrap {
		title += "（首跑自举）"
	}
	if rc.dryRun {
		title += "·预演"
	}
	fmt.Fprintf(w, "\n== %s ==\n", title)
	if rc.changelogBrief != "" {
		// 上游变更说明（增量）紧跟标题行、先于计数行——先讲上游改了什么，
		// 再讲这次升级动了哪些文件
		fmt.Fprint(w, rc.changelogBrief)
	}
	// 判脏清单滤掉项目权威路径：applyOwnership 把它们的决策改写为保留、
	// 判脏收集发生在改写之后，生产路径进不来；这里再守一道——直驱
	// writeReport 的输入（落盘报告、单测）同样按所有权口径过滤
	dirtyList := make([]string, 0, len(rc.dirty))
	for _, f := range rc.dirty {
		if OwnershipOf(f) != OwnProject {
			dirtyList = append(dirtyList, f)
		}
	}
	dirty := map[string]bool{}
	for _, f := range dirtyList {
		dirty[f] = true
	}
	keptLocal := map[string]bool{}
	for _, p := range cls.KeptLocal {
		keptLocal[p] = true
	}
	projectOwned := map[string]bool{}
	for _, p := range cls.ProjectOwned {
		projectOwned[p] = true
	}
	keepCount := 0
	for _, d := range cls.Decisions {
		// 判脏翻转成的保留不计入「保留」（闸单独计）；本地改动保留单列；
		// 项目权威的保留是所有权裁决，同样不计入
		if d.Action == ActKeep && !dirty[d.Path] && !keptLocal[d.Path] && !projectOwned[d.Path] {
			keepCount++
		}
	}
	fmt.Fprintf(w, "接收 %d / 删除 %d / 判脏 %d / 跳过 %d / 保留 %d\n",
		countAction(cls, ActReceive), countAction(cls, ActDelete),
		len(dirtyList), countAction(cls, ActSkip), keepCount)
	// 判脏清单（落盘报告里唯一一份；终端在报告之前另有 ⚠️ 闸行）。模板
	// 维护文件的判脏行尾带去向提示：正解是回流上游或迁入项目约定目录
	if len(dirtyList) > 0 {
		fmt.Fprintf(w, "判脏文件（本地与上游都改过）：\n")
		for _, f := range dirtyList {
			fmt.Fprintf(w, "  %s%s\n", f, dirtyHintSuffix(f))
		}
	}
	if n := len(cls.KeptLocal); n > 0 {
		fmt.Fprintf(w, "本地改动保留 %d（相对上次升级的基线，上游未改这些文件，本地版本原样保留）：\n", n)
		for _, p := range cls.KeptLocal {
			fmt.Fprintf(w, "  %s\n", p)
		}
	}
	// 项目权威且上游本版也改过的文件：所有权裁决保留本地、不接收，列出
	// 对照去向——执行形态指落好的上游副本，预演指上游 ref 的同名文件
	if len(rc.projectStale) > 0 {
		fmt.Fprintf(w, "项目权威文件（上游有更新，未接收）：\n")
		for _, p := range rc.projectStale {
			if rc.upstreamCopyDir != "" {
				fmt.Fprintf(w, "  %s（%s）→ 副本 %s\n", p, rc.staleDiff[p],
					filepath.Join(rc.upstreamCopyDir, filepath.FromSlash(p)))
			} else {
				fmt.Fprintf(w, "  %s（%s）→ 上游 %s 的同名文件\n", p, rc.staleDiff[p], rc.ref)
			}
		}
	}
	// CHANGELOG.md 迁移提示：本地件原样带着基线的模板版本节，可自行删除
	if rc.changelogHint != "" {
		fmt.Fprint(w, rc.changelogHint)
	}
	// 追加友好文件（.gitignore）自动三方合并的结果段：合净的、冲突交判脏
	// 出路的、无基线保留本地的三类各自列明；三类皆空不打印本段
	if len(rc.appendMerged)+len(rc.appendConflict)+len(rc.appendNoBase) > 0 {
		fmt.Fprintf(w, "追加友好文件（.gitignore）自动三方合并：\n")
		for _, p := range rc.appendMerged {
			fmt.Fprintf(w, "  %s（自动合并干净）\n", p)
		}
		for _, p := range rc.appendConflict {
			fmt.Fprintf(w, "  %s（双边改到同一处，按判脏出路处理）\n", p)
		}
		for _, p := range rc.appendNoBase {
			fmt.Fprintf(w, "  %s（上游有变化，无基线可比，保留本地版——请手工对照上游同名文件）\n", p)
		}
	}
	// 合并结果：合并总数（已合并落盘的 + 未合并的非文本文件 + 降级保留本地
	// 版的）与其中要人工处理的冲突；无冲突时列出干净合并的文件——「合并 N，
	// 其中冲突 0」后跟空清单会让人看不出 N 是哪些文件
	merged := countAction(cls, ActMerged)
	unmerged := 0
	for _, c := range rc.conflicts {
		if !c.merged {
			unmerged++
		}
	}
	mergeTotal := merged + unmerged + len(rc.degrades)
	if rc.merging && mergeTotal > 0 {
		fmt.Fprintf(w, "合并 %d，其中冲突 %d：\n", mergeTotal, len(rc.conflicts))
		if len(rc.conflicts) > 0 {
			for _, c := range rc.conflicts {
				fmt.Fprintf(w, "  %s\n", c)
			}
		} else {
			for _, d := range cls.Decisions {
				if d.Action == ActMerged {
					fmt.Fprintf(w, "  %s（干净合并）\n", d.Path)
				}
			}
		}
		for _, d := range rc.degrades {
			fmt.Fprintf(w, "  %s\n", d)
		}
	}
	// 新模板模块按动作分组列出：接收进 modules/ / 跳过（不复活）
	if n := len(cls.NewTemplateModules); n > 0 {
		var received, skipped []string
		skipSet := map[string]bool{}
		for _, d := range cls.Decisions {
			if d.Action == ActSkip {
				if name, ok := moduleNameOf(d.Path); ok {
					skipSet[name] = true
				}
			}
		}
		for _, m := range cls.NewTemplateModules {
			if skipSet[m] {
				skipped = append(skipped, m)
			} else {
				received = append(received, m)
			}
		}
		if len(received) > 0 {
			fmt.Fprintf(w, "新增模板模块（接收）：%s\n", strings.Join(received, ", "))
		}
		if len(skipped) > 0 {
			fmt.Fprintf(w, "模板模块（跳过·不复活，显式接收可用 --receive-module）：%s\n", strings.Join(skipped, ", "))
		}
	}
	if len(cls.OverlayModules) > 0 {
		fmt.Fprintf(w, "未触碰模块（自有/市场）：%s\n", strings.Join(cls.OverlayModules, ", "))
	}
	if len(res.RegenModules) > 0 {
		fmt.Fprintf(w, "清单模块：%s\n", strings.Join(res.RegenModules, ", "))
	}
	if len(res.DepChanges) > 0 {
		fmt.Fprintf(w, "依赖版本变化：\n")
		for _, c := range res.DepChanges {
			fmt.Fprintf(w, "  %s\n", c)
		}
	}
}

// writeReportFile 报告落盘留痕，与终端报告同一份输入。只在实际升级后
// 调用——预演零写盘。
func writeReportFile(repoRoot string, cls Classification, res ApplyResult, rc reportContext) {
	dir := filepath.Join(repoRoot, "storage", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	name := fmt.Sprintf("upgrade-template-%s.log", time.Now().Format("20060102-150405"))
	var sb strings.Builder
	// 落盘报告同位置放全文形态：终端概览的指向行（「全文见落盘报告」）在
	// 落盘件里没有意义，换成完整条目
	fileRc := rc
	fileRc.changelogBrief = rc.changelogFull
	writeReport(&sb, cls, res, fileRc)
	_ = os.WriteFile(filepath.Join(dir, name), []byte(sb.String()), 0o644)
}

func mapKeysSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func countAction(cls Classification, a Action) int {
	n := 0
	for _, d := range cls.Decisions {
		if d.Action == a {
			n++
		}
	}
	return n
}

// 编排层消费的 mooth 支持版本（layout 闸经 preflight 间接引用）。
var _ = newmod.TemplateLayoutVersion
