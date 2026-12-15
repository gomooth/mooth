package tmplup

import "testing"

// assertStringSlice 断言字符串切片逐项相等（含顺序）。
func assertStringSlice(t *testing.T, got, want []string, label string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
}

// TestOwnershipOf 所有权判定表：精确集合项目权威、.gitignore 追加友好、
// 前缀 .claude/rules/project/ 项目权威，其余平台权威。
func TestOwnershipOf(t *testing.T) {
	cases := []struct {
		path string
		want Ownership
	}{
		{"CHANGELOG.md", OwnProject},
		{"CLAUDE.md", OwnProject},
		{"README.md", OwnProject},
		{"LICENSE.md", OwnProject},
		{".claude/rules/project/x.md", OwnProject},
		{".gitignore", OwnAppend},
		{"Makefile", OwnPlatform},
		{".claude/rules/jwt.md", OwnPlatform},
		{".claude/CLAUDE.md", OwnPlatform},
	}
	for _, c := range cases {
		if got := OwnershipOf(c.path); got != c.want {
			t.Fatalf("OwnershipOf(%s) = %v, want %v", c.path, got, c.want)
		}
	}
}

// TestApplyOwnershipMatrix 项目权威路径的决策改写矩阵：保留/跳过/stale
// 记账/首跑对拍，以及平台权威与追加友好路径不受影响。
func TestApplyOwnershipMatrix(t *testing.T) {
	t.Run("标准流程", func(t *testing.T) {
		base := map[string]string{
			"CHANGELOG.md": "b",
			"CLAUDE.md":    "b",
			"README.md":    "b",
			"LICENSE.md":   "b",
			"Makefile":     "b",
			".gitignore":   "b",
			"app.go":       "b",
		}
		ours := map[string]string{
			"CHANGELOG.md": "local",
			"CLAUDE.md":    "local",
			"README.md":    "local",
			"Makefile":     "ours",
			".gitignore":   "ours",
			"app.go":       "b",
		}
		target := map[string]string{
			"CHANGELOG.md": "up",
			"CLAUDE.md":    "b",
			"README.md":    "up",
			"LICENSE.md":   "up",
			"Makefile":     "b",
			".gitignore":   "b",
			"app.go":       "b",
		}
		cls := Classify(base, ours, target, ClassifyOptions{})
		applyOwnership(&cls, base, ours, target)

		// 上游改过的 README.md：项目权威保留本地
		if d := decisionOf(t, cls, "README.md"); d.Action != ActKeep {
			t.Fatalf("README.md action = %v, want 保留", d.Action)
		}
		// 上游未改的 CLAUDE.md：同样保留本地（项目权威兜底）
		if d := decisionOf(t, cls, "CLAUDE.md"); d.Action != ActKeep {
			t.Fatalf("CLAUDE.md action = %v, want 保留", d.Action)
		}
		// CHANGELOG.md 上游改过：保留但永不进 stale（版本记录本就该上游写）
		if d := decisionOf(t, cls, "CHANGELOG.md"); d.Action != ActKeep {
			t.Fatalf("CHANGELOG.md action = %v, want 保留", d.Action)
		}
		// ours 无 target 有：跳过不复活
		if d := decisionOf(t, cls, "LICENSE.md"); d.Action != ActSkip {
			t.Fatalf("LICENSE.md action = %v, want 跳过", d.Action)
		}
		// 平台权威（Makefile）与追加友好（.gitignore）：决策维持原判
		if d := decisionOf(t, cls, "Makefile"); d.Action != ActKeep {
			t.Fatalf("Makefile action = %v, want 保留（平台权威不改写）", d.Action)
		}
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActKeep {
			t.Fatalf(".gitignore action = %v, want 保留（追加友好不改写）", d.Action)
		}

		assertStringSlice(t, cls.ProjectOwned,
			[]string{"CHANGELOG.md", "CLAUDE.md", "README.md"}, "ProjectOwned")
		assertStringSlice(t, cls.ProjectOwnedStale,
			[]string{"README.md"}, "ProjectOwnedStale")
		// 项目权威的保留不进「本地改动保留」清单；平台权威/追加友好留在其中
		assertStringSlice(t, cls.KeptLocal, []string{".gitignore", "Makefile"}, "KeptLocal")
	})

	t.Run("首跑对拍", func(t *testing.T) {
		ours := map[string]string{
			"README.md": "local",
			"Makefile":  "ours",
		}
		target := map[string]string{
			"README.md":  "up",
			"Makefile":   "t",
			".gitignore": "t",
		}
		cls := Classify(nil, ours, target, ClassifyOptions{Bootstrap: true})
		applyOwnership(&cls, nil, ours, target)

		// base 为空：ours 有的项目权威文件一律保留本地、不产 stale
		if d := decisionOf(t, cls, "README.md"); d.Action != ActKeep {
			t.Fatalf("README.md action = %v, want 保留", d.Action)
		}
		assertStringSlice(t, cls.ProjectOwned, []string{"README.md"}, "ProjectOwned")
		if len(cls.ProjectOwnedStale) != 0 {
			t.Fatalf("首跑对拍不应产 stale, 实得 %v", cls.ProjectOwnedStale)
		}
		// 平台权威/追加友好路径不改写（bootstrap 差异仍按原判接收）
		if d := decisionOf(t, cls, "Makefile"); d.Action != ActReceive {
			t.Fatalf("Makefile action = %v, want 接收（平台权威不改写）", d.Action)
		}
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActReceive {
			t.Fatalf(".gitignore action = %v, want 接收（追加友好不改写）", d.Action)
		}
	})
}
