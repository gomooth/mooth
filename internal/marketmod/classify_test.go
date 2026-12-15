package marketmod

import (
	"slices"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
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

func TestClassifyAllowsUpstreamDeletionInFactoryModule(t *testing.T) {
	// 上游自己删掉的出厂模块文件（如模板升级删除 modules/account/a_test.go）
	// 随基线放行删除——市场仓同步不再被卡住
	meta := &MarketMeta{Overlay: []string{}}
	clone := []string{"main.go", "modules/account/module.go", "modules/modules.go", "go.mod"}
	market := []string{"main.go", "modules/account/module.go",
		"modules/account/service/user.go", "modules/account/a_test.go",
		"modules/modules.go", "go.mod"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("上游仍在的出厂模块内删除应零违例: %v", violations)
	}
	if !slices.Contains(plan.Deletions, "modules/account/a_test.go") {
		t.Errorf("上游已删的出厂模块文件应入删除集: %v", plan.Deletions)
	}
	// 模块目录内的整棵子树（service/）同样逐文件放行
	if !slices.Contains(plan.Deletions, "modules/account/service/user.go") {
		t.Errorf("模块目录内子树的文件应一并入删除集: %v", plan.Deletions)
	}
	if len(plan.Deletions) != 2 {
		t.Errorf("删除集应恰含出厂模块内两个文件: %v", plan.Deletions)
	}
}

func TestClassifyStillProtectsOverlayAndUnknownModule(t *testing.T) {
	meta := &MarketMeta{Overlay: []string{"modules/rbac"}}

	t.Run("overlay命中路径静默保留", func(t *testing.T) {
		// 同步永不触碰市场自有路径：不入删除集、不计违例
		market := []string{"go.mod", "modules/rbac/x.go"}
		clone := []string{"go.mod", "modules/account/module.go"}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 0 {
			t.Errorf("overlay 命中的市场自有树应静默保留: %v", violations)
		}
		if slices.Contains(plan.Deletions, "modules/rbac/x.go") || len(plan.Deletions) != 0 {
			t.Errorf("overlay 路径绝不入删除集: %v", plan.Deletions)
		}
	})

	t.Run("上游已不存在的模块目录计违例", func(t *testing.T) {
		// 未声明的市场自有树：克隆树里没有 modules/ghost/
		// （市场树带一件 rbac 文件命中 overlay，避免悬空违例混入计数）
		market := []string{"go.mod", "modules/rbac/x.go", "modules/ghost/y.go"}
		clone := []string{"go.mod"}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 2 {
			t.Fatalf("未声明的市场自有树应计两条违例: %v", violations)
		}
		if len(plan.Deletions) != 0 {
			t.Errorf("违例形态不得有删除项: %v", plan.Deletions)
		}
	})

	t.Run("上游整体退役的模块目录计违例", func(t *testing.T) {
		// 模板把整个出厂模块退役：整目录删除不放行，宁可中止也不猜
		market := []string{"go.mod", "modules/rbac/x.go",
			"modules/audit/module.go", "modules/audit/userapi/x.go"}
		clone := []string{"go.mod", "modules/account/module.go"}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 4 {
			t.Fatalf("整体退役的模块目录应逐文件计违例: %v", violations)
		}
		if len(plan.Deletions) != 0 {
			t.Errorf("违例形态不得有删除项: %v", plan.Deletions)
		}
	})

	t.Run("目录项本身的删除候选计违例", func(t *testing.T) {
		// git 跟踪集以文件为单位、目录项不会真出现；纯函数边界锁定：
		// modules/<名> 本身不走放行分支
		market := []string{"go.mod", "modules/rbac/x.go", "modules/audit"}
		clone := []string{"go.mod", "modules/audit/module.go"}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 2 {
			t.Fatalf("目录项删除候选应计违例: %v", violations)
		}
		if len(plan.Deletions) != 0 {
			t.Errorf("违例形态不得有删除项: %v", plan.Deletions)
		}
	})
}

func TestClassifyOverlayProtected(t *testing.T) {
	// overlay 清单丢失（空数组）+ 市场树含 rbac——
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
	// .mooth-market 是 mooth 元数据，绝不入删除集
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

func TestClassifyExemptsLegacyMetaFromDeletions(t *testing.T) {
	// 旧落点 .mooth-market.toml 在市场跟踪面、不在克隆面 → 与新落点同享
	// 元数据豁免（未迁移市场仓跑 sync 不得误删元数据）
	meta := &MarketMeta{Overlay: []string{"modules/rbac"}}
	market := []string{"go.mod", moothpaths.LegacyMetaFile, "modules/rbac/module.go"}
	clone := []string{"go.mod"}

	plan, violations := Classify(market, clone, meta)
	if len(violations) != 0 {
		t.Fatalf("旧元数据豁免形态应零违例: %v", violations)
	}
	if slices.Contains(plan.Deletions, moothpaths.LegacyMetaFile) {
		t.Errorf("%s 不得入删除集: %v", moothpaths.LegacyMetaFile, plan.Deletions)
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

func TestClassifyMoothGitignoreMarketOwned(t *testing.T) {
	// .mooth/.gitignore 是市场自有件（白名单五件放行 index/market），不随
	// overlay 时机摆动——旧布局市场迁移前 overlay 未列它，拷贝计划也绝不
	// 触碰：上游带的模板版不得进 Copies，市场版不得进 Deletions
	t.Run("上游侧模板版不入Copies", func(t *testing.T) {
		meta := &MarketMeta{Overlay: []string{"modules/rbac"}}
		clone := []string{"go.mod", "main.go", ".mooth/layout", gitignoreFile}
		market := []string{"go.mod", "main.go", "modules/rbac/x.go"}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 0 {
			t.Fatalf("应零违例: %v", violations)
		}
		if slices.Contains(plan.Copies, gitignoreFile) {
			t.Errorf("市场自有 %s 不得入 Copies: %v", gitignoreFile, plan.Copies)
		}
		if !slices.Contains(plan.Copies, ".mooth/layout") {
			t.Errorf("模板送达件 .mooth/layout 应照常入 Copies: %v", plan.Copies)
		}
	})

	t.Run("市场侧自有版不入Deletions", func(t *testing.T) {
		meta := &MarketMeta{Overlay: []string{}}
		clone := []string{"go.mod", "main.go"}
		market := []string{"go.mod", "main.go", gitignoreFile}

		plan, violations := Classify(market, clone, meta)
		if len(violations) != 0 {
			t.Fatalf("应零违例: %v", violations)
		}
		if slices.Contains(plan.Deletions, gitignoreFile) {
			t.Errorf("市场自有 %s 不得入 Deletions: %v", gitignoreFile, plan.Deletions)
		}
		if len(plan.Deletions) != 0 {
			t.Errorf("本例删除集应为空: %v", plan.Deletions)
		}
	})

	t.Run("overlay声明与否结论一致", func(t *testing.T) {
		clone := []string{gitignoreFile}
		market := []string{gitignoreFile}
		for _, overlay := range [][]string{nil, {}, {gitignoreFile}} {
			plan, violations := Classify(market, clone, &MarketMeta{Overlay: overlay})
			if len(violations) != 0 {
				t.Fatalf("overlay=%v 应零违例: %v", overlay, violations)
			}
			if slices.Contains(plan.Copies, gitignoreFile) || slices.Contains(plan.Deletions, gitignoreFile) {
				t.Errorf("overlay=%v 时 %s 仍不得入计划: copies=%v deletions=%v",
					overlay, gitignoreFile, plan.Copies, plan.Deletions)
			}
		}
	})
}
