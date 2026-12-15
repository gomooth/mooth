package relmod

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/marketmod"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/upmod"
)

// marketMetaFile 市场仓元数据落点（与 marketmod.metaFile 同名——该名未导出）。
const marketMetaFile = moothpaths.MetaFile

// marketIndexFile 市场目录索引落点（与 addmod.indexFile 同名——该名未导出）。
const marketIndexFile = moothpaths.IndexFile

// defaultToday 缺省发布日期：本地日期 YYYY-MM-DD。
func defaultToday() string {
	return time.Now().Format("2006-01-02")
}

// validate 校验链（全部先于写盘，次序即报错优先级）：
// 市场形态 → 工作树干净 → 旗标互斥 → 索引登记 → 已发布版本与目标版本 →
// 子树确有变更 → 变更记录未发布节 → 声明未被手改 → 快照对拍与 CheckBump →
// 锚自检 → Verify → 新鲜度。
func validate(opts Options) (*Plan, error) {
	root := opts.MarketRoot
	path := "modules/" + opts.Name
	moduleRoot := filepath.Join(root, filepath.FromSlash(path))

	// 1 市场形态
	meta, err := marketmod.LoadMarketMeta(root)
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return nil, fmt.Errorf("当前目录非市场仓形态（缺 %s）——模块发布须在市场仓根执行", marketMetaFile)
	}

	// 2 工作树干净
	clean, err := marketmod.IsClean(root)
	if err != nil {
		return nil, err
	}
	if !clean {
		return nil, errors.New("工作树不干净——先提交或暂存（git stash）未落盘内容再发布")
	}

	// 3 旗标互斥与必填其一
	if (opts.Bump != "") == (opts.Version != "") {
		return nil, errors.New("--bump 与 --version 互斥：必须且只能给其一")
	}

	// 4 模块在索引且非出厂
	entry, err := indexEntry(root, opts.Name)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, fmt.Errorf("模块 %s 不在目录索引：先进 overlay 清单与索引（%s 加 [[module]]）、提交，再发布",
			opts.Name, marketIndexFile)
	}
	if entry.Factory {
		return nil, fmt.Errorf("模块 %s 是出厂模块（factory = true，随模板仓演进），不走市场发布", opts.Name)
	}

	// 5 已发布版本发现
	var prev, target string
	tags, err := modver.Tags(root, opts.Name)
	if err != nil {
		return nil, err
	}
	latest := modver.Latest(tags) // 最新正式版（--bump 推导基准）
	prev = modver.LatestAll(tags) // 全部 tag（含预发布）最大值：声明对拍与取版基准
	first := prev == ""

	// 6 目标版本与 bump 基准
	if first {
		if opts.Bump != "" {
			return nil, errors.New("首个版本不支持 --bump（没有基准版本可推）——请用 --version 指定")
		}
		target = opts.Version
		if !modver.IsValid(target) {
			return nil, fmt.Errorf("非法目标版本 %q（期望 X.Y.Z 三段数字）", target)
		}
	} else {
		if opts.Version != "" {
			if !modver.IsValid(opts.Version) {
				return nil, fmt.Errorf("非法目标版本 %q（期望 X.Y.Z 三段数字）", opts.Version)
			}
			// 须大于该模块已有的全部 tag（含预发布——预发布版也是已发布事实）
			for _, v := range tags {
				if modver.Compare(opts.Version, v) <= 0 {
					return nil, fmt.Errorf("目标版本 %q 必须大于已有版本 %q（--bump 可自动推导）", opts.Version, v)
				}
			}
			target = opts.Version
		} else {
			// --bump 基准取最新正式版；只有预发布 tag 时以全部 tag 最大值为基准
			base := latest
			if base == "" {
				base = prev
			}
			target, err = modver.Next(base, opts.Bump)
			if err != nil {
				return nil, err
			}
		}
	}

	// 7 子树确有变更（首个版本跳过——没有可比对的基准 tag；基准取最近一次
	// 发布的 tag，预发布也算发布事实）
	if !first {
		changed, err := marketmod.PathChanged(root, modver.Tag(opts.Name, prev), path)
		if err != nil {
			return nil, err
		}
		if !changed {
			return nil, ErrNothingToRelease
		}
	}

	// 8 变更记录未发布节有条目
	clData, err := os.ReadFile(filepath.Join(moduleRoot, modver.ChangelogFile))
	if err != nil {
		return nil, fmt.Errorf("读变更记录失败: %w", err)
	}
	releases, err := modver.ParseChangelog(clData)
	if err != nil {
		return nil, err
	}
	unreleased := modver.UnreleasedSection(releases)
	if unreleased == nil || unreleased.ItemCount() == 0 {
		return nil, fmt.Errorf("变更记录 %s 没有「未发布」条目——先在「## 未发布」节补写本次发布条目", modver.ChangelogFile)
	}

	// 9 声明存在且未被手改（等于最新正式版；有声明版本却无任何 tag 同罪）
	plan := &Plan{Name: opts.Name, Version: target, Prev: prev, ChangelogItems: unreleased.ItemCount(), Baseline: meta.Baseline}
	decl, err := addmod.LoadModuleMeta(moduleRoot)
	if err != nil {
		return nil, err
	}
	if !first && decl == nil {
		return nil, fmt.Errorf("模块 %s 缺声明文件 %s——已发布模块必须带声明（声明由本命令推进版本）", opts.Name, addmod.ModuleMarkFile)
	}
	if decl != nil && decl.Version != "" {
		if first {
			return nil, fmt.Errorf("声明 version = %q 被手改：存在声明版本却没有任何已发布 tag——清空该键或回退到与 tag 一致，版本由发布命令写入", decl.Version)
		}
		if decl.Version != prev {
			return nil, fmt.Errorf("声明 version = %q 被手改（最新正式版为 %q）——声明版本必须等于最新正式版，发布时由本命令推进", decl.Version, prev)
		}
	}

	// 10 快照对拍与 CheckBump（首个版本跳过——无上一版形态可比）
	if !first {
		breaking, nonBreaking, err := compareWithPrev(root, opts.Name, path, prev)
		if err != nil {
			return nil, err
		}
		plan.Breaking = breaking
		plan.NonBreaking = nonBreaking
		if err := modver.CheckBump(prev, target, len(breaking) > 0); err != nil {
			// 预发布后 --bump 推出的目标无法超过预发布版（如发过 0.3.0-beta.1
			// 后 --bump patch 推出 0.2.1）：通用报错把预发布叫「当前版本」，
			// 维护者会困惑（正式版还没发）——改两行式并给出路
			if modver.IsPrerelease(prev) && modver.Compare(target, prev) <= 0 {
				stable := strings.SplitN(prev, "-", 2)[0]
				return nil, fmt.Errorf("已有预发布版本 %s，--bump 按最新正式版推出的目标 %s 无法超过它（预发布版也是已发布事实）\n"+
					"两条出路：用 --version %s 发布正式版，或用 --version 指定不低于 %s 的版本", prev, target, stable, prev)
			}
			return nil, err
		}
	}

	// 11 锚自检
	missing, err := marketmod.CheckAnchors(root)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("锚自检失败（市场树缺模块声明标记的特征）：%s", strings.Join(missing, "; "))
	}

	// 12 Verify（缺省 tidy+build+test；错误原样透传）
	if err := opts.verify()(root); err != nil {
		return nil, err
	}

	// 13 新鲜度（出错或落后只进 Warnings，不阻断发布）
	n, err := opts.freshness()(root)
	if err != nil {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("落后检查失败（%s）——建议先 sync-market 对齐基线", err))
	} else if n > 0 {
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("市场仓落后上游 %d 个提交——建议先 sync-market 再发布", n))
	}

	// 14 提交数与发布建议
	if !first {
		plan.Commits, err = marketmod.CountCommits(root, modver.Tag(opts.Name, prev), path)
		if err != nil {
			return nil, err
		}
	}
	plan.Suggestions = suggestions(plan, unreleased)
	plan.Branch = currentBranch(root)
	// 归档节内容预览（预演输出用）：未发布节按归档形态改写——目标版本标题 +
	// 注入发布日期，与实发 Archive 的结果一致
	plan.ChangelogPreview = modver.RenderRelease(modver.Release{
		Version:  target,
		Date:     opts.today(),
		Sections: unreleased.Sections,
	})
	return plan, nil
}

