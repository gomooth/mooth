package tmplup

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gomooth/mooth/internal/newmod"
	"github.com/gomooth/mooth/internal/preflight"
)

// Options 模板升级选项。
type Options struct {
	Source        string   // 上游源（本地路径或 git URL；缺省官方模板仓）
	Tag           string   // target tag（缺省=标准流程取最新 tag；自举取 HEAD）
	Branch        string   // 显式分支 target（自举基线标注）
	ReceiveModule []string // 自举跳过的新模板模块显式接收
	DryRun        bool     // 全量计算+报告+零写盘
	Yes           bool     // 首跑自举的显式确认（无 --yes 时自举仅报告不写盘）
	Force         bool     // 判脏文件显式覆盖（放弃本地修改）
	Merge         bool     // 判脏文件走 git 三方合并（冲突留标记）
	Out           io.Writer
	Verify        func() error // 编译自检钩子（cmd 层注入；nil 跳过）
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

// resolveTargetByTag 按 tag 解析（标准流程）。
func resolveTargetByTag(source, tag string) (*targetRef, error) {
	if tag == "" {
		t, sha, err := LatestTag(source)
		if err != nil {
			return nil, err
		}
		tag = t
		return cloneTarget(source, tag, sha)
	}
	sha, err := tagSha(source, tag)
	if err != nil {
		return nil, err
	}
	return cloneTarget(source, tag, sha)
}

// tagSha 查 tag 的 commit sha。
func tagSha(source, tag string) (string, error) {
	out, err := runGitNoC("ls-remote", "--tags", source)
	if err != nil {
		return "", fmt.Errorf("查上游 tag 失败: %w\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "refs/tags/") == tag {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("上游无 tag %s", tag)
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

// cloneTarget 按 tag 克隆检出。
func cloneTarget(source, tag, sha string) (*targetRef, error) {
	dir, cleanup, err := ResolveUpstream(source, tag)
	if err != nil {
		return nil, err
	}
	return &targetRef{dir, sha, tag, cleanup}, nil
}

// standardUpgrade 标准流程：三方八象限合并。
func standardUpgrade(repoRoot string, opts Options, origin Origin) error {
	if opts.Branch != "" {
		return fmt.Errorf("--branch 仅适用于首跑基线（无 .mooth-origin 时）；标准升级以 tag 为 target，请用 --tag")
	}
	tgt, err := resolveTargetByTag(opts.Source, opts.Tag)
	if err != nil {
		return err
	}
	defer tgt.cleanup()

	baseDir, baseCleanup, err := ResolveUpstream(opts.Source, origin.SHA)
	if err != nil {
		return fmt.Errorf("取装时基线树失败（origin %s——多为上游历史被改写致旧提交不可达；可用 --source 指向仍含该提交的本地仓逃生）: %w", origin.Ref, err)
	}
	defer baseCleanup()

	return executeUpgrade(repoRoot, opts, baseDir, tgt, false)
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
	return executeUpgrade(repoRoot, opts, "", tgt, true)
}

// executeUpgrade 流程主体（自举与标准共用，差异经 bootstrap 旗标传递）。
func executeUpgrade(repoRoot string, opts Options, baseDir string, tgt *targetRef, bootstrap bool) error {
	w := opts.Out

	// layout 闸：target 结构版本高于本 mooth 支持 → 硬报错重装指路
	// （自举与标准流程都必须拦——旧 mooth 不懂新结构）
	if warn, err := preflight.EnsureLayoutCompatible(tgt.dir); err != nil {
		return err
	} else if warn != "" {
		fmt.Fprintf(w, "⚠️ %s\n", warn)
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

	// 工作树干净闸：备份恢复链对未提交改动语义含混（--merge 的文件级
	// 三方合并处理的是已提交修改，未提交一律先 commit）
	if !opts.DryRun {
		if dirty, err := worktreeDirty(repoRoot); err == nil && dirty {
			return fmt.Errorf("工作树有未提交改动——升级前请先提交（升级会重写平台文件，未提交改动无法安全恢复；可用 --dry-run 预演）")
		}
	}

	cls := Classify(base, ours, target, ClassifyOptions{Bootstrap: bootstrap})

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
		fmt.Fprintf(w, "首跑对拍：接收 %d 个与上游不同的文件、保留 %d 个你独有的文件；新模板模块 %d 个默认跳过。\n",
			countAction(cls, ActReceive), countAction(cls, ActKeep), len(cls.NewTemplateModules))
		for _, d := range cls.Decisions {
			if d.Action == ActReceive {
				fmt.Fprintf(w, "  将接收: %s\n", d.Path)
			}
		}
		fmt.Fprintln(w, "确认接收请加 --yes（预演可 --dry-run；执行后可用 git 恢复）")
		return nil
	}

	// 判脏收集（预演与执行共享——预演报告同样列明闸下文件）
	var dirtyFiles []string
	for _, d := range cls.Decisions {
		if d.Action == ActDirty {
			dirtyFiles = append(dirtyFiles, d.Path)
		}
	}
	if len(dirtyFiles) > 0 {
		fmt.Fprintf(w, "⚠️ 判脏 %d 文件（本地修改，处置见出路）\n", len(dirtyFiles))
		for _, f := range dirtyFiles {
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
			if d.Action == ActDirty {
				cls.Decisions[i].Action = ActKeep
			}
		}
		fmt.Fprintf(w, "出路：--merge 文件级三方合并（冲突留标记自行解决）/ --force 显式放弃本地修改 / 保持现状跳过（已保留本地修改）\n")
	}

	if opts.DryRun {
		res, err := Apply(repoRoot, tgt.dir, cls, ApplyOptions{DryRun: true})
		if err != nil {
			return err
		}
		writeReport(w, cls, res, bootstrap, true, dirtyFiles)
		writeReportFile(repoRoot, cls, res, bootstrap, true)
		fmt.Fprintln(w, "（预演完成，未写盘）")
		return nil
	}

	// 备份：受影响文件 + 判脏文件（--merge/--force 下都会被写盘）+
	// 结构化特例 + 配置。备份集在判脏出路翻转之前统一计算——merge 路径
	// 的文件不在「翻转后的接收集」里，漏备会在恢复链中被误删。
	backupPaths := map[string]bool{"go.mod": true, "go.sum": true, "modules/modules.go": true, "storage/config/config.toml": true}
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

	// --merge：判脏文件 git 三方合并就地写盘（用户行与上游行并存，冲突
	// 留标记）；决策翻为 ActMerged——Apply 不再覆盖合并结果。
	// 无 base 的撞名文件（Q6）合并不了，降级为跳过+报告（不中断整批）。
	if opts.Merge {
		var mergedErrs []string
		for i, d := range cls.Decisions {
			if d.Action != ActDirty {
				continue
			}
			if _, err := os.Stat(filepath.Join(baseDir, filepath.FromSlash(d.Path))); err != nil {
				cls.Decisions[i].Action = ActKeep
				mergedErrs = append(mergedErrs, fmt.Sprintf("%s（无装时基线可比对，已保留本地版）", d.Path))
				continue
			}
			if err := mergeFile(repoRoot, baseDir, tgt.dir, d.Path); err != nil {
				cls.Decisions[i].Action = ActKeep
				mergedErrs = append(mergedErrs, fmt.Sprintf("%s（合并失败已保留本地版: %v）", d.Path, err))
				continue
			}
			cls.Decisions[i].Action = ActMerged
		}
		if len(mergedErrs) > 0 {
			fmt.Fprintf(w, "⚠️ 合并降级 %d 文件:\n", len(mergedErrs))
			for _, e := range mergedErrs {
				fmt.Fprintf(w, "  %s\n", e)
			}
		}
	}

	res, err := Apply(repoRoot, tgt.dir, cls, ApplyOptions{})
	if err != nil {
		_ = RestoreTree(repoRoot, backupDir, res.Received)
		return err
	}

	if err := ReplayConfigValues(repoRoot, tgt.dir); err != nil {
		_ = RestoreTree(repoRoot, backupDir, res.Received)
		return err
	}

	// tidy：非致命（编译自检兜底）
	if out, err := runCmd(repoRoot, "go", "mod", "tidy"); err != nil {
		fmt.Fprintf(w, "⚠️ go mod tidy 失败（可稍后手动执行）: %v\n%s", err, out)
	}

	// 编译自检：失败恢复升级前形态
	if opts.Verify != nil {
		if err := opts.Verify(); err != nil {
			fmt.Fprintf(w, "❌ 编译自检失败，恢复升级前状态: %v\n", err)
			if rerr := RestoreTree(repoRoot, backupDir, res.Received); rerr != nil {
				return fmt.Errorf("编译自检失败（%v）且恢复失败（%v）——备份在 %s，请手工核对", err, rerr, backupDir)
			}
			return fmt.Errorf("编译自检失败已恢复升级前状态: %w", err)
		}
	}

	if err := WriteOrigin(repoRoot, Origin{SHA: tgt.sha, Ref: tgt.ref}); err != nil {
		return fmt.Errorf("升级完成但写基线记录失败: %w（下次升级将走自举对拍）", err)
	}
	// 成功清理备份目录（失败路径保留作恢复证据；残留不阻断下次升级——
	// 工作树闸对该目录豁免）
	os.RemoveAll(backupDir)
	writeReport(w, cls, res, bootstrap, false, dirtyFiles)
	writeReportFile(repoRoot, cls, res, bootstrap, false)
	fmt.Fprintf(w, "✅ 模板升级完成（基线推进到 %s）\n", tgt.ref)
	return nil
}

// moduleNameOfPath 决策路径的模块名（非模块路径返回空）。
func moduleNameOfPath(p string) string {
	if name, ok := moduleNameOf(p); ok {
		return name
	}
	return ""
}

// worktreeDirty 工作树是否有未提交改动。mooth 自身产物豁免（都不是
// 使用者改动）：.mooth-origin 未跟踪行（零提交写入，幂等重跑场景）、
// .mooth-upgrade-backup/ 目录（上次中断升级的恢复证据）。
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
		if status == "??" && (pathField == OriginFile || pathField == backupDirName || strings.HasPrefix(pathField, backupDirName+"/")) {
			continue
		}
		return true, nil
	}
	return false, nil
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

// mergeFile 单文件三方合并（git merge-file ours base target）：
// 冲突时留冲突标记在工作区（使用者自行解决），非零退出码不视为失败。
func mergeFile(repoRoot, baseDir, targetDir, rel string) error {
	oursPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
	basePath := filepath.Join(baseDir, filepath.FromSlash(rel))
	targetPath := filepath.Join(targetDir, filepath.FromSlash(rel))
	if _, err := os.Stat(basePath); err != nil {
		return fmt.Errorf("base 缺 %s", rel)
	}
	// merge-file 就地合并 ours（-p 打到 stdout 不落盘，这里直接就地）
	cmd := exec.Command("git", "merge-file", "-L", "本地修改", "-L", "装时基线", "-L", "上游新版", oursPath, basePath, targetPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() > 0 {
			_ = out // 冲突：标记已留在工作区
			return nil
		}
		return fmt.Errorf("%v\n%s", err, out)
	}
	return nil
}

// runCmd 在 dir 跑命令。
func runCmd(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// writeReport 报告主输出。dirtyFiles 为判脏闸拦下（默认保留）的清单——
// 与 Q3/Q7 的「保留」分开计数（前者是闸、后者是删除传播/自有文件）。
func writeReport(w io.Writer, cls Classification, res ApplyResult, bootstrap, dryRun bool, dirtyFiles []string) {
	title := "模板升级报告"
	if bootstrap {
		title += "（首跑自举）"
	}
	if dryRun {
		title += "·预演"
	}
	fmt.Fprintf(w, "\n== %s ==\n", title)
	keepCount := countAction(cls, ActKeep)
	dirty := map[string]bool{}
	for _, f := range dirtyFiles {
		dirty[f] = true
	}
	for _, d := range cls.Decisions {
		if d.Action == ActKeep && dirty[d.Path] {
			keepCount-- // 判脏翻转成的保留不计入「保留」（闸单独计）
		}
	}
	fmt.Fprintf(w, "接收 %d / 删除 %d / 判脏 %d / 跳过 %d / 保留 %d\n",
		countAction(cls, ActReceive), countAction(cls, ActDelete),
		len(dirtyFiles), countAction(cls, ActSkip), keepCount)
	// 新模板模块按动作分组：Q8 接收 / Q4 跳过（不复活）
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

// writeReportFile 报告落盘（留痕——预演与执行同规格，预演标题含·预演）。
func writeReportFile(repoRoot string, cls Classification, res ApplyResult, bootstrap, dryRun bool) {
	dir := filepath.Join(repoRoot, "storage", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	name := fmt.Sprintf("upgrade-template-%s.log", time.Now().Format("20060102-150405"))
	var sb strings.Builder
	writeReport(&sb, cls, res, bootstrap, dryRun, nil)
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
