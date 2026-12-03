package marketmod

import (
	"slices"
	"sort"
	"strings"
)

// 分类常量：生成物（清单恒走重生成）、派生物（拷贝后 tidy 适配）、
// 模板仓侧非产品路径（.ai-docs 为 git 跟踪的软链——拷贝语义会实体化
// 目标内容，基线集排除）。
var (
	generatedPaths = []string{"modules/modules.go"}
	derivedPaths   = []string{"go.mod", "go.sum"}
	cloneExcluded  = []string{".ai-docs"}
)

// SyncPlan 同步执行计划（路径集，正斜杠、相对仓根）。
type SyncPlan struct {
	Copies    []string // 克隆树 → 市场树 覆盖清单（基线类）
	Deletions []string // 市场树删除清单（基线命名空间内多出）
	Generated []string // 恒 ["modules/modules.go"]——走 regen 不走拷贝
	Derived   []string // 恒 ["go.mod", "go.sum"]——拷贝后 tidy 适配
}

// Classify 四分类集运算（纯函数、无文件系统访问）。violations 非空时
// 调用方必须中止（硬安全不变量——封死 overlay 清单损坏导致市场模块被
// 静默删除的路径）：
//  1. 删除候选含 modules/ 前缀 → 市场模块命名空间受保护
//  2. overlay 声明悬空（未命中任何市场跟踪文件）
//  3. modules/ 下存在未声明的市场自有树（不在克隆集、未被 overlay 命中）
func Classify(marketTracked, cloneTracked []string, meta *MarketMeta) (plan SyncPlan, violations []string) {
	var overlay []string
	if meta != nil {
		overlay = meta.Overlay
	}
	overlayHit := func(path string) bool {
		for _, entry := range overlay {
			if path == entry || strings.HasPrefix(path, entry+"/") {
				return true
			}
		}
		return false
	}

	// Copies = cloneTracked − overlay 命中 − 生成 − 派生 − 排除
	for _, p := range cloneTracked {
		if overlayHit(p) || slices.Contains(generatedPaths, p) ||
			slices.Contains(derivedPaths, p) || slices.Contains(cloneExcluded, p) {
			continue
		}
		plan.Copies = append(plan.Copies, p)
	}

	// Deletions = marketTracked − cloneTracked − overlay 命中 − 生成 − 派生
	//   − 元数据 − 排除；modules/ 前缀项剔除并计违例
	for _, p := range marketTracked {
		if slices.Contains(cloneTracked, p) {
			continue
		}
		if overlayHit(p) || slices.Contains(generatedPaths, p) ||
			slices.Contains(derivedPaths, p) || p == metaFile || slices.Contains(cloneExcluded, p) {
			continue
		}
		if strings.HasPrefix(p, "modules/") {
			violations = append(violations,
				"市场模块命名空间受保护，绝不经基线同步删除: "+p,
				"modules/ 下存在未声明的市场自有树: "+p)
			continue
		}
		plan.Deletions = append(plan.Deletions, p)
	}

	// overlay 悬空检测（声明与市场树双向存在断言的声明侧）
	for _, entry := range overlay {
		hit := slices.ContainsFunc(marketTracked, func(p string) bool {
			return p == entry || strings.HasPrefix(p, entry+"/")
		})
		if !hit {
			violations = append(violations, "overlay 声明悬空: "+entry)
		}
	}

	sort.Strings(plan.Copies)
	sort.Strings(plan.Deletions)
	plan.Generated = generatedPaths
	plan.Derived = derivedPaths
	return plan, violations
}
