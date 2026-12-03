package upmod

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// fxInitTargetRepo 把目标仓 git 化并提交全部（merge 前提：装后 commit）。
func fxInitTargetRepo(t *testing.T, target string) {
	t.Helper()
	fxGit(t, target, "init", "-q")
	fxCommit(t, target, "installed")
}

// TestStashPushPop stash 桥接单元：pathspec 限模块、排除基线文件、
// push 后树回基线、pop 修改归位。
func TestStashPushPop(t *testing.T) {
	repo := t.TempDir()
	fxWrite(t, repo, "modules/rbac/module.go", fxModuleGo)
	baseline := "{\n  \"version\": \"v1.0.0\"\n}\n"
	fxWrite(t, repo, "modules/rbac/"+addmod.BaselineFile, baseline)
	fxWrite(t, repo, "go.mod", "module server-api\n")
	fxGit(t, repo, "init", "-q")
	fxCommit(t, repo, "base")

	userMod := fxModuleGo + "\n// 用户修改\n"
	if err := os.WriteFile(filepath.Join(repo, "modules", "rbac", "module.go"), []byte(userMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StashPush(repo, "modules/rbac"); err != nil {
		t.Fatalf("StashPush: %v", err)
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "module.go")); got != fxModuleGo {
		t.Fatalf("push 后树应回基线内容:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", addmod.BaselineFile)); got != baseline {
		t.Fatalf("基线文件不应被 stash 吸走:\n%s", got)
	}
	conflict, err := StashPop(repo, "modules/rbac")
	if err != nil || conflict {
		t.Fatalf("StashPop: conflict=%v err=%v", conflict, err)
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "module.go")); got != userMod {
		t.Fatalf("pop 后修改应归位:\n%s", got)
	}
}

// TestUpgradeMergeClean --merge 干净合并：用户改 A、上游改 B → 两者都在，
// 新基线不被 pop 覆写。
func TestUpgradeMergeClean(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	fxInitTargetRepo(t, target)

	// 用户改 module.go（v2 不动它）；v2 改 service.go + thing.go——不重叠
	userMod := fxModuleGo + "\n// 用户修改\n"
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "module.go"), []byte(userMod), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "module.go")); got != userMod {
		t.Fatalf("用户修改应经 pop 归位:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcV2 {
		t.Fatalf("上游变更应就位:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "v2.0.0" {
		t.Fatalf("基线应为 v2.0.0 且不被 pop 覆写: %v %v", b, err)
	}
}

// TestUpgradeMergeConflict --merge 冲突：升级成功（nil）、冲突留工作区。
func TestUpgradeMergeConflict(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	fxInitTargetRepo(t, target)

	// 用户改 service.go 同一行（v1→"user"；v2 改同一行为 "v2"）
	svc := "package rbac\n\nfunc Hello() string { return \"user\" }\n"
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(svc), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	err := Upgrade(opts)
	if err != nil {
		t.Fatalf("pop 冲突≠升级失败（应返回 nil）: %v", err)
	}
	if !strings.Contains(buf.String(), "合并冲突") {
		t.Fatalf("输出应说明合并冲突: %q", buf.String())
	}
	got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go"))
	if !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("工作区应留 git 冲突标记:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "v2.0.0" {
		t.Fatalf("冲突形态基线仍应为 v2.0.0: %v %v", b, err)
	}
}

// TestUpgradeMergeNotGitRepo 非 git 仓跑 --merge：明确指引（非裸 git 报错）。
func TestUpgradeMergeNotGitRepo(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	// target 未 git 化 + 制脏
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(fxSvcV1+"\n// 改\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("非 git 仓 merge 应报错")
	}
	if !strings.Contains(err.Error(), "git 仓") {
		t.Fatalf("错误应含 git 仓指引: %v", err)
	}
}

// TestUpgradeMergeStashLeftover stash 后树仍未净（gitignore 吸走文件）：
// abort 报错并归还修改、树不动。
func TestUpgradeMergeStashLeftover(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	fxInitTargetRepo(t, target)

	// gitignore 吸走的基线外文件（不入 stash 栈）
	fxWrite(t, target, ".gitignore", "modules/rbac/ignored.gen\n")
	fxWrite(t, target, "modules/rbac/ignored.gen", "generated\n")
	fxGit(t, target, "add", "-A")
	fxGit(t, target, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "gitignore")

	svc := fxSvcV1 + "\n// 用户修改\n"
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(svc), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("stash 未清净应 abort")
	}
	if !strings.Contains(err.Error(), "中止") {
		t.Fatalf("错误应说明中止: %v", err)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != svc {
		t.Fatalf("abort 应归还用户修改:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")); got != fxModelV1 {
		t.Fatalf("abort 树不动（仍 v1）:\n%s", got)
	}
}

// TestUpgradeForceMergeConflict 旗标互斥：--force 与 --merge 拒绝。
func TestUpgradeForceMergeConflict(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Force = true
	opts.Merge = true
	if err := Upgrade(opts); err == nil || !strings.Contains(err.Error(), "互斥") {
		t.Fatalf("force+merge 应互斥拒绝: %v", err)
	}
}

// TestUpgradeMergeUnbornHead 仓无任何提交（unborn HEAD）：降级为指引
// （先 commit 再来），不透传 git 原始报错。
func TestUpgradeMergeUnbornHead(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	fxGit(t, target, "init", "-q") // 无任何提交
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(fxSvcV1+"\n// 改\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("unborn HEAD 的 merge 应拒绝")
	}
	if !strings.Contains(err.Error(), "尚无任何提交") || !strings.Contains(err.Error(), "commit") {
		t.Fatalf("错误应为先 commit 指引: %v", err)
	}
	if strings.Contains(err.Error(), "git stash 失败") {
		t.Fatalf("不应透传 git 原始报错: %v", err)
	}
}

// TestUpgradeMergeModuleUncommitted 仓有历史但模块树未 commit：
// 降级为「装完先 commit」指引（三方合并基线才干净）。
func TestUpgradeMergeModuleUncommitted(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	fxGit(t, target, "init", "-q")
	fxGit(t, target, "add", "go.mod") // 仅提交 go.mod——模块树全 untracked
	fxGit(t, target, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(fxSvcV1+"\n// 改\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("模块未 commit 的 merge 应拒绝")
	}
	if !strings.Contains(err.Error(), "尚未 commit") || !strings.Contains(err.Error(), "先") {
		t.Fatalf("错误应为装完先 commit 指引: %v", err)
	}
}
