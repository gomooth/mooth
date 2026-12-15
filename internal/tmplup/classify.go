package tmplup

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
)

// Action 单文件升级动作（八象限决策的输出）。
type Action int

const (
	ActReceive Action = iota + 1 // 机械替换为 target（Q1 上游改过 / Q8）
	ActDirty                     // 本地与上游都改过 → 判脏闸（Q2 / Q6）
	ActDelete                    // 上游删除且未改动 → 同步删除（Q3-ours==base）
	ActKeep                      // 保留 ours 并报告（Q2 仅本地改 / Q3-≠base / Q7）
	ActSkip                      // 跳过并报告（Q4 不复活 / 自举新模块）
	ActMerged                    // 三方合并已写盘（内容=合并结果，Apply 不再覆盖）
	ActNone                      // 无操作（Q5 / Q1 双边未改）
)

func (a Action) String() string {
	switch a {
	case ActReceive:
		return "接收"
	case ActDirty:
		return "判脏"
	case ActDelete:
		return "删除"
	case ActKeep:
		return "保留"
	case ActSkip:
		return "跳过"
	case ActMerged:
		return "合并"
	case ActNone:
		return "无操作"
	}
	return fmt.Sprintf("Action(%d)", int(a))
}

// Quadrant 三方八象限编号（诊断与报告口径，对齐设计文档矩阵）。
type Quadrant int

const (
	Q1 Quadrant = iota + 1 // base 有 ours==base target 有
	Q2                     // base 有 ours≠base target 有
	Q3                     // base 有 ours 有 target 无
	Q4                     // base 有 ours 无 target 有
	Q5                     // base 有 ours 无 target 无
	Q6                     // base 无 ours 有 target 有
	Q7                     // base 无 ours 有 target 无
	Q8                     // base 无 ours 无 target 有
)

func (q Quadrant) String() string { return fmt.Sprintf("Q%d", int(q)) }

// FileDecision 单文件决策（路径为斜杠相对路径）。
type FileDecision struct {
	Path   string
	Action Action
	Q      Quadrant
}

// ClassifyOptions 分类选项：Bootstrap = 首跑自举模式（base 缺位，差异
// 来源不可区分——新模板模块默认跳过而非接收，不复活优先）。
type ClassifyOptions struct {
	Bootstrap bool
}

// Classification 三方分类结果：文件决策 + 模块归属三集 + 本地改动保留清单。
type Classification struct {
	Decisions          []FileDecision
	OverlayModules     []string // 永不触碰（市场标记优先 / 使用者自建）
	TemplateModules    []string // 模板模块（base ∪ target 同名并集）
	NewTemplateModules []string // target 有 ours 无的模板模块（报告突出/自举跳过）
	KeptLocal          []string // 本地改过而上游未改的文件（保留本地版，不判脏）
	ProjectOwned       []string // 因项目权威而保留本地的路径（见 ownership.go）
	ProjectOwnedStale  []string // 项目权威且上游本版也改过（不含 CHANGELOG.md）
}

// structuralPaths 结构化特例：不走字节级八象限（专用合并或重生成）。
var structuralPaths = map[string]bool{
	"go.mod":             true,
	"go.sum":             true,
	"modules/modules.go": true, // 走 regen（双写消解）
}

