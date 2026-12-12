package relmod

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/marketmod"
	"github.com/gomooth/mooth/internal/modver"
)

// Options 发布命令的输入。
type Options struct {
	MarketRoot string // 市场仓根
	Name       string // 模块名
	Bump       string // 变更分级 patch|minor|major（与 Version 互斥，必给其一）
	Version    string // 显式目标版本（与 Bump 互斥；首个版本必给）
	DryRun     bool   // 预演形态：零写盘
	Out        io.Writer

	Verify    func(root string) error        // 验证器；nil = marketmod.DefaultVerify（tidy+build+test）
	Freshness func(root string) (int, error) // 落后检查；nil = 经 marketmod.Check 取落后提交数（联网克隆上游）
	Today     func() string                  // 发布日期；nil = 本地日期 YYYY-MM-DD
}

// Plan 发布计划：Prepare 的全部产出（校验通过后零写盘的快照）。
type Plan struct {
	Name             string   // 模块名
	Version          string   // 目标版本
	Prev             string   // 上一正式版（首个版本为空串）
	Commits          int      // 自上一版 tag 以来的子树提交数
	ChangelogItems   int      // 变更记录「未发布」节条目数
	Breaking         []string // 破坏性变更清单（快照对拍）
	NonBreaking      []string // 非破坏性新增清单
	Suggestions      []string // 发布建议（升级分级/补破坏性变更小节）
	Warnings         []string // 警告（新鲜度落后/检查失败）
	Baseline         string   // 市场仓基线（模板仓完整 sha，随 tag message 留痕）
	Branch           string   // 市场仓当前分支（detached HEAD / 取不到为空——Render 降级）
	ChangelogPreview string   // 归档节内容预览（未发布节按归档形态改写——预演输出用）
}

// ErrNothingToRelease 子树自上一版本以来没有任何变更。
var ErrNothingToRelease = errors.New("子树自上一版本以来没有任何变更，无需发布")

// CommitMessage 发布提交信息。
func CommitMessage(name, version string) string {
	return fmt.Sprintf("chore(%s): 发布 %s", name, version)
}

// TagMessage 附注 tag 信息：首行「模块名 版本」，空行后基线留痕
// （模板仓@短 sha）——tag 自描述「这一版建立在哪份模板基线上」。
func TagMessage(name, version, baseline string) string {
	var sb strings.Builder
	sb.WriteString(name + " " + version + "\n")
	if baseline != "" {
		short := baseline
		if len(short) > 7 {
			short = short[:7]
		}
		sb.WriteString("\n基线 = 模板仓@" + short + "\n")
	}
	return sb.String()
}

// today 解析发布日期（缺省本地日期）。
func (o Options) today() string {
	if o.Today != nil {
		return o.Today()
	}
	return defaultToday()
}

// verify 解析验证器（缺省 tidy+build+test）。
func (o Options) verify() func(root string) error {
	if o.Verify != nil {
		return o.Verify
	}
	return marketmod.DefaultVerify
}

// freshness 解析落后检查（缺省经 marketmod.Check——联网克隆上游）。
func (o Options) freshness() func(root string) (int, error) {
	if o.Freshness != nil {
		return o.Freshness
	}
	return defaultFreshness
}

// defaultFreshness 缺省新鲜度实现：市场仓漂移巡检取落后提交数。
func defaultFreshness(root string) (int, error) {
	report, err := marketmod.Check(marketmod.Options{MarketRoot: root})
	if err != nil {
		return 0, err
	}
	return report.BehindCommits, nil
}

// Prepare 跑完全部校验链（次序见 checks.go），零写盘，产出发布计划。
func Prepare(opts Options) (*Plan, error) {
	return validate(opts)
}

