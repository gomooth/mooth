package marketmod

import (
	"slices"
	"strings"
	"testing"
)

func TestClassifyBaselineCopyDelete(t *testing.T) {
	meta := &MarketMeta{Overlay: []string{"README.md"}}
	clone := []string{"README.md", "main.go", "docs/x.md", "modules/account/module.go",
		"modules/modules.go", "go.mod", "go.sum"}
	market := []string{"README.md", "main.go", "docs/x.md", "docs/old.md",
		"modules/account/module.go", "modules/modules.go", "go.mod", "go.sum"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("常规形态应零违例: %v", violations)
	}
	// 基线文件入 Copies；overlay/生成/派生不入
	for _, want := range []string{"main.go", "docs/x.md", "modules/account/module.go"} {
		if !slices.Contains(plan.Copies, want) {
			t.Errorf("基线 %s 应入 Copies: %v", want, plan.Copies)
		}
	}
	for _, banned := range []string{"README.md", "modules/modules.go", "go.mod", "go.sum"} {
		if slices.Contains(plan.Copies, banned) {
			t.Errorf("%s 不应入 Copies: %v", banned, plan.Copies)
		}
	}
	// 市场侧多出的基线文件入 Deletions
	if !slices.Contains(plan.Deletions, "docs/old.md") || len(plan.Deletions) != 1 {
		t.Errorf("删除集应恰含 docs/old.md: %v", plan.Deletions)
	}
}

func TestClassifyOverlayProtected(t *testing.T) {
	// Review Focus 1：overlay 清单丢失（空数组）+ 市场树含 rbac——
	// 悲剧路径必须被违例拦死，Deletions 绝不含 modules/ 路径
	meta := &MarketMeta{Overlay: []string{}}
	market := []string{"go.mod", "main.go", "modules/rbac/module.go"}
	clone := []string{"go.mod", "main.go", "modules/account/module.go"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 2 {
		t.Fatalf("应产生两条违例（受保护+未声明）: %v", violations)
	}
	sawProtected, sawUndeclared := false, false
	for _, v := range violations {
		if strings.Contains(v, "受保护") {
			sawProtected = true
		}
		if strings.Contains(v, "未声明") {
			sawUndeclared = true
		}
	}
	if !sawProtected || !sawUndeclared {
		t.Fatalf("违例应含受保护与未声明两类: %v", violations)
	}
	for _, d := range plan.Deletions {
		if len(d) >= 8 && d[:8] == "modules/" {
			t.Errorf("modules/ 路径 %s 绝不入删除集: %v", d, plan.Deletions)
		}
	}
	if len(plan.Deletions) != 0 {
		t.Errorf("本例删除集应为空: %v", plan.Deletions)
	}
}

func TestClassifyMetaSelfExempt(t *testing.T) {
	// Review Focus 2：.mooth-market 是 mooth 元数据，绝不入删除集
	meta := &MarketMeta{Overlay: []string{"modules/rbac"}}
	market := []string{"go.mod", metaFile, "modules/rbac/module.go"}
	clone := []string{"go.mod"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("元数据豁免形态应零违例: %v", violations)
	}
	if slices.Contains(plan.Deletions, metaFile) {
		t.Errorf("%s 不得入删除集: %v", metaFile, plan.Deletions)
	}
	if len(plan.Deletions) != 0 {
		t.Errorf("本例删除集应为空: %v", plan.Deletions)
	}
}

func TestClassifyOverlayDangling(t *testing.T) {
	meta := &MarketMeta{Overlay: []string{"modules/ghost", "README.md"}}
	market := []string{"README.md", "go.mod"}
	clone := []string{"go.mod"}

	_, violations := Classify(market, clone, meta)
	if len(violations) != 1 || !strings.Contains(violations[0], "悬空") {
		t.Fatalf("悬空 overlay 应产生一条违例: %v", violations)
	}
}

func TestClassifyGeneratedDerivedBypass(t *testing.T) {
	meta := &MarketMeta{Overlay: []string{}}
	clone := []string{"modules/modules.go", "go.mod", "go.sum", ".ai-docs", "main.go"}
	market := []string{"modules/modules.go", "go.mod", "go.sum", "main.go"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("常规形态应零违例: %v", violations)
	}
	if !slices.Equal(plan.Copies, []string{"main.go"}) {
		t.Errorf("生成/派生/排除类不入 Copies: %v", plan.Copies)
	}
	if !slices.Equal(plan.Generated, []string{"modules/modules.go"}) {
		t.Errorf("生成类恒定: %v", plan.Generated)
	}
	if !slices.Equal(plan.Derived, []string{"go.mod", "go.sum"}) {
		t.Errorf("派生类恒定: %v", plan.Derived)
	}
}

func TestClassifyOverlayPrefixAndClassPrecedence(t *testing.T) {
	// 目录前缀命中子路径（含深层）；生成/派生即便被 overlay 误声明也维持原类
	meta := &MarketMeta{Overlay: []string{"modules/rbac", "go.mod", "modules/modules.go"}}
	clone := []string{"modules/rbac/module.go", "modules/rbac/x/y.go", "go.mod",
		"modules/modules.go", "main.go"}
	market := []string{"modules/rbac/module.go", "modules/rbac/x/y.go", "go.mod",
		"modules/modules.go", "main.go"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("前缀命中形态应零违例: %v", violations)
	}
	if !slices.Equal(plan.Copies, []string{"main.go"}) {
		t.Errorf("overlay 前缀与生成/派生均不入 Copies: %v", plan.Copies)
	}
	if !slices.Equal(plan.Generated, []string{"modules/modules.go"}) {
		t.Errorf("overlay 误声明不得吞生成类: %v", plan.Generated)
	}
	if !slices.Equal(plan.Derived, []string{"go.mod", "go.sum"}) {
		t.Errorf("overlay 误声明不得吞派生类: %v", plan.Derived)
	}
}