// currentBranch 市场仓当前分支名（detached HEAD 或取不到返回空串——
// Render 的「后续」行据此降级）。
func currentBranch(root string) string {
	out, err := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(string(out))
	if branch == "" || branch == "HEAD" {
		return ""
	}
	return branch
}

// indexEntry 取目录索引中的模块条目（未登记返回 nil）。
func indexEntry(root, name string) (*addmod.ModuleEntry, error) {
	entries, _, err := addmod.LoadIndex(root)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if entries[i].Name == name {
			return &entries[i], nil
		}
	}
	return nil, nil
}

// suggestions 发布建议：破坏性变更未记入「破坏性变更」小节提示补小节；
// 非破坏性新增配 patch 提示升 minor。
func suggestions(plan *Plan, unreleased *modver.Release) []string {
	var out []string
	hasBreakingSection := false
	if unreleased != nil {
		for _, s := range unreleased.Sections {
			if s.Title == modver.BreakingSection {
				hasBreakingSection = true
			}
		}
	}
	if len(plan.Breaking) > 0 && !hasBreakingSection {
		out = append(out, fmt.Sprintf("存在 %d 项破坏性变更，请在变更记录「未发布」节补充「### %s」小节说明迁移方式", len(plan.Breaking), modver.BreakingSection))
	}
	if plan.Prev != "" && len(plan.Breaking) == 0 && len(plan.NonBreaking) > 0 && modver.BumpKind(plan.Prev, plan.Version) == "patch" {
		out = append(out, "存在非破坏性新增，可考虑 --bump minor 以更好表达增量")
	}
	return out
}

