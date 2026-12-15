package marketmod

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// CheckReport 漂移守护双报告。
type CheckReport struct {
	PinDivergence []string // 纪律闸：市场树 vs pin 检出的基线命名空间内容与模式位差异（非空=红）
	BehindCommits int      // 新鲜度：pin..HEAD 提交数
	HeadChanged   []string // 新鲜度：pin..HEAD 中 sync 实际会带来的变更文件
}

// Check 只读双报告：纪律闸（市场树基线命名空间 vs pin 检出内容+模式位对拍——
// 市场侧手滑改基线即红）+ 新鲜度（落后提交数与变更清单——sync 将带来
// 什么）。不要求干净树（纯只读）；结构违例（overlay 悬空/未声明模块树）
// 直接报错中止。
func Check(opts Options) (CheckReport, error) {
	var report CheckReport
	root := opts.root()

	meta, err := LoadMarketMeta(root)
	if err != nil {
		return report, err
	}
	if meta == nil {
		return report, fmt.Errorf("当前目录非市场仓形态（缺 %s）", metaFile)
	}
	if err := ensureServerAPI(root); err != nil {
		return report, err
	}
	remote := opts.Remote
	if remote == "" {
		remote = meta.Upstream
	}
	if remote == "" {
		return report, fmt.Errorf("上游远端未指定（--remote 或 %s 的 upstream）", metaFile)
	}
	if meta.Baseline == "" {
		return report, fmt.Errorf("基线 pin 为空（从未同步——先跑 mooth sync-market）")
	}

	tmp, err := os.MkdirTemp("", "mooth-check-*")
	if err != nil {
		return report, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	clone := filepath.Join(tmp, "upstream")
	if err := CloneUpstream(remote, opts.Ref, clone); err != nil {
		return report, err
	}
	head, err := HeadSHA(clone)
	if err != nil {
		return report, err
	}
	// HEAD 侧跟踪集先取（检出 pin 后索引即变）
	headTracked, err := TrackedFiles(clone)
	if err != nil {
		return report, err
	}

	// 纪律闸：检出 pin 基线做内容+模式位对拍
	if err := Checkout(clone, meta.Baseline); err != nil {
		return report, fmt.Errorf("检出基线 pin %s 失败（pin 不可达或基线漂移——上游历史被改写后旧 pin 即检不出；市场侧执行 mooth sync-market 重建基线后重试）: %w", shortSHA(meta.Baseline), err)
	}
	pinTracked, err := TrackedFiles(clone)
	if err != nil {
		return report, err
	}
	marketTracked, err := TrackedFiles(root)
	if err != nil {
		return report, err
	}
	plan, violations := Classify(marketTracked, pinTracked, meta)
	if len(violations) > 0 {
		for _, v := range violations {
			fmt.Fprintf(opts.stdout(), "❌ %s\n", v)
		}
		return report, fmt.Errorf("结构违例 %d 条（先修复再对拍）", len(violations))
	}

	for _, p := range plan.Copies {
		if !slices.Contains(marketTracked, p) {
			report.PinDivergence = append(report.PinDivergence, p)
			continue
		}
		same, err := fileEqual(filepath.Join(root, p), filepath.Join(clone, p))
		if err != nil {
			return report, err
		}
		if !same {
			report.PinDivergence = append(report.PinDivergence, p)
		}
	}
	// 市场侧多出的基线命名空间文件（sync 将删除）同属纪律分叉
	report.PinDivergence = append(report.PinDivergence, plan.Deletions...)

	// 新鲜度：对象库运算（与检出态无关）；口径=sync 实际会带来的变更
	// （HEAD 侧非 overlay、非排除；含派生与上游新增文件）
	report.BehindCommits, err = CountBehind(clone, meta.Baseline, head)
	if err != nil {
		return report, err
	}
	changed, err := ChangedFiles(clone, meta.Baseline, head)
	if err != nil {
		return report, err
	}
	for _, p := range changed {
		if slices.Contains(headTracked, p) && !overlayHitPath(p, meta.Overlay) &&
			!slices.Contains(cloneExcluded, p) && !marketOwnedExempt(p) {
			report.HeadChanged = append(report.HeadChanged, p)
		}
	}

	// 双报告输出
	if len(report.PinDivergence) == 0 {
		fmt.Fprintf(opts.stdout(), "✅ 基线纪律分叉: 0 处（pin=%s）\n", shortSHA(meta.Baseline))
	} else {
		fmt.Fprintf(opts.stdout(), "❌ 基线纪律分叉: %d 处（pin=%s）:\n", len(report.PinDivergence), shortSHA(meta.Baseline))
		for _, p := range report.PinDivergence {
			fmt.Fprintf(opts.stdout(), "  - %s\n", p)
		}
	}
	fmt.Fprintf(opts.stdout(), "新鲜度: 落后 %d 提交 / %d 文件（HEAD=%s）\n",
		report.BehindCommits, len(report.HeadChanged), shortSHA(head))
	for _, p := range report.HeadChanged {
		fmt.Fprintf(opts.stdout(), "  - %s\n", p)
	}
	// 旧布局提示（不失败）：仓根还留着旧代元数据/索引时指路 sync-market 迁移
	if legacyLayoutRoot(root) {
		fmt.Fprintf(opts.stdout(), "⚠ 市场仓仍为旧布局（%s / %s 在仓根），运行 sync-market 迁移\n",
			moothpaths.LegacyMetaFile, moothpaths.LegacyIndexFile)
	}
	return report, nil
}

// legacyLayoutRoot 市场仓是否仍是旧布局（任一根旧文件在场）。
func legacyLayoutRoot(root string) bool {
	for _, p := range []string{moothpaths.LegacyMetaFile, moothpaths.LegacyIndexFile} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return true
		}
	}
	return false
}

// overlayHitPath 路径是否被 overlay 清单命中（前缀语义，与 Classify 同口径）。
func overlayHitPath(p string, overlay []string) bool {
	for _, entry := range overlay {
		if p == entry || strings.HasPrefix(p, entry+"/") {
			return true
		}
	}
	return false
}

// fileEqual 两文件内容与权限位一致（缺失由调用方先行判定；模式位入对拍
// ——可执行位漂移与内容漂移同为纪律分叉）。
func fileEqual(a, b string) (bool, error) {
	da, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	if string(da) != string(db) {
		return false, nil
	}
	ma, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	mb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return ma.Mode().Perm() == mb.Mode().Perm(), nil
}
