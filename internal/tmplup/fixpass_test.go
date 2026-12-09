package tmplup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildUpstreamFiveLine 上游：在 v0.1.0 之上出一版 v0.1.1（internal/a.go
// 是五行文档 l1..l5），v0.2.0 把第 4 行改成 upstream。
func buildUpstreamFiveLine(t *testing.T) (up, head1 string) {
	t.Helper()
	up = buildUpstream(t, 1)
	mkTree(t, up, map[string]string{"internal/a.go": fiveLineDoc("l4")})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "base")
	git(t, up, "tag", "v0.1.1")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": fiveLineDoc("upstream")})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// userFiveLine 使用者版 internal/a.go：只改第 2 行（与上游改的第 4 行隔着
// 未改的行，三方合并无冲突）。
const userFiveLine = "l1\nuser\nl3\nl4\nl5\n"

// TestUpgradeMergePreservesUserLines --merge 非冲突三方合并：用户行
// 与上游行并存（不是 force 式整体覆盖），文件里没有冲突标记。
func TestUpgradeMergePreservesUserLines(t *testing.T) {
	up, head1 := buildUpstreamFiveLine(t)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": userFiveLine,
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.1"})

	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true}); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, repo)["internal/a.go"]
	if got != "l1\nuser\nl3\nupstream\nl5\n" {
		t.Fatalf("--merge 应同时保留用户行与上游行、不留冲突标记, 实得:\n%s", got)
	}
}

// TestUpgradeMergeConflictLeavesMarkers --merge 冲突：标记留在文件里，
// 且以 ErrMergeConflicts 结束（不再是静默的「完成」）。
func TestUpgradeMergeConflictLeavesMarkers(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "upstream-line\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "user-line\n", // 同行冲突
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true}); !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("--merge 有冲突应返回 ErrMergeConflicts, 实得 %v", err)
	}
	got := readTree(t, repo)["internal/a.go"]
	if !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("冲突应留标记, 实得:\n%s", got)
	}
}

// Fix#2 TestUpgradeRepeatSuccess 重复升级：备份目录不阻断第二次升级、
// 成功后备份被清理。
func TestUpgradeRepeatSuccess(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"modules/account/module.go": moduleGo("account"),
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	// 第一次：同 tag 幂等升级（零差异也走完整链路）
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.1.0"}); err != nil {
		t.Fatalf("第一次升级: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, backupDirName)); !os.IsNotExist(err) {
		t.Fatalf("成功后备份目录应清理: %v", err)
	}
	// 升级产物提交（升级=待审变更，提交后获得新基线——通道语义）
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "upgrade1")
	// 第二次：不被残留目录误拦（幂等）
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.1.0"}); err != nil {
		t.Fatalf("第二次升级不应被残留阻断: %v", err)
	}
}

// Fix#3 TestUpgradeStdReceiveModule 标准流程 --receive-module：自举跳过
// 的模块在后续标准升级显式接收（死锁出路）。
func TestUpgradeStdReceiveModule(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"modules/account/module.go": moduleGo("account"),
	})
	// 自举（跳过 notify）
	if err := Upgrade(repo, Options{Source: up, Yes: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readTree(t, repo)["modules/notify/module.go"]; ok {
		t.Fatal("自举默认跳过 notify")
	}
	// 提交闸要求（含新写的 origin）
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "baseline")
	// 标准升级 + 显式接收
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", ReceiveModule: []string{"notify"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readTree(t, repo)["modules/notify/module.go"]; !ok {
		t.Fatal("标准流程 --receive-module 应接收自举跳过的模块")
	}
}

// TestUpgradeMergeVerifyFailRestore --merge 干净合并 + 编译自检失败：
// 判脏文件恢复为用户版本（不消失）。合并结果带冲突时不做编译自检，见
// TestUpgradeMergeReportsConflicts。
func TestUpgradeMergeVerifyFailRestore(t *testing.T) {
	up, head1 := buildUpstreamFiveLine(t)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": userFiveLine,
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.1"})

	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, Verify: func() error {
		return fmt.Errorf("编译失败（模拟）")
	}})
	if err == nil {
		t.Fatal("Verify 失败应报错")
	}
	got := readTree(t, repo)["internal/a.go"]
	if got != userFiveLine {
		t.Fatalf("恢复应回到用户版本, 实得 %q", got)
	}
}

// Fix#5 TestUpgradeBootstrapBranch 自举 --branch：内容来自指定分支、
// origin 记该分支真 sha。
func TestUpgradeBootstrapBranch(t *testing.T) {
	up := buildUpstream(t, 1)
	// 上游开 dev 分支（内容特异）
	git(t, up, "checkout", "-q", "-b", "dev")
	mkTree(t, up, map[string]string{"internal/dev.go": "package internal // dev\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "dev")
	devHead := gitHeadOf(t, up)
	git(t, up, "checkout", "-q", "main")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
	})
	if err := Upgrade(repo, Options{Source: up, Branch: "dev", Yes: true}); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, repo)["internal/dev.go"]; got != "package internal // dev\n" {
		t.Fatalf("内容应来自 dev 分支: %q", got)
	}
	o, _, _ := ReadOrigin(repo)
	if o.SHA != devHead {
		t.Fatalf("origin 应记 dev 真 sha: %s vs %s", o.SHA, devHead)
	}
	if o.Ref != "branch=dev" {
		t.Fatalf("origin ref = %q", o.Ref)
	}
}

// Fix#5 TestUpgradeStdRejectsBranch 标准流程 --branch 显式报错（不静默忽略）。
func TestUpgradeStdRejectsBranch(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
	})
	WriteOrigin(repo, Origin{SHA: gitHeadOf(t, up), Ref: "v0.1.0"})
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Branch: "dev"})
	if err == nil {
		t.Fatal("标准流程 --branch 应报错")
	}
	if !strings.Contains(err.Error(), "branch") {
		t.Fatalf("错误应指明 branch 不适用: %v", err)
	}
}

// Fix#6 TestUpgradeBootstrapRequiresConfirm 自举无 --yes：报告+零写盘
// （origin 也不立）。
func TestUpgradeBootstrapRequiresConfirm(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"internal/own.go":           "package internal // own\n",
		"modules/account/module.go": moduleGo("account"),
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Out: &report}); err != nil {
		t.Fatal(err)
	}
	if _, ok := readTree(t, repo)["internal/platform.go"]; ok {
		t.Fatal("无 --yes 自举不应写盘")
	}
	if _, found, _ := ReadOrigin(repo); found {
		t.Fatal("无 --yes 不立 origin")
	}
	if !strings.Contains(report.String(), "--yes") {
		t.Fatalf("报告应指路 --yes: %s", report.String())
	}
}

// Fix#8 TestLatestTagOfflineHint 网络失败指路：不可达源错误含 --source。
func TestLatestTagOfflineHint(t *testing.T) {
	_, _, err := LatestTag("file:///nonexistent-upstream-path")
	if err == nil {
		t.Fatal("不可达源应报错")
	}
	if !strings.Contains(err.Error(), "--source") {
		t.Fatalf("错误应含 --source 离线指路: %v", err)
	}
}
