package tmplup

import (
	"sort"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// decisionOf 从分类结果取单路径决策。
func decisionOf(t *testing.T, cls Classification, path string) FileDecision {
	t.Helper()
	for _, d := range cls.Decisions {
		if d.Path == path {
			return d
		}
	}
	t.Fatalf("缺决策 %s（共 %d 条）", path, len(cls.Decisions))
	return FileDecision{}
}

// TestClassifyQuadrants 八象限逐象限动作断言（字节级三方判等）。
func TestClassifyQuadrants(t *testing.T) {
	base := map[string]string{
		"q1.go":  "b", // Q1 三方全有 ours==base → 接收
		"q2.go":  "b", // Q2 三方全有 ours≠base → 判脏
		"q3a.go": "b", // Q3 base+ours(==base) target 无 → 同步删除
		"q3b.go": "b", // Q3 base+ours(≠base) target 无 → 报告保留
		"q4.go":  "b", // Q4 base+target 有 ours 无 → 跳过不复活
		"q5.go":  "b", // Q5 双方皆删 → 无操作
	}
	ours := map[string]string{
		"q1.go":  "b",
		"q2.go":  "ours",
		"q3a.go": "b",
		"q3b.go": "ours",
		"q6.go":  "ours", // Q6 撞名（base 无 ours+target 有）→ 判脏人工
		"q7.go":  "ours", // Q7 使用者自有新文件 → 保留报告
	}
	target := map[string]string{
		"q1.go": "t",
		"q2.go": "t",
		"q4.go": "t",
		"q6.go": "t",
		"q8.go": "t", // Q8 上游新增 → 接收
	}
	cls := Classify(base, ours, target, ClassifyOptions{})
	cases := []struct {
		path   string
		action Action
	}{
		{"q1.go", ActReceive},
		{"q2.go", ActDirty},
		{"q3a.go", ActDelete},
		{"q3b.go", ActKeep},
		{"q4.go", ActSkip},
		{"q6.go", ActDirty},
		{"q7.go", ActKeep},
		{"q8.go", ActReceive},
	}
	for _, c := range cases {
		if got := decisionOf(t, cls, c.path); got.Action != c.action {
			t.Fatalf("%s action = %v, want %v", c.path, got.Action, c.action)
		}
	}
	// Q5 双方皆删：无操作不入决策集（无报告价值）
	for _, d := range cls.Decisions {
		if d.Path == "q5.go" {
			t.Fatalf("Q5 不应入决策集: %+v", d)
		}
	}
}

// TestClassifyStructuralExcluded 结构化特例不进文件决策（go.mod/go.sum/
// 清单走专用合并与重生成）。
func TestClassifyStructuralExcluded(t *testing.T) {
	base := map[string]string{"go.mod": "b", "modules/modules.go": "b"}
	ours := map[string]string{"go.mod": "o", "modules/modules.go": "o"}
	target := map[string]string{"go.mod": "t", "modules/modules.go": "t"}
	cls := Classify(base, ours, target, ClassifyOptions{})
	for _, d := range cls.Decisions {
		if d.Path == "go.mod" || d.Path == "go.sum" || d.Path == "modules/modules.go" {
			t.Fatalf("结构化特例不应入文件决策: %+v", d)
		}
	}
	if len(cls.Decisions) != 0 {
		t.Fatalf("本例应零决策, 实得 %v", cls.Decisions)
	}
}

// TestClassifyMarketMarkedFirst 两级判据之一：市场标记优先——标记模块整树
// overlay 永不触碰（上游同名模板模块也不动）。
func TestClassifyMarketMarkedFirst(t *testing.T) {
	markPath := "modules/rbac/" + addmod.ModuleMarkFile
	ours := map[string]string{
		markPath:                 "x",
		"modules/rbac/module.go": "ours",
		"modules/mine/module.go": "mine",
	}
	target := map[string]string{
		"modules/rbac/module.go": "t", // 上游撞名也 overlay
	}
	cls := Classify(map[string]string{}, ours, target, ClassifyOptions{})
	for _, d := range cls.Decisions {
		if d.Path == "modules/rbac/module.go" {
			t.Fatalf("市场标记模块文件不应入决策: %+v", d)
		}
	}
	// 市场标记模块与自建模块（上游无）都属 overlay 永不触碰
	if !contains(cls.OverlayModules, "rbac") || !contains(cls.OverlayModules, "mine") {
		t.Fatalf("overlay 集应含 rbac 与 mine: %v", cls.OverlayModules)
	}
	if len(cls.OverlayModules) != 2 {
		t.Fatalf("overlay 集应恰 2 项: %v", cls.OverlayModules)
	}
}

// TestClassifyTemplateModuleSet 两级判据之二：base ∪ target 同名 = 模板
// 模块（上游退役模块不被误判为使用者自建——删除传播可达）。
func TestClassifyTemplateModuleSet(t *testing.T) {
	base := map[string]string{
		"modules/oldmod/module.go": "b", // 上游退役（target 无）
		"modules/keep/module.go":   "b",
	}
	ours := map[string]string{
		"modules/oldmod/module.go": "b", // ==base → Q3 删除传播
		"modules/keep/module.go":   "b",
		"modules/mine/module.go":   "mine", // 使用者自建
	}
	target := map[string]string{
		"modules/keep/module.go": "t",
	}
	cls := Classify(base, ours, target, ClassifyOptions{})
	if d := decisionOf(t, cls, "modules/oldmod/module.go"); d.Action != ActDelete {
		t.Fatalf("退役模块应删除传播, 实得 %v", d.Action)
	}
	if d := decisionOf(t, cls, "modules/keep/module.go"); d.Action != ActReceive {
		t.Fatalf("保留模块应接收, 实得 %v", d.Action)
	}
	if !contains(cls.OverlayModules, "mine") {
		t.Fatalf("自建模块应 overlay: %v", cls.OverlayModules)
	}
	if !contains(cls.TemplateModules, "oldmod") || !contains(cls.TemplateModules, "keep") {
		t.Fatalf("模板模块集应含 base∪target: %v", cls.TemplateModules)
	}
}

// TestClassifyNewModuleBootstrap 新增模板模块：标准流程接收+regen 集成；
// 自举流程默认跳过（不复活优先）。
func TestClassifyNewModuleBootstrap(t *testing.T) {
	target := map[string]string{
		"modules/notify/module.go": "t",
	}
	ours := map[string]string{"internal/a.go": "x"}

	std := Classify(map[string]string{}, ours, target, ClassifyOptions{})
	if d := decisionOf(t, std, "modules/notify/module.go"); d.Action != ActReceive {
		t.Fatalf("标准流程新模块应接收, 实得 %v", d.Action)
	}
	if len(std.NewTemplateModules) != 1 || std.NewTemplateModules[0] != "notify" {
		t.Fatalf("新模板模块集: %v", std.NewTemplateModules)
	}

	boot := Classify(nil, ours, target, ClassifyOptions{Bootstrap: true})
	if d := decisionOf(t, boot, "modules/notify/module.go"); d.Action != ActSkip {
		t.Fatalf("自举流程新模块应跳过（不复活优先）, 实得 %v", d.Action)
	}
}

// TestClassifyRetiredModuleOursMissing 使用者删过的模板模块（标准流程）：
// 上游又有变更也不复活。
func TestClassifyRetiredModuleOursMissing(t *testing.T) {
	base := map[string]string{"modules/oldmod/module.go": "b"}
	target := map[string]string{"modules/oldmod/module.go": "t"}
	cls := Classify(base, map[string]string{}, target, ClassifyOptions{})
	if d := decisionOf(t, cls, "modules/oldmod/module.go"); d.Action != ActSkip {
		t.Fatalf("已删模块不复活, 实得 %v", d.Action)
	}
}

// TestClassifyBootstrapOursOnlyKept 自举：ours-only 平台壳文件保留
// （不可区分「自有新文件」与「上游已删」，不误删优先）。
func TestClassifyBootstrapOursOnlyKept(t *testing.T) {
	ours := map[string]string{"internal/own.go": "x"}
	cls := Classify(nil, ours, map[string]string{}, ClassifyOptions{Bootstrap: true})
	if d := decisionOf(t, cls, "internal/own.go"); d.Action != ActKeep {
		t.Fatalf("自举 ours-only 应保留, 实得 %v", d.Action)
	}
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// sortedPaths 决策路径排序（快照断言辅助）。
func sortedPaths(cls Classification) []string {
	out := make([]string, 0, len(cls.Decisions))
	for _, d := range cls.Decisions {
		out = append(out, d.Path)
	}
	sort.Strings(out)
	return out
}