// compareWithPrev 上一版子树与当前工作区子树的快照对拍：模型/枚举/错误码/
// 路由四维破坏判定，产出破坏性与非破坏性清单。
func compareWithPrev(root, name, path, prev string) (breaking, nonBreaking []string, err error) {
	tmp, err := os.MkdirTemp("", "mooth-relmod-*")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	// ExportSubtree 保留原相对路径（dst/path/…），快照直接取 dst 下的子树。
	prevRoot := filepath.Join(tmp, "prev")
	if err := addmod.ExportSubtree(root, modver.Tag(name, prev), path, prevRoot); err != nil {
		return nil, nil, fmt.Errorf("取上一版子树失败（%s）: %w", modver.Tag(name, prev), err)
	}
	snapPrev, enumPrev, codePrev, routePrev, err := addmod.SnapshotModels(filepath.Join(prevRoot, filepath.FromSlash(path)))
	if err != nil {
		return nil, nil, fmt.Errorf("上一版快照失败: %w", err)
	}
	snapCur, enumCur, codeCur, routeCur, err := addmod.SnapshotModels(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return nil, nil, fmt.Errorf("当前快照失败: %w", err)
	}

	b, nb := upmod.BreakingChanges(snapPrev, snapCur)
	b = append(b, upmod.BreakingEnums(enumPrev, enumCur)...)
	b = append(b, upmod.BreakingCodes(codePrev, codeCur)...)
	rb, rnb := upmod.BreakingRoutes(routePrev, routeCur)
	return append(b, rb...), append(nb, rnb...), nil
}
