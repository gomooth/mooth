package tmplup

import (
	"strings"
	"testing"
)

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

// goModFixture 矩阵测试三方树共用的 go.mod 内容（压掉噪声决策）。
const goModFixture = "module server-api\n\ngo 1.27\n"

// TestAutoMergeAppendFriendlyMatrix autoMergeAppendFriendly 的决策改写矩阵
// （直接驱动，补端到端够不到的分支）：ActDirty 有 base 合净翻 ActMerged、
// 冲突（含冲突数>0）保持 ActDirty；ActDirty 无 base 保留本地记 noBase；
// 自举 Q6 差异接收不整文件覆盖本地（ActKeep+noBase）；自举 Q8 上游新增
// 照常接收；非追加友好路径不触碰。
func TestAutoMergeAppendFriendlyMatrix(t *testing.T) {
	t.Run("有base合净", func(t *testing.T) {
		repo := buildUser(t, map[string]string{".gitignore": "bin/\n*.log\nlocal\n"})
		baseDir, targetDir := t.TempDir(), t.TempDir()
		mkTree(t, baseDir, map[string]string{".gitignore": "bin/\n*.log\n", "go.mod": goModFixture})
		mkTree(t, targetDir, map[string]string{".gitignore": "bin/\ndist/\n*.log\n", "go.mod": goModFixture})
		cls := Classify(
			map[string]string{".gitignore": "bin/\n*.log\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "bin/\n*.log\nlocal\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "bin/\ndist/\n*.log\n", "go.mod": goModFixture},
			ClassifyOptions{},
		)
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, baseDir, targetDir, &cls, false, true)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActMerged {
			t.Fatalf(".gitignore action = %v, want 合并", d.Action)
		}
		assertStringSlice(t, merged, []string{".gitignore"}, "merged")
		if len(conflicted)+len(noBase) > 0 {
			t.Fatalf("合净不应有冲突或无基线记录: %v %v", conflicted, noBase)
		}
		if got := readTree(t, repo)[".gitignore"]; got != "bin/\ndist/\n*.log\nlocal\n" {
			t.Fatalf("合并结果应两边都在, 实得:\n%s", got)
		}
	})

	t.Run("有base冲突", func(t *testing.T) {
		repo := buildUser(t, map[string]string{".gitignore": "bin-local/\n*.log\n"})
		baseDir, targetDir := t.TempDir(), t.TempDir()
		mkTree(t, baseDir, map[string]string{".gitignore": "bin/\n*.log\n", "go.mod": goModFixture})
		mkTree(t, targetDir, map[string]string{".gitignore": "bin-upstream/\n*.log\n", "go.mod": goModFixture})
		cls := Classify(
			map[string]string{".gitignore": "bin/\n*.log\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "bin-local/\n*.log\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "bin-upstream/\n*.log\n", "go.mod": goModFixture},
			ClassifyOptions{},
		)
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, baseDir, targetDir, &cls, false, true)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActDirty {
			t.Fatalf("冲突应保持判脏, 实得 %v", d.Action)
		}
		assertStringSlice(t, conflicted, []string{".gitignore"}, "conflicted")
		if len(merged)+len(noBase) > 0 {
			t.Fatalf("冲突不应有合净或无基线记录: %v %v", merged, noBase)
		}
		// mergeFile 执行形态把冲突标记就地写进本地文件（mergeFile 既有契约）；
		// 拷回合并前本地版是编排层职责，端到端由 TestAutoMergeGitignoreConflict 实证
		if got := readTree(t, repo)[".gitignore"]; !strings.Contains(got, "<<<<<<<") {
			t.Fatalf("执行形态冲突应留标记在文件里, 实得:\n%s", got)
		}
	})

	t.Run("无base判脏保留本地", func(t *testing.T) {
		repo := buildUser(t, map[string]string{".gitignore": "local\n"})
		cls := Classify(nil,
			map[string]string{".gitignore": "local\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "up\n", "go.mod": goModFixture},
			ClassifyOptions{Bootstrap: true},
		)
		// 防御分支：自举对拍产不出 ActDirty（Q6 是差异接收），手工构造
		// base 缺位的判脏形态验证兜底
		for i := range cls.Decisions {
			if cls.Decisions[i].Path == ".gitignore" {
				cls.Decisions[i].Action = ActDirty
			}
		}
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, "", t.TempDir(), &cls, false, false)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActKeep {
			t.Fatalf("无 base 应保留本地, 实得 %v", d.Action)
		}
		assertStringSlice(t, noBase, []string{".gitignore"}, "noBase")
		if len(merged)+len(conflicted) > 0 {
			t.Fatalf("无 base 不应合并: %v %v", merged, conflicted)
		}
		if got := readTree(t, repo)[".gitignore"]; got != "local\n" {
			t.Fatalf("文件应原样, 实得 %q", got)
		}
	})

	t.Run("自举Q6不覆盖本地", func(t *testing.T) {
		repo := buildUser(t, map[string]string{".gitignore": "local\n"})
		cls := Classify(nil,
			map[string]string{".gitignore": "local\n", "go.mod": goModFixture},
			map[string]string{".gitignore": "up\n", "go.mod": goModFixture},
			ClassifyOptions{Bootstrap: true},
		)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActReceive || d.Q != Q6 {
			t.Fatalf("夹具应产出 Q6 差异接收, 实得 %v %s", d.Action, d.Q)
		}
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, "", t.TempDir(), &cls, false, false)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActKeep {
			t.Fatalf("自举差异接收应保留本地, 实得 %v", d.Action)
		}
		assertStringSlice(t, noBase, []string{".gitignore"}, "noBase")
		if len(merged)+len(conflicted) > 0 {
			t.Fatalf("不应有合并: %v %v", merged, conflicted)
		}
		if got := readTree(t, repo)[".gitignore"]; got != "local\n" {
			t.Fatalf("文件应原样, 实得 %q", got)
		}
	})

	t.Run("自举Q8照常接收", func(t *testing.T) {
		repo := buildUser(t, nil)
		cls := Classify(nil,
			map[string]string{"go.mod": goModFixture},
			map[string]string{".gitignore": "up\n", "go.mod": goModFixture},
			ClassifyOptions{Bootstrap: true},
		)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActReceive || d.Q != Q8 {
			t.Fatalf("夹具应产出 Q8 接收, 实得 %v %s", d.Action, d.Q)
		}
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, "", t.TempDir(), &cls, false, false)
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActReceive {
			t.Fatalf("本地没有的上游新增应照常接收, 实得 %v", d.Action)
		}
		if len(merged)+len(conflicted)+len(noBase) > 0 {
			t.Fatalf("Q8 不进任何清单: %v %v %v", merged, conflicted, noBase)
		}
	})

	t.Run("非追加友好不触碰", func(t *testing.T) {
		repo := buildUser(t, map[string]string{"Makefile": "local\n"})
		baseDir, targetDir := t.TempDir(), t.TempDir()
		mkTree(t, baseDir, map[string]string{"Makefile": "base\n", ".gitignore": "b\n", "go.mod": goModFixture})
		mkTree(t, targetDir, map[string]string{"Makefile": "up\n", ".gitignore": "b2\n", "go.mod": goModFixture})
		cls := Classify(
			map[string]string{"Makefile": "base\n", ".gitignore": "b\n", "go.mod": goModFixture},
			map[string]string{"Makefile": "local\n", ".gitignore": "b\n", "go.mod": goModFixture},
			map[string]string{"Makefile": "up\n", ".gitignore": "b2\n", "go.mod": goModFixture},
			ClassifyOptions{},
		)
		merged, conflicted, noBase := autoMergeAppendFriendly(repo, baseDir, targetDir, &cls, false, true)
		if d := decisionOf(t, cls, "Makefile"); d.Action != ActDirty {
			t.Fatalf("平台权威判脏不应被触碰, 实得 %v", d.Action)
		}
		if d := decisionOf(t, cls, ".gitignore"); d.Action != ActReceive {
			t.Fatalf("本地未改的追加友好文件应照常接收, 实得 %v", d.Action)
		}
		if len(merged)+len(conflicted)+len(noBase) > 0 {
			t.Fatalf("平台权威与接收动作不进任何清单: %v %v %v", merged, conflicted, noBase)
		}
	})
}