// Release Prepare 通过后写盘发布：预演形态只渲染计划。
func Release(opts Options) (*Plan, error) {
	plan, err := Prepare(opts)
	if err != nil {
		return nil, err
	}
	if !opts.DryRun {
		if err := writeRelease(opts, plan); err != nil {
			return nil, err
		}
	}
	if opts.Out != nil {
		fmt.Fprint(opts.Out, plan.Render(opts.DryRun))
	}
	return plan, nil
}

// Render 渲染发布计划（行序固定——预演与实发的差别只在收尾四行）。
func (p *Plan) Render(dryRun bool) string {
	var sb strings.Builder
	kind := "首个版本"
	prevDisp := "无"
	if p.Prev != "" {
		kind = modver.BumpKind(p.Prev, p.Version)
		prevDisp = p.Prev
	}
	fmt.Fprintf(&sb, "模块: %s  %s → %s（%s）\n", p.Name, prevDisp, p.Version, kind)

	if p.Prev == "" {
		fmt.Fprintf(&sb, "检查: 首个版本，变更记录「未发布」下 %d 条 ✓\n", p.ChangelogItems)
	} else {
		fmt.Fprintf(&sb, "检查: 自 %s 以来 %d 个提交，变更记录「未发布」下 %d 条 ✓\n",
			modver.Tag(p.Name, p.Prev), p.Commits, p.ChangelogItems)
	}
	fmt.Fprintf(&sb, "检查: 声明未被手改 ✓\n")
	fmt.Fprintf(&sb, "检查: 破坏性变更 %d 项 / 非破坏性新增 %d 项 ✓\n", len(p.Breaking), len(p.NonBreaking))
	fmt.Fprintf(&sb, "检查: 锚自检 ✓\n")
	fmt.Fprintf(&sb, "检查: go mod tidy / go build / go test ✓\n")

	if len(p.Warnings) > 0 {
		fmt.Fprintf(&sb, "新鲜度: %s\n", strings.Join(p.Warnings, "；"))
	} else {
		fmt.Fprintf(&sb, "新鲜度: 上游无新提交 ✓\n")
	}
	for _, s := range p.Suggestions {
		fmt.Fprintf(&sb, "提示: %s\n", s)
	}

	fmt.Fprintf(&sb, "写入: modules/%s/%s（version → %s）\n", p.Name, addmod.ModuleMarkFile, p.Version)
	fmt.Fprintf(&sb, "写入: modules/%s/%s（「未发布」→ %s）\n", p.Name, modver.ChangelogFile, p.Version)

	if dryRun && p.ChangelogPreview != "" {
		// 预演规格 §6.4 的「改写预览」：归档节的实际内容（目标版本标题 +
		// 日期 + 条目），紧跟「写入: CHANGELOG」行之后、两格缩进
		fmt.Fprintf(&sb, "  变更记录改写预览:\n")
		for _, line := range strings.Split(strings.TrimRight(p.ChangelogPreview, "\n"), "\n") {
			fmt.Fprintf(&sb, "  %s\n", line)
		}
	}

	if dryRun {
		// 预演把「将写入的三样」摆全：声明行与变更记录改写在上方「写入」两行，
		// 这里补上将打的 tag 名（零写盘——tag 不创建）
		fmt.Fprintf(&sb, "打 tag: %s（预演，未创建）\n", modver.Tag(p.Name, p.Version))
		fmt.Fprintf(&sb, "预演（零写盘）\n")
		return sb.String()
	}
	fmt.Fprintf(&sb, "提交: %s\n", CommitMessage(p.Name, p.Version))
	fmt.Fprintf(&sb, "打 tag: %s（未推送）\n", modver.Tag(p.Name, p.Version))
	if p.Branch != "" {
		fmt.Fprintf(&sb, "后续: git push origin %s && git push origin %s\n", p.Branch, modver.Tag(p.Name, p.Version))
	} else {
		fmt.Fprintf(&sb, "后续: git push origin %s（当前处于 detached HEAD——先确认落点分支再推送提交）\n", modver.Tag(p.Name, p.Version))
	}
	return sb.String()
}
