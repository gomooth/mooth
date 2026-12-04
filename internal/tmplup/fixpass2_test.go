package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fix#7 TestDryRunReportsDirty 判脏仓预演：报告列明判脏文件（不是全零）。
func TestDryRunReportsDirty(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal // user\n", // 判脏
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	if !strings.Contains(out, "internal/a.go") {
		t.Fatalf("预演报告应列判脏文件:\n%s", out)
	}
	if !strings.Contains(out, "判脏") {
		t.Fatalf("预演报告应含判脏字样:\n%s", out)
	}
	// 预演零写盘
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal // user\n" {
		t.Fatalf("预演不应写盘: %q", got)
	}
}

// Fix#9 TestReportCounts 报告计数语义：判脏（翻转后）与 Q3/Q7 保留分开
// 计数；Q4 不复活模块标注跳过。
func TestReportCounts(t *testing.T) {
	cls := Classification{
		Decisions: []FileDecision{
			{"q2.go", ActKeep, Q2},  // 判脏翻转为保留
			{"q3b.go", ActKeep, Q3}, // 上游删除但用户改过 → 保留
			{"q7.go", ActKeep, Q7},  // 用户自有新文件 → 保留
			{"q4.go", ActSkip, Q4},  // 已删不复活
		},
		NewTemplateModules: []string{"retiredmod"},
	}
	res := ApplyResult{RegenModules: []string{"keep"}}
	var sb strings.Builder
	writeReport(&sb, cls, res, false, false, []string{"q2.go"})
	out := sb.String()
	if !strings.Contains(out, "判脏 1") {
		t.Fatalf("判脏计数应按翻转清单:\n%s", out)
	}
	if !strings.Contains(out, "保留 2") {
		t.Fatalf("保留计数应为 Q3/Q7:\n%s", out)
	}
	if !strings.Contains(out, "跳过") || !strings.Contains(out, "retiredmod") {
		t.Fatalf("Q4 模块应标注跳过不复活:\n%s", out)
	}
}

// Fix#11 TestDryRunReportOnDisk 预演报告也落盘（留痕纪律）。
func TestDryRunReportOnDisk(t *testing.T) {
	up := buildUpstream(t, 1)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
	})
	if err := Upgrade(repo, Options{Source: up, DryRun: true, Yes: true}); err != nil {
		t.Fatal(err)
	}
	logs, err := os.ReadDir(filepath.Join(repo, "storage", "logs"))
	if err != nil || len(logs) == 0 {
		t.Fatalf("预演报告应落盘: %v %v", logs, err)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "storage", "logs", logs[0].Name()))
	if !strings.Contains(string(data), "预演") {
		t.Fatalf("落盘内容应为预演报告:\n%s", string(data))
	}
}

// Fix#12 TestBootstrapLocalSourceDirtyHint 本地源含未提交变更：报告提示
// target 含源仓工作树实况。
func TestBootstrapLocalSourceDirtyHint(t *testing.T) {
	up := buildUpstream(t, 2)
	// 源仓未提交变更
	os.WriteFile(filepath.Join(up, "internal/dirty.go"), []byte("package internal\n"), 0o644)

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Yes: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "未提交") {
		t.Fatalf("本地源 dirty 应提示:\n%s", report.String())
	}
}

// Fix#12 TestBootstrapLocalSourceShaShaConsistent 本地源自举：origin 的
// sha 与实际检出树一致（rev-parse 实证，非两步漂移值）。
func TestBootstrapLocalSourceShaShaConsistent(t *testing.T) {
	up := buildUpstream(t, 2)
	head := gitHeadOf(t, up)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
	})
	if err := Upgrade(repo, Options{Source: up, Yes: true}); err != nil {
		t.Fatal(err)
	}
	o, found, _ := ReadOrigin(repo)
	if !found || o.SHA != head {
		t.Fatalf("origin sha 应与源 HEAD 一致: %s vs %s", o.SHA, head)
	}
}
