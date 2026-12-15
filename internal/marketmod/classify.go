package marketmod

import (
	"slices"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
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
//  1. 删除候选含 modules/ 前缀 → 市场模块命名空间受保护；唯一例外：
//     上游仍在的出厂模块目录内的文件放行（上游自己删掉的基线内容）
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

	// Copies = cloneTracked − overlay 命中 − 生成 − 派生 − 排除 − 市场自有
	//   （.mooth/.gitignore——见 marketOwnedExempt 注释）
	for _, p := range cloneTracked {
		if overlayHit(p) || slices.Contains(generatedPaths, p) ||
			slices.Contains(derivedPaths, p) || slices.Contains(cloneExcluded, p) ||
			marketOwnedExempt(p) {
			continue
		}
		plan.Copies = append(plan.Copies, p)
	}

	// Deletions = marketTracked − cloneTracked − overlay 命中 − 生成 − 派生
	//   − 元数据（新旧两代落点——旧布局市场仓迁移前照常同步）− 排除 −
	//   市场自有；modules/ 前缀项两类：上游仍在的出厂模块目录内的文件放行
	//   删除（上游自己删掉的基线内容），其余计违例
	upstreamModules := upstreamModuleDirs(cloneTracked)
	for _, p := range marketTracked {
		if slices.Contains(cloneTracked, p) {
			continue
		}
		if overlayHit(p) || slices.Contains(generatedPaths, p) ||
			slices.Contains(derivedPaths, p) || p == metaFile || p == moothpaths.LegacyMetaFile ||
			slices.Contains(cloneExcluded, p) || marketOwnedExempt(p) {
			continue
		}
		if strings.HasPrefix(p, "modules/") {
			if name, ok := moduleDirOf(p); ok && upstreamModules[name] {
				plan.Deletions = append(plan.Deletions, p)
				continue
			}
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

// upstreamModuleDirs 克隆跟踪集里仍存在的出厂模块目录名——modules/<名>/
// 下至少一个跟踪文件（git 跟踪集以文件为单位，目录存在即有文件在册）。
// 路径解析复用 moduleDirOf，两处不各写一遍。
func upstreamModuleDirs(cloneTracked []string) map[string]bool {
	dirs := make(map[string]bool)
	for _, p := range cloneTracked {
		if name, ok := moduleDirOf(p); ok {
			dirs[name] = true
		}
	}
	return dirs
}

// marketOwnedExempt 市场自有件的硬排除（拷贝与删除计划均不触碰）：.mooth/
// .gitignore 白名单是市场侧财产，内容放行的是市场自留落点（index/market/
// layout），与模板仓侧同名文件的放行面不同。排除不随 overlay 时机摆动——
// 旧布局市场迁移前 overlay 还没补上这条目，此时分类若把它当基线文件拷贝，
// 迁移刚落的市场白名单会被模板版覆盖，市场自留件反被忽略、迁移提交的
// git add 直接被拒。
func marketOwnedExempt(p string) bool {
	return p == gitignoreFile
}

// moduleDirOf 删除候选所属的出厂模块目录名——仅当候选是 modules/<名>/
// 下的文件段；目录项 modules/<名> 本身不算（整目录删除按保护规则处理，
// 不走放行分支）。命中时返回模块名。
func moduleDirOf(p string) (string, bool) {
	rest, ok := strings.CutPrefix(p, "modules/")
	if !ok {
		return "", false
	}
	name, file, hasFile := strings.Cut(rest, "/")
	if !hasFile || file == "" {
		return "", false
	}
	return name, true
}