// Classify 三方字节级分类。文件级只对上游改过的文件动作：本地未改则
// 接收、本地改过则判脏；上游未改的文件不接收也不判脏（本地未改无操作、
// 本地改过保留）。以上只对 base、ours、target 三方都在的文件成立；
// 有一方缺失的文件（上游已删、使用者已删、上游新增、没有基线）各走
// 各的分支，见 decide。模块归属两级判据（先级高者胜）：
//  1. 市场标记优先——modules/<name>/ 下有装时基线或市场声明标记 → 整树
//     overlay 永不触碰（上游同名模板模块也不动，--force 亦不越过）；
//  2. base ∪ target 同名 = 模板模块（上游退役模块不被误判为自建，删除
//     传播可达）；两树皆无 = 使用者自建 → overlay。
func Classify(base, ours, target map[string]string, opts ClassifyOptions) Classification {
	marketMarked := map[string]bool{}
	for p := range ours {
		if name, ok := moduleNameOf(p); ok {
			if strings.HasSuffix(p, "/"+addmod.BaselineFile) || strings.HasSuffix(p, "/"+addmod.ModuleMarkFile) {
				marketMarked[name] = true
			}
		}
	}
	templateSet := map[string]bool{}
	for _, tree := range []map[string]string{base, target} {
		for p := range tree {
			if name, ok := moduleNameOf(p); ok {
				templateSet[name] = true
			}
		}
	}

	cls := Classification{}
	overlaySeen := map[string]bool{}
	templateSeen := map[string]bool{}
	newModuleSeen := map[string]bool{}

	// 模块归属先归集（目录级决策），文件级八象限后算
	oursModules := map[string]bool{}
	for p := range ours {
		if name, ok := moduleNameOf(p); ok {
			oursModules[name] = true
		}
	}

	paths := map[string]bool{}
	for _, tree := range []map[string]string{base, ours, target} {
		for p := range tree {
			paths[p] = true
		}
	}

	for p := range paths {
		if structuralPaths[p] {
			continue
		}
		if name, ok := moduleNameOf(p); ok {
			if marketMarked[name] {
				if !overlaySeen[name] {
					overlaySeen[name] = true
					cls.OverlayModules = append(cls.OverlayModules, name)
				}
				continue
			}
			if !templateSet[name] {
				if !overlaySeen[name] {
					overlaySeen[name] = true
					cls.OverlayModules = append(cls.OverlayModules, name)
				}
				continue
			}
			if !templateSeen[name] {
				templateSeen[name] = true
				cls.TemplateModules = append(cls.TemplateModules, name)
			}
			if !oursModules[name] && !newModuleSeen[name] {
				newModuleSeen[name] = true
				cls.NewTemplateModules = append(cls.NewTemplateModules, name)
			}
		}
		d := decide(base, ours, target, p, opts)
		if d.Action == ActNone {
			continue
		}
		cls.Decisions = append(cls.Decisions, d)
	}

	sort.Strings(cls.OverlayModules)
	sort.Strings(cls.TemplateModules)
	sort.Strings(cls.NewTemplateModules)
	sort.Slice(cls.Decisions, func(i, j int) bool {
		return cls.Decisions[i].Path < cls.Decisions[j].Path
	})
	// 本地改动保留清单取自已排序的决策集（仅本地改过的 Q2 文件）
	for _, d := range cls.Decisions {
		if d.Action == ActKeep && d.Q == Q2 {
			cls.KeptLocal = append(cls.KeptLocal, d.Path)
		}
	}
	return cls
}

// decide 单路径八象限判定。
func decide(base, ours, target map[string]string, p string, opts ClassifyOptions) FileDecision {
	b, inBase := base[p]
	o, inOurs := ours[p]
	t, inTarget := target[p]
	switch {
	case inBase && inOurs && inTarget:
		// 判脏看双边：上游未改（target==base）就没有可接收或可合并的内容——
		// 本地也没改则无操作，本地改过则原样保留、不进判脏闸。
		switch {
		case o == b && t == b:
			return FileDecision{p, ActNone, Q1}
		case o == b:
			return FileDecision{p, ActReceive, Q1}
		case t == b:
			return FileDecision{p, ActKeep, Q2}
		case o == t:
			// 双边改成了相同内容：没有可接收的差异，也没有要取舍的本地改动
			return FileDecision{p, ActNone, Q2}
		}
		return FileDecision{p, ActDirty, Q2}
	case inBase && inOurs && !inTarget:
		if o == b {
			return FileDecision{p, ActDelete, Q3}
		}
		return FileDecision{p, ActKeep, Q3}
	case inBase && !inOurs && inTarget:
		return FileDecision{p, ActSkip, Q4}
	case inBase && !inOurs && !inTarget:
		return FileDecision{p, ActNone, Q5}
	case !inBase && inOurs && inTarget:
		// 自举（base 缺位）：共有文件按内容判——相等无动作、差异接收
		//（「未拒绝全接收」拍板；区分不了改动来源，接收是保守对齐方向）。
		// 标准流程才判脏（base 在，差异必来自使用者）。
		if opts.Bootstrap {
			if o == t {
				return FileDecision{p, ActNone, Q6}
			}
			return FileDecision{p, ActReceive, Q6}
		}
		return FileDecision{p, ActDirty, Q6}
	case !inBase && inOurs && !inTarget:
		return FileDecision{p, ActKeep, Q7}
	case !inBase && !inOurs && inTarget:
		// Q8 上游新增：标准流程接收；自举流程对「使用者树整模块缺失」的
		// 文件降级跳过（不复活优先——无法区分「删过」与「新增」）
		_, _ = t, o // Q8 不读内容，仅存在性
		if opts.Bootstrap {
			if name, ok := moduleNameOf(p); ok && !hasModule(ours, name) {
				return FileDecision{p, ActSkip, Q8}
			}
		}
		return FileDecision{p, ActReceive, Q8}
	}
	return FileDecision{p, ActNone, Q5}
}

// moduleNameOf 路径形如 modules/<name>/... 时返回模块名。
func moduleNameOf(p string) (string, bool) {
	dir, rest := path.Split(p)
	parts := strings.Split(strings.TrimSuffix(dir, "/"), "/")
	if len(parts) >= 2 && parts[0] == "modules" && rest != "" {
		return parts[1], true
	}
	return "", false
}

// hasModule 树中是否存在 modules/<name>/ 下任何文件。
func hasModule(tree map[string]string, name string) bool {
	prefix := "modules/" + name + "/"
	for p := range tree {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
