package marketmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCleanSynced(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	report, err := Check(syncOpts(market, &strings.Builder{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PinDivergence) != 0 {
		t.Errorf("刚同步应零分叉: %v", report.PinDivergence)
	}
	if report.BehindCommits != 0 {
		t.Errorf("刚同步落后数应=0: %d", report.BehindCommits)
	}
}

func TestCheckDisciplineDivergence(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	// 手滑改基线文件（脏树不影响 Check——只读）
	if err := os.WriteFile(filepath.Join(market, "main.go"), []byte("hand edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Check(syncOpts(market, &strings.Builder{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PinDivergence) != 1 || report.PinDivergence[0] != "main.go" {
		t.Errorf("分叉应恰含 main.go: %v", report.PinDivergence)
	}
}

func TestCheckBehindHead(t *testing.T) {
	// fixture 默认形态：市场停在第一 commit（baseline=sha1）、上游已进第二 commit
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	var buf strings.Builder
	report, err := Check(syncOpts(market, &buf))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PinDivergence) != 0 {
		t.Errorf("市场==sha1 镜像，纪律对拍应零分叉: %v", report.PinDivergence)
	}
	if report.BehindCommits != 1 {
		t.Errorf("落后数应=1: %d", report.BehindCommits)
	}
	// 变更清单=sync 实际会带来的变更：上游新增文件、修改文件、派生 go.mod
	// （派生文件随同步拷贝——新鲜度报告不得漏报依赖升版）
	joined := strings.Join(report.HeadChanged, ",")
	if !strings.Contains(joined, "docs/x.md") || !strings.Contains(joined, "main.go") {
		t.Errorf("变更清单应含 docs/x.md 与 main.go: %v", report.HeadChanged)
	}
	if !strings.Contains(joined, "go.mod") {
		t.Errorf("派生 go.mod 变更应入新鲜度报告: %v", report.HeadChanged)
	}
	if len(report.HeadChanged) != 3 {
		t.Errorf("本例变更清单应恰 3 文件: %v", report.HeadChanged)
	}
	// 输出格式：分叉/落后字样与文件名
	out := buf.String()
	if !strings.Contains(out, "分叉") || !strings.Contains(out, "落后") {
		t.Errorf("输出应含分叉/落后字样: %q", out)
	}
	if !strings.Contains(out, "docs/x.md") {
		t.Errorf("输出应含文件名: %q", out)
	}
}

// TestCheckUnreachablePinDiagnostics pin 不可达诊断：上游历史改写后旧
// pin 检出失败，错误文案须带「上游历史被改写」判定与 sync-market 重建
// 基线修复指引（排障知识固化进工具，而不是留给使用者猜）。
func TestCheckUnreachablePinDiagnostics(t *testing.T) {
	market, upstream, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)

	// 上游历史改写：orphan 新根 + 删旧分支 + 剪除不可达对象（等价远端
	// force-push 改写后的克隆形态——旧 pin 对象确实缺失）
	oldBranch := strings.TrimSpace(execGit(t, upstream, "symbolic-ref", "--short", "HEAD"))
	execGit(t, upstream, "checkout", "--orphan", "rewritten")
	execGit(t, upstream, "commit", "-q", "-m", "rewritten root")
	execGit(t, upstream, "branch", "-D", oldBranch)
	execGit(t, upstream, "reflog", "expire", "--expire=now", "--all")
	execGit(t, upstream, "gc", "--prune=now", "--quiet")

	_, err := Check(syncOpts(market, &strings.Builder{}))
	if err == nil {
		t.Fatal("pin 不可达应报错")
	}
	if !strings.Contains(err.Error(), "上游历史被改写") {
		t.Errorf("错误应含历史改写判定: %v", err)
	}
	if !strings.Contains(err.Error(), "sync-market") {
		t.Errorf("错误应含 sync-market 重建基线修复指引: %v", err)
	}
}

func TestCheckModeDivergence(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	// 市场侧手滑改模式位（内容不变）——纪律对拍应可检出
	if err := os.Chmod(filepath.Join(market, "main.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	report, err := Check(syncOpts(market, &strings.Builder{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.PinDivergence) != 1 || report.PinDivergence[0] != "main.go" {
		t.Errorf("模式位分叉应可检出: %v", report.PinDivergence)
	}
}

func TestCheckReportsLegacyLayout(t *testing.T) {
	// 旧布局（夹具缺省形态：元数据在仓根）→ 报告含迁移提示行，不失败
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	var buf strings.Builder
	if _, err := Check(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "市场仓仍为旧布局") {
		t.Errorf("报告应含旧布局迁移提示: %q", buf.String())
	}

	// 同步迁移到新布局后 → 提示行消失
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if _, err := Check(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "旧布局") {
		t.Errorf("迁移后不应再报旧布局: %q", buf.String())
	}
}

// TestCheckLegacyMarketTemplateUpstreamNoGitignoreDivergence 旧布局市场对拍
// 新模板上游（pin 树带 .mooth/.gitignore）：该文件是市场自有件，迁移前
// overlay 未列它也绝不入纪律分叉与新鲜度清单——否则迁移指引被分叉噪音淹没
// （分叉里的 .mooth-layout 是真处方：迁移后走 Deletions 离场）。
func TestCheckLegacyMarketTemplateUpstreamNoGitignoreDivergence(t *testing.T) {
	// 上游第二提交改 .mooth/.gitignore 内容（新鲜度口径同样不列它）
	market, upstream, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	writeTree(t, upstream, map[string]string{".mooth/.gitignore": "*\n!/.gitignore\n"})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c3-touch-gitignore")

	var buf strings.Builder
	report, err := Check(syncOpts(market, &buf))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range report.PinDivergence {
		if p == gitignoreFile {
			t.Errorf("市场自有 %s 不得入纪律分叉: %v", gitignoreFile, report.PinDivergence)
		}
	}
	for _, p := range report.HeadChanged {
		if p == gitignoreFile {
			t.Errorf("市场自有 %s 不得入新鲜度变更清单（sync 不会带来它）: %v", gitignoreFile, report.HeadChanged)
		}
	}
	// 旧布局市场（根元数据在场）对拍模板真上游：市场自有件不出现在分叉里，
	// 该形态本无其它真分叉——分叉应为空，输出不点名 .mooth/.gitignore
	if len(report.PinDivergence) != 0 {
		t.Errorf("纪律分叉应为空: %v", report.PinDivergence)
	}
	if strings.Contains(buf.String(), gitignoreFile) {
		t.Errorf("报告输出不得点名 %s:\n%s", gitignoreFile, buf.String())
	}
	if !strings.Contains(buf.String(), "市场仓仍为旧布局") {
		t.Errorf("旧布局迁移提示应保留:\n%s", buf.String())
	}
}
