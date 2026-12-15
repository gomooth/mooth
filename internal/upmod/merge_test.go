package upmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// fxInitTargetRepo 把目标仓 git 化并提交全部（--merge 的合并基准取自 git 历史）。
func fxInitTargetRepo(t *testing.T, target string) {
	t.Helper()
	fxGit(t, target, "init", "-q")
	fxCommit(t, target, "installed")
}

// fxSha 内容的 sha256（与安装基线同一算法）。
func fxSha(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// fxGitOut 仓内 git 命令的标准输出（只去掉末尾换行——git status --porcelain 的
// 行首空格表示「未暂存」，要留着）。
func fxGitOut(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimRight(string(out), "\n")
}

// fxStashList 仓的 stash 清单。
func fxStashList(t *testing.T, repo string) []string {
	t.Helper()
	out := fxGitOut(t, repo, "stash", "list")
	if strings.TrimSpace(out) == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// fxSeedUserStash 在仓里放一条使用者自己的 stash（与模块无关的文件），返回此时的
// stash 清单。
func fxSeedUserStash(t *testing.T, repo string) []string {
	t.Helper()
	fxWrite(t, repo, "notes.txt", "已提交的笔记\n")
	fxCommit(t, repo, "notes")
	fxWrite(t, repo, "notes.txt", "还没写完的笔记\n")
	fxGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "stash", "push", "-m", "mine", "--", "notes.txt")
	return fxStashList(t, repo)
}

// fxInitCommit 把目录 git 化并提交全部。
func fxInitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	fxGit(t, dir, "init", "-q")
	fxCommit(t, dir, msg)
}

// fxDelta 把 src 里第一处 old 换成 new（夹具内容变换；old 不在其中即夹具写错）。
func fxDelta(t *testing.T, src, old, new string) string {
	t.Helper()
	if !strings.Contains(src, old) {
		t.Fatalf("夹具应含 %q:\n%s", old, src)
	}
	return strings.Replace(src, old, new, 1)
}

// fxDocV1 合并用例的基准文件：头部与尾部之间隔着几行，两侧改在不同区域时不冲突。
const fxDocV1 = "package rbac\n\nfunc Header() string { return \"header-v1\" }\n\nfunc Mid() string { return \"mid\" }\n\nfunc Footer() string { return \"footer-v1\" }\n"

// fxMergeRepo 建合并用仓：模块里的 doc.go 已按基准内容提交，newRoot 下是改了头部
// 的新版。
func fxMergeRepo(t *testing.T) (repo, newRoot string) {
	t.Helper()
	repo, newRoot = t.TempDir(), t.TempDir()
	fxWrite(t, repo, "modules/rbac/doc.go", fxDocV1)
	fxInitCommit(t, repo, "installed")
	fxWrite(t, newRoot, "doc.go", fxDelta(t, fxDocV1, "header-v1", "header-v2"))
	return repo, newRoot
}

// fxBaselineOnly 只含一个文件哈希的安装基线（没有记录市场源）。
func fxBaselineOnly(rel, content string) *addmod.Baseline {
	return &addmod.Baseline{Version: "0.1.0", Files: map[string]string{rel: fxSha(content)}}
}

// fxLoadBaseline 目标仓里 rbac 的安装基线。
func fxLoadBaseline(t *testing.T, target string) *addmod.Baseline {
	t.Helper()
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("读安装基线失败: %v %v", b, err)
	}
	return b
}

// fxSetBaselineSource 改写安装基线记录的市场源（模拟市场源换了地址）。
func fxSetBaselineSource(t *testing.T, target, from, to string) {
	t.Helper()
	path := filepath.Join(target, "modules", "rbac", addmod.BaselineFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old, repl := []byte("source = \""+from+"\""), []byte("source = \""+to+"\"")
	if !bytes.Contains(data, old) {
		t.Fatalf("安装基线应记录市场源 %q:\n%s", from, data)
	}
	if err := os.WriteFile(path, bytes.Replace(data, old, repl, 1), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBaselineContentFindsInstallBlob(t *testing.T) {
	repo := t.TempDir()
	installed := "package rbac\n\nfunc Hello() string { return \"v1\" }\n"
	fxWrite(t, repo, "modules/rbac/service.go", installed)
	fxInitCommit(t, repo, "installed")

	t.Run("装时提交在历史里", func(t *testing.T) {
		got, ok := baselineContent(repo, "modules/rbac/service.go", fxSha(installed))
		if !ok || string(got) != installed {
			t.Fatalf("应找到装时内容，实得 ok=%v 内容:\n%s", ok, got)
		}
	})

	t.Run("历史里有多个版本时按哈希取", func(t *testing.T) {
		edited := installed + "\n// 改过\n"
		fxWrite(t, repo, "modules/rbac/service.go", edited)
		fxCommit(t, repo, "edited")
		if got, ok := baselineContent(repo, "modules/rbac/service.go", fxSha(installed)); !ok || string(got) != installed {
			t.Fatalf("装时内容仍在历史里，应按哈希找到，实得 ok=%v 内容:\n%s", ok, got)
		}
		if got, ok := baselineContent(repo, "modules/rbac/service.go", fxSha(edited)); !ok || string(got) != edited {
			t.Fatalf("应按哈希取到改过的版本，实得 ok=%v 内容:\n%s", ok, got)
		}
	})

	t.Run("装后没提交过原貌就被改掉", func(t *testing.T) {
		never := installed + "\n// 从未提交\n"
		fxWrite(t, repo, "modules/rbac/service.go", never) // 只写进工作区
		if got, ok := baselineContent(repo, "modules/rbac/service.go", fxSha(never)); ok {
			t.Fatalf("这个版本没有提交过，不应找到:\n%s", got)
		}
	})

	t.Run("不是 git 仓与尚无提交的仓", func(t *testing.T) {
		plain := t.TempDir()
		fxWrite(t, plain, "a.txt", "a\n")
		if _, ok := baselineContent(plain, "a.txt", fxSha("a\n")); ok {
			t.Fatal("不是 git 仓不应找到")
		}
		unborn := t.TempDir()
		fxWrite(t, unborn, "a.txt", "a\n")
		fxGit(t, unborn, "init", "-q")
		if _, ok := baselineContent(unborn, "a.txt", fxSha("a\n")); ok {
			t.Fatal("仓尚无任何提交时不应找到")
		}
	})
}

// TestMergeDirtyFilesClean 本地修改与新版改在同一文件的不同区域：两边都在，
// 文件列入 Merged，没有冲突。已提交与未提交的本地修改同一口径。
func TestMergeDirtyFilesClean(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
	}{
		{"已提交的本地修改", true},
		{"未提交的本地修改", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, newRoot := fxMergeRepo(t)
			local := fxDelta(t, fxDocV1, "footer-v1", "footer-user")
			fxWrite(t, repo, "modules/rbac/doc.go", local)
			if tc.commit {
				fxCommit(t, repo, "local change")
			}
			oc, err := MergeDirtyFiles(repo, "modules/rbac", DirtyReport{Changed: []string{"doc.go"}}, fxBaselineOnly("doc.go", fxDocV1), newRoot)
			if err != nil {
				t.Fatalf("合并失败: %v", err)
			}
			if len(oc.Merged) != 1 || oc.Merged[0] != "doc.go" || len(oc.Conflicted) != 0 || len(oc.MissingBase) != 0 {
				t.Fatalf("应合并干净且只列入 Merged: %+v", oc)
			}
			got := fxRead(t, filepath.Join(repo, "modules", "rbac", "doc.go"))
			if !strings.Contains(got, "header-v2") || !strings.Contains(got, "footer-user") {
				t.Fatalf("工作区文件应同时含本地修改与新版变更:\n%s", got)
			}
		})
	}
}

// TestMergeDirtyFilesConflict 两侧改到同一行：文件列入 Conflicted，工作区文件里
// 留着冲突标记。
func TestMergeDirtyFilesConflict(t *testing.T) {
	repo, newRoot := fxMergeRepo(t)
	local := fxDelta(t, fxDocV1, "header-v1", "header-user")
	fxWrite(t, repo, "modules/rbac/doc.go", local)
	fxCommit(t, repo, "local change")

	oc, err := MergeDirtyFiles(repo, "modules/rbac", DirtyReport{Changed: []string{"doc.go"}}, fxBaselineOnly("doc.go", fxDocV1), newRoot)
	if err != nil {
		t.Fatalf("冲突不是合并失败: %v", err)
	}
	if len(oc.Conflicted) != 1 || oc.Conflicted[0] != "doc.go" || len(oc.Merged) != 0 {
		t.Fatalf("应只列入 Conflicted: %+v", oc)
	}
	got := fxRead(t, filepath.Join(repo, "modules", "rbac", "doc.go"))
	if !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "header-user") || !strings.Contains(got, "header-v2") {
		t.Fatalf("工作区文件应留冲突标记与两侧内容:\n%s", got)
	}
}

// TestMergeDirtyFilesMissingBase 装时内容不在 git 历史里：返回错误并列出文件与
// 出路。装时内容找得到的文件也不合并、不被改写。
func TestMergeDirtyFilesMissingBase(t *testing.T) {
	repo, newRoot := t.TempDir(), t.TempDir()
	// doc.go 的装时原貌从未提交——历史里只有改过的版本
	localDoc := fxDelta(t, fxDocV1, "footer-v1", "footer-user")
	otherBase := "package rbac\n\nfunc Other() string { return \"other-v1\" }\n"
	fxWrite(t, repo, "modules/rbac/doc.go", localDoc)
	fxWrite(t, repo, "modules/rbac/other.go", otherBase)
	fxInitCommit(t, repo, "edited")
	// other.go 的装时原貌在历史里，本地又改了尾部
	localOther := otherBase + "\n// 本地改动\n"
	fxWrite(t, repo, "modules/rbac/other.go", localOther)
	fxWrite(t, newRoot, "doc.go", fxDelta(t, fxDocV1, "header-v1", "header-v2"))
	fxWrite(t, newRoot, "other.go", fxDelta(t, otherBase, "other-v1", "other-v2"))
	b := &addmod.Baseline{Version: "0.1.0", Files: map[string]string{
		"doc.go":   fxSha(fxDocV1),
		"other.go": fxSha(otherBase),
	}}

	oc, err := MergeDirtyFiles(repo, "modules/rbac", DirtyReport{Changed: []string{"doc.go", "other.go"}}, b, newRoot)
	if err == nil {
		t.Fatal("装时内容找不到应报错")
	}
	if len(oc.MissingBase) != 1 || oc.MissingBase[0] != "doc.go" || len(oc.Merged) != 0 || len(oc.Conflicted) != 0 {
		t.Fatalf("应只有 doc.go 列入 MissingBase: %+v", oc)
	}
	for _, want := range []string{"doc.go", "--force", "装时内容"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误应含 %q: %v", want, err)
		}
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "doc.go")); got != localDoc {
		t.Fatalf("装时内容找不到的文件应原样保留:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "other.go")); got != localOther {
		t.Fatalf("有文件找不到装时内容时不应合并任何文件，other.go 应原样保留:\n%s", got)
	}
}

// TestMergeDirtyFilesKeepsUnmergeable 做不了三方合并的文件（非文本、新版已删除）
// 保留本地版本并列入 Conflicted，不算失败。
func TestMergeDirtyFilesKeepsUnmergeable(t *testing.T) {
	repo, newRoot := t.TempDir(), t.TempDir()
	baseBin := "\x89PNG\x00\x01\n"
	localBin := "\x89PNG\x00\x02\n"
	fxWrite(t, repo, "modules/rbac/logo.bin", baseBin)
	fxWrite(t, repo, "modules/rbac/gone.go", fxDocV1)
	fxInitCommit(t, repo, "installed")
	localGone := fxDelta(t, fxDocV1, "footer-v1", "footer-user")
	fxWrite(t, repo, "modules/rbac/logo.bin", localBin)
	fxWrite(t, repo, "modules/rbac/gone.go", localGone)
	fxWrite(t, newRoot, "logo.bin", "\x89PNG\x00\x03\n") // 新版改了二进制文件；gone.go 新版已删除
	b := &addmod.Baseline{Version: "0.1.0", Files: map[string]string{
		"logo.bin": fxSha(baseBin),
		"gone.go":  fxSha(fxDocV1),
	}}

	oc, err := MergeDirtyFiles(repo, "modules/rbac", DirtyReport{Changed: []string{"logo.bin", "gone.go"}}, b, newRoot)
	if err != nil {
		t.Fatalf("不合并的文件不算失败: %v", err)
	}
	if len(oc.Conflicted) != 2 || oc.Conflicted[0] != "gone.go" || oc.Conflicted[1] != "logo.bin" || len(oc.Merged) != 0 {
		t.Fatalf("两个文件都应列入 Conflicted: %+v", oc)
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "logo.bin")); got != localBin {
		t.Fatalf("非文本文件应保留本地版本")
	}
	if got := fxRead(t, filepath.Join(repo, "modules", "rbac", "gone.go")); got != localGone {
		t.Fatalf("新版已删除的文件应保留本地版本:\n%s", got)
	}
}

// fxLocalThing 使用者对 model 文件的本地修改：改 ID 一行（与新版加字段的那一行
// 之间隔一行，三方合并不冲突）。
func fxLocalThing(t *testing.T) string {
	t.Helper()
	return fxDelta(t, fxModelV1, "\tID int64\n", "\tID int64 // 本地改动\n")
}

// TestUpgradeMergeCommittedChange 已提交的本地修改 + --merge，无冲突：本地修改与
// 新版变更在同一文件里都在；编译自检照常执行；产物不暂存进 git index。
func TestUpgradeMergeCommittedChange(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	local := fxLocalThing(t)
	thing := filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	fxCommit(t, target, "local change")

	called := 0
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	opts.Verify = func() error { called++; return nil }
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	if called != 1 {
		t.Fatalf("合并无冲突时编译自检应照常执行一次，实调 %d", called)
	}
	got := fxRead(t, thing)
	if !strings.Contains(got, "本地改动") || !strings.Contains(got, "Remark string") {
		t.Fatalf("本地修改与新版字段应都在 thing.go:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcV2 {
		t.Fatalf("上游变更应就位:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("基线应推进到 0.2.0: %v %v", b, err)
	}
	if staged := fxGitOut(t, target, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("升级产物不应暂存进 index:\n%s", staged)
	}
	if list := fxStashList(t, target); len(list) != 0 {
		t.Fatalf("merge 不应产生 stash 条目: %v", list)
	}
	if _, err := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); err == nil {
		t.Fatal("升级成功后备份目录不应残留")
	}
}

// TestUpgradeMergeConflict 已提交的本地修改 + --merge，与新版改到同一行：模块升到
// 新版、冲突标记留在工作区、命令以错误结束并列出冲突文件；这样的树不做编译自检。
func TestUpgradeMergeConflict(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	svc := "package rbac\n\nfunc Hello() string { return \"user\" }\n"
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(svc), 0o644); err != nil {
		t.Fatal(err)
	}
	fxCommit(t, target, "local change")

	called := 0
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	opts.Verify = func() error { called++; return nil }
	var buf bytes.Buffer
	opts.Out = &buf
	err := Upgrade(opts)
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("合并冲突应以 ErrMergeConflicts 结束，实得: %v", err)
	}
	if called != 0 {
		t.Fatalf("有冲突标记的树编译必败，不应做编译自检，实调 %d", called)
	}
	got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go"))
	if !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "user") || !strings.Contains(got, "v2") {
		t.Fatalf("工作区应留冲突标记与两侧内容:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")); got != fxModelV2 {
		t.Fatalf("没有本地修改的文件应是新版内容:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("冲突形态下模块已是新版，基线应为 0.2.0: %v %v", b, err)
	}
	out := buf.String()
	for _, want := range []string{"未做编译自检", "service.go", "冲突标记", "解决合并冲突"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出应含 %q:\n%s", want, out)
		}
	}
	// 带着冲突标记的树不能建议直接提交
	if strings.Contains(out, "建议提交一次获得新基线") {
		t.Errorf("有冲突标记时收尾提示应先解决冲突，不应建议直接提交:\n%s", out)
	}
	// 冲突留给使用者处理，升级不回滚：备份目录保留（位置与内容见下一个用例）
	if _, err := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); err != nil {
		t.Fatalf("冲突留给使用者处理，备份目录应保留: %v", err)
	}
}

// TestUpgradeMergeConflictKeepsBackup 有冲突标记时保留备份目录：里面是升级前的工作区
// 原样（含未提交的修改），处理冲突期间可以据此找回升级前的内容；输出写明它的位置，
// 同一次运行里不再报「升级完成」。
func TestUpgradeMergeConflictKeepsBackup(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	// 已提交的本地修改与新版改到同一行；未提交的本地修改与新版改在不同行
	svc := "package rbac\n\nfunc Hello() string { return \"user\" }\n"
	fxWrite(t, target, "modules/rbac/service.go", svc)
	fxCommit(t, target, "local change")
	localThing := fxLocalThing(t)
	fxWrite(t, target, "modules/rbac/internal/model/thing.go", localThing)

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("应为合并冲突，实得: %v", err)
	}

	backup := filepath.Join(target, ".mooth", "upgrade", "backup-rbac")
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("有冲突标记时应保留备份目录: %v", err)
	}
	// 备份里是升级前的工作区：未提交的修改原样在，不是合并结果
	if got := fxRead(t, filepath.Join(backup, "internal", "model", "thing.go")); got != localThing {
		t.Fatalf("备份里应是升级前的工作区文件（含未提交的修改）:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(backup, "service.go")); got != svc {
		t.Fatalf("备份里应是升级前的本地版本（没有冲突标记）:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")); !strings.Contains(got, "Remark string") {
		t.Fatalf("工作区里应是合并结果（已含新版的字段）:\n%s", got)
	}

	out := buf.String()
	if !strings.Contains(out, backup) {
		t.Errorf("输出应写明备份目录的位置 %q:\n%s", backup, out)
	}
	for _, want := range []string{"已升到新版", "留有冲突标记"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出应说明模块已升到新版、有文件留有冲突标记（含 %q）:\n%s", want, out)
		}
	}
	if strings.Contains(out, "升级完成") {
		t.Errorf("留有冲突标记时命令以非零退出码结束，不应再报升级完成:\n%s", out)
	}
	// 备份目录不出现在 git status 里：不会被连同升级结果一并提交
	if status := fxGitOut(t, target, "status", "--porcelain"); strings.Contains(status, ".mooth/upgrade/backup-rbac") {
		t.Errorf("备份目录不应出现在 git status 里:\n%s", status)
	}
}

// TestUpgradeMergeManualHandlingWithoutMarkers 需要人工处理而没有冲突标记的文件
// （本地新增的文件新版也有同名文件等）：模块升到新版、编译自检照常通过，命令以
// 非零退出码结束——输出说明有文件需要人工处理，不报「升级完成」；备份目录照常清理。
func TestUpgradeMergeManualHandlingWithoutMarkers(t *testing.T) {
	market, target, cache := buildFxMergeFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	// 本地新增 added.go，新版也带来了同名文件：保留本地版本，列入需要人工处理的清单
	fxWrite(t, target, "modules/rbac/added.go", "package rbac\n\nfunc Added() string { return \"local\" }\n")
	fxCommit(t, target, "local change")

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("应以需要人工处理结束，实得: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"已升到新版", "需要人工处理"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出应说明模块已升到新版、有文件需要人工处理（含 %q）:\n%s", want, out)
		}
	}
	if strings.Contains(out, "升级完成") {
		t.Errorf("命令以非零退出码结束，不应再报升级完成:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); err == nil {
		t.Fatal("没有冲突标记时备份目录照常清理")
	}
}

// TestUpgradeMergeUncommittedChange 未提交的本地修改 + --merge：与已提交的修改
// 同样合并；合并结果只在工作区，不暂存进 index。
func TestUpgradeMergeUncommittedChange(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	local := fxLocalThing(t)
	thing := filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	got := fxRead(t, thing)
	if !strings.Contains(got, "本地改动") || !strings.Contains(got, "Remark string") {
		t.Fatalf("未提交的本地修改应与新版变更合在一起:\n%s", got)
	}
	if status := fxGitOut(t, target, "status", "--porcelain", "--", "modules/rbac/internal/model/thing.go"); status != " M modules/rbac/internal/model/thing.go" {
		t.Fatalf("合并结果应只在工作区（未暂存），git status 实得 %q", status)
	}
	if staged := fxGitOut(t, target, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("升级产物不应暂存进 index:\n%s", staged)
	}
}

// TestUpgradeMergeBaseFromMarket 装时内容不在项目的 git 历史里——装后没提交过原貌
// 就被改掉，甚至仓还没有任何提交——从市场源的已装版本取，合并照常完成。
func TestUpgradeMergeBaseFromMarket(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, target string)
	}{
		{"装后没提交就改了文件", func(t *testing.T, target string) {
			fxGit(t, target, "init", "-q")
			fxCommit(t, target, "edited only") // 历史里只有改过的版本
		}},
		{"仓还没有任何提交", func(t *testing.T, target string) {
			fxGit(t, target, "init", "-q")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			market, target, cache := buildFxFixture(t)
			fxInstall(t, market, target, cache, "0.1.0")
			// 本地改文件头（与新版改的那一行隔着一行空行，三方合并不冲突）
			local := strings.Replace(fxSvcV1, "package rbac\n", "package rbac\n// 本地改动\n", 1)
			fxWrite(t, target, "modules/rbac/service.go", local)
			tc.prepare(t, target)

			opts := fxUpgradeOpts(market, target, cache, "0.2.0")
			opts.Merge = true
			if err := Upgrade(opts); err != nil {
				t.Fatalf("装时内容应从市场源的已装版本取到，实得: %v", err)
			}
			want := strings.Replace(local, `"v1"`, `"v2"`, 1)
			if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != want {
				t.Fatalf("本地修改应合到新版上:\n%s", got)
			}
			if b := fxLoadBaseline(t, target); b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
				t.Fatalf("基线应推进到 0.2.0，实得 %s", b.Version)
			}
		})
	}
}

// TestUpgradeMergeMissingBaseAborts 装时内容在项目的 git 历史与市场源里都取不到：
// 写盘之前拒绝，列出文件与出路；本地修改、模块树、基线都不动，也不留下备份目录。
func TestUpgradeMergeMissingBaseAborts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sabotage func(t *testing.T, market, target, cache string)
		why      string // 补取失败时拒绝报文应带出的原因（空=这次拒绝与补取无关）
	}{
		{"市场源不可用", func(t *testing.T, market, target, cache string) {
			// 安装基线记录的市场源指向不存在的地址
			fxSetBaselineSource(t, target, market, filepath.Join(t.TempDir(), "gone-market"))
		}, "gone-market"},
		{"市场源里的内容与安装基线不符", func(t *testing.T, market, target, cache string) {
			// 市场仓把已装版本的 tag 改指到内容不同的提交，缓存里的旧克隆也清掉
			fxWrite(t, market, "modules/rbac/service.go", fxSvcRewritten)
			fxCommit(t, market, "rewrote the installed version")
			fxGit(t, market, "tag", "-f", "rbac/v0.1.0")
			if err := os.RemoveAll(cache); err != nil {
				t.Fatal(err)
			}
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			market, target, cache := buildFxFixture(t)
			fxInstall(t, market, target, cache, "0.1.0")
			local := fxSvcV1 + "\n// 本地改动\n"
			fxWrite(t, target, "modules/rbac/service.go", local)
			fxGit(t, target, "init", "-q")
			fxCommit(t, target, "edited only") // 历史里只有改过的版本
			tc.sabotage(t, market, target, cache)

			opts := fxUpgradeOpts(market, target, cache, "0.2.0")
			opts.Merge = true
			err := Upgrade(opts)
			if err == nil {
				t.Fatal("装时内容找不到应拒绝")
			}
			for _, want := range []string{"service.go", "装时内容", "--force"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("错误应含 %q: %v", want, err)
				}
			}
			if tc.why != "" {
				// 向市场源补取失败时，拒绝报文带上 git 报告的原因（其中含市场源的地址）
				for _, want := range []string{"补取", tc.why} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("补取失败时错误应带出原因（含 %q）: %v", want, err)
					}
				}
			}
			if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != local {
				t.Fatalf("被拒绝时本地修改应原样保留:\n%s", got)
			}
			if got := fxRead(t, filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")); got != fxModelV1 {
				t.Fatalf("被拒绝时模块树应保持已装版本:\n%s", got)
			}
			if b := fxLoadBaseline(t, target); b.Version != "0.1.0" {
				t.Fatalf("被拒绝时基线不应推进，实得 %s", b.Version)
			}
			if _, err := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); err == nil {
				t.Fatal("写盘之前拒绝，不应留下备份目录")
			}
		})
	}
}

// TestInstallContentsFromMarket 装时内容的第二个来源——市场源里已装版本的文件。项目
// 的 git 历史里没有（repoRoot 不是 git 仓）时，依次看市场源本地仓、远端取版的缓存，
// 都没有再向市场源补取；每一处取回的内容都要与安装基线的哈希相符才采用。补取失败
// 时带回 git 报告的原因。
func TestInstallContentsFromMarket(t *testing.T) {
	const rel, want = "service.go", fxSvcV1
	lookup := func(t *testing.T, b *addmod.Baseline, cache string) (string, []string, string) {
		t.Helper()
		got, missing, fetchFail := installContents(t.TempDir(), "modules/rbac", []string{rel}, b, cache)
		return string(got[rel]), missing, fetchFail
	}

	t.Run("缓存里留着已装版本", func(t *testing.T) {
		market, target, cache := buildFxFixture(t)
		fxInstall(t, "file://"+market, target, cache, "0.1.0") // 基线把市场源记成远端地址
		b := fxLoadBaseline(t, target)
		if err := os.RemoveAll(market); err != nil { // 市场仓已不在，只剩缓存里的克隆
			t.Fatal(err)
		}
		got, missing, _ := lookup(t, b, cache)
		if len(missing) != 0 || got != want {
			t.Fatalf("应从缓存里取到装时内容，实得 missing=%v 内容:\n%s", missing, got)
		}
	})

	t.Run("缓存里没有时向市场源补取", func(t *testing.T) {
		market, target, _ := buildFxFixture(t)
		fxInstall(t, "file://"+market, target, t.TempDir(), "0.1.0")
		b := fxLoadBaseline(t, target)
		cache := t.TempDir() // 另一个缓存目录，里面什么都没有
		got, missing, _ := lookup(t, b, cache)
		if len(missing) != 0 || got != want {
			t.Fatalf("缓存里没有时应向市场源补取已装版本，实得 missing=%v 内容:\n%s", missing, got)
		}
		if entries, _ := os.ReadDir(cache); len(entries) != 0 {
			t.Fatalf("补取不应往缓存目录里写东西，实得 %v", entries)
		}
	})

	t.Run("已装版本是提交号", func(t *testing.T) {
		market, target, _ := buildFxFixture(t)
		fxGit(t, market, "checkout", "-q", "rbac/v0.2.0") // 市场仓停在可装出的提交上
		fxInstall(t, "file://"+market, target, t.TempDir(), "HEAD")
		b := fxLoadBaseline(t, target)
		if len(b.Ref) != 40 {
			t.Fatalf("HEAD 形态装时 ref 应是提交号，实得 %q", b.Ref)
		}
		got, missing, _ := lookup(t, b, t.TempDir())
		if len(missing) != 0 || got != fxSvcV2 {
			t.Fatalf("应按提交号向市场源补取，实得 missing=%v 内容:\n%s", missing, got)
		}
	})

	t.Run("市场源是本地仓而已装版本是提交号", func(t *testing.T) {
		market, target, _ := buildFxFixture(t)
		fxGit(t, market, "checkout", "-q", "rbac/v0.2.0")
		const untagged = fxSvcV2 + "\n// 尚未打 tag 的提交\n"
		fxWrite(t, market, "modules/rbac/service.go", untagged)
		fxCommit(t, market, "untagged")
		fxInstall(t, market, target, t.TempDir(), "HEAD") // 基线把市场源记成本地路径，装时 ref 记成提交号（未打 tag 的 HEAD）
		b := fxLoadBaseline(t, target)
		if len(b.Ref) != 40 {
			t.Fatalf("装时 ref 应是提交号，实得 %q", b.Ref)
		}
		fxWrite(t, market, "modules/rbac/service.go", fxSvcV2+"\n// 市场仓的新提交\n")
		fxCommit(t, market, "moved on") // 已装版本不再是任何引用的顶端
		got, missing, _ := lookup(t, b, t.TempDir())
		if len(missing) != 0 || got != untagged {
			t.Fatalf("应从本地市场仓按提交号取到装时内容，实得 missing=%v 内容:\n%s", missing, got)
		}
	})

	t.Run("缓存与市场源里都没有已装版本", func(t *testing.T) {
		market, target, _ := buildFxFixture(t)
		fxInstall(t, "file://"+market, target, t.TempDir(), "0.1.0")
		b := fxLoadBaseline(t, target)
		if err := os.RemoveAll(market); err != nil {
			t.Fatal(err)
		}
		got, missing, _ := lookup(t, b, t.TempDir())
		if len(missing) != 1 || missing[0] != rel || got != "" {
			t.Fatalf("两处都没有应列为找不到，实得 missing=%v 内容:\n%s", missing, got)
		}
	})

	t.Run("取回的内容与安装基线不符", func(t *testing.T) {
		market, target, _ := buildFxFixture(t)
		fxInstall(t, "file://"+market, target, t.TempDir(), "0.1.0")
		b := fxLoadBaseline(t, target)
		fxWrite(t, market, "modules/rbac/service.go", fxSvcRewritten)
		fxCommit(t, market, "rewrote the installed version")
		fxGit(t, market, "tag", "-f", "rbac/v0.1.0")
		got, missing, _ := lookup(t, b, t.TempDir())
		if len(missing) != 1 || missing[0] != rel || got != "" {
			t.Fatalf("内容对不上安装基线不应采用，实得 missing=%v 内容:\n%s", missing, got)
		}
	})

	t.Run("补取失败时带回 git 报告的原因", func(t *testing.T) {
		market, target, cache := buildFxFixture(t)
		fxInstall(t, market, target, cache, "0.1.0")
		gone := filepath.Join(t.TempDir(), "gone-market")
		// 安装基线记录的市场源已不存在；换了这个地址，缓存里也没有它的克隆
		fxSetBaselineSource(t, target, market, gone)

		got, missing, why := lookup(t, fxLoadBaseline(t, target), cache)
		if len(missing) != 1 || missing[0] != rel || got != "" {
			t.Fatalf("补取不到应列为找不到，实得 missing=%v 内容:\n%s", missing, got)
		}
		// git 的报错随语言环境变化，其中市场源的地址不变
		if !strings.Contains(why, gone) {
			t.Fatalf("补取失败的原因应带出 git 的报错（含市场源地址 %q），实得 %q", gone, why)
		}
	})
}

// TestMarketFetchDisablesTerminalPrompt 向市场源补取已装版本的命令禁用 git 的终端提示：
// 远端需要鉴权而本机没有凭据时，git 会停下来等人输入，命令就此挂住。使用者环境里
// 即使设了别的值，这条命令也不提示；其余环境变量照旧继承。
func TestMarketFetchDisablesTerminalPrompt(t *testing.T) {
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	cmd := marketFetchCmd(t.TempDir(), "/path/to/market", "0.1.0")

	env := map[string]string{}
	for _, kv := range cmd.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if env["GIT_TERMINAL_PROMPT"] != "0" {
		t.Fatalf("补取命令应禁用终端提示，实得 GIT_TERMINAL_PROMPT=%q", env["GIT_TERMINAL_PROMPT"])
	}
	if env["PATH"] != os.Getenv("PATH") {
		t.Fatal("补取命令应照旧继承其余环境变量（PATH 应与当前进程一致）")
	}
	if args := cmd.Args[len(cmd.Args)-2:]; args[0] != "/path/to/market" || args[1] != "0.1.0" {
		t.Fatalf("补取命令应按市场源与版本取版，实得 %v", cmd.Args)
	}
}

// fxTreeHashesAt 市场仓某个版本里模块各文件的哈希（模块内相对路径 → sha256），取自该
// 版本的 git 对象——即这一版的原貌。
func fxTreeHashesAt(t *testing.T, market, version string) map[string]string {
	t.Helper()
	const prefix = "modules/rbac/"
	names, err := exec.Command("git", "-C", market, "ls-tree", "-r", "--name-only", version, "--", "modules/rbac").Output()
	if err != nil {
		t.Fatalf("列出市场仓 %s 的模块文件失败: %v", version, err)
	}
	hashes := map[string]string{}
	for _, path := range strings.Fields(string(names)) {
		blob, err := exec.Command("git", "-C", market, "show", version+":"+path).Output()
		if err != nil {
			t.Fatalf("读取 %s:%s 失败: %v", version, path, err)
		}
		hashes[strings.TrimPrefix(path, prefix)] = fxSha(string(blob))
	}
	if len(hashes) == 0 {
		t.Fatalf("市场仓 %s 里应有模块文件", version)
	}
	return hashes
}

// TestUpgradeMergeBaselineIsPristineNewVersion --merge 合并成功后，安装基线记录的是新版
// 原貌的哈希，不是工作区里合并结果的哈希：本地改过的文件相对新基线仍是本地修改，
// 下一次升级据此继续合并。
func TestUpgradeMergeBaselineIsPristineNewVersion(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	local := fxLocalThing(t)
	thing := filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	fxCommit(t, target, "local change")

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}

	// 前提：工作区里的 thing.go 是合并结果，与新版原貌不同
	merged := fxRead(t, thing)
	if merged == fxModelV2 || !strings.Contains(merged, "Remark string") {
		t.Fatalf("工作区里的 thing.go 应是本地修改与新版变更的合并结果:\n%s", merged)
	}

	b := fxLoadBaseline(t, target)
	want := fxTreeHashesAt(t, market, "rbac/v0.2.0")
	if !reflect.DeepEqual(b.Files, want) {
		t.Fatalf("合并后安装基线应是新版原貌各文件的哈希:\n实得 %v\n应为 %v", b.Files, want)
	}
	if b.Files["internal/model/thing.go"] != fxSha(fxModelV2) || b.Files["internal/model/thing.go"] == fxSha(merged) {
		t.Fatalf("合并过的文件在基线里应是新版原貌的哈希，不是合并结果的哈希: %v", b.Files)
	}

	// 本地修改相对新基线仍是本地修改：没有本地修改的文件与基线一致
	dirty, err := CheckDirty(filepath.Join(target, "modules", "rbac"), b)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirty.Changed) != 1 || dirty.Changed[0] != "internal/model/thing.go" || len(dirty.Extra) != 0 || len(dirty.Removed) != 0 {
		t.Fatalf("相对新基线应只有 thing.go 算本地修改: %+v", dirty)
	}
}

// TestUpgradeMergeRestoreKeepsUncommittedChange 未提交的本地修改经 --merge 合并后
// 编译自检失败：恢复的是升级前的工作区——使用者的未提交修改原样还在，既不是
// 提交里的原貌，也不是合并结果。
func TestUpgradeMergeRestoreKeepsUncommittedChange(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)

	local := fxLocalThing(t)
	thing := filepath.Join(target, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	opts.Verify = func() error { return errors.New("boom") }
	err := Upgrade(opts)
	if err == nil || !strings.Contains(err.Error(), "已恢复升级前状态") {
		t.Fatalf("编译自检失败应恢复并说明: %v", err)
	}
	if got := fxRead(t, thing); got != local {
		t.Fatalf("恢复后应是升级前的工作区文件（含未提交的修改），不是合并结果，也不是提交里的原貌:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcV1 {
		t.Fatalf("恢复后模块树应是已装版本:\n%s", got)
	}
	if status := fxGitOut(t, target, "status", "--porcelain", "--", "modules/rbac/internal/model/thing.go"); status != " M modules/rbac/internal/model/thing.go" {
		t.Fatalf("恢复后未提交的修改应仍在工作区，git status 实得 %q", status)
	}
	if _, err := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); err == nil {
		t.Fatal("恢复成功后备份目录不应残留")
	}
}

// buildFxMergeFixture 本地新增/删除类修改的合并用例夹具：v2 改 service.go、新增
// added.go，keep.go 两个版本之间不变。
func buildFxMergeFixture(t *testing.T) (market, target, cache string) {
	t.Helper()
	base := t.TempDir()
	market, target, cache = filepath.Join(base, "market"), filepath.Join(base, "target"), filepath.Join(base, "cache")

	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/service.go", fxSvcV1)
	fxWrite(t, market, "modules/rbac/keep.go", "package rbac\n\nfunc Keep() string { return \"keep\" }\n")
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "v1")
	fxGit(t, market, "tag", "rbac/v0.1.0")

	fxWrite(t, market, "modules/rbac/service.go", fxSvcV2)
	fxWrite(t, market, "modules/rbac/added.go", "package rbac\n\nfunc Added() string { return \"upstream\" }\n")
	fxCommit(t, market, "v2")
	fxGit(t, market, "tag", "rbac/v0.2.0")

	fxWrite(t, target, "go.mod", "module server-api\n\ngo 1.27\n")
	fxWrite(t, target, "modules/modules.go", "package modules\n\nvar all = []interface{}{account.Module}\n")
	fxWrite(t, target, "modules/account/module.go", fxAcctGo)
	fxWrite(t, target, "storage/config/config.toml", "[app]\nid = \"x\"\n")
	return market, target, cache
}

// TestUpgradeMergeKeepsAdditionsAndRemovals --merge 下本地新增与删除的归宿：新版
// 没有的新增文件放回、新版没改的删除重新应用；合不拢的两种情形（本地新增的文件
// 新版也有、本地删除的文件新版改过）列为需要人工处理。
func TestUpgradeMergeKeepsAdditionsAndRemovals(t *testing.T) {
	market, target, cache := buildFxMergeFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	fxInitTargetRepo(t, target)
	rbac := filepath.Join(target, "modules", "rbac")

	fxWrite(t, target, "modules/rbac/local.go", "package rbac\n\nfunc Local() string { return \"local\" }\n")
	fxWrite(t, target, "modules/rbac/added.go", "package rbac\n\nfunc Added() string { return \"local\" }\n")
	for _, rel := range []string{"keep.go", "service.go"} {
		if err := os.Remove(filepath.Join(rbac, rel)); err != nil {
			t.Fatal(err)
		}
	}
	fxCommit(t, target, "local change")

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	err := Upgrade(opts)
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("两种合不拢的情形应以 ErrMergeConflicts 结束，实得: %v", err)
	}
	if got := fxRead(t, filepath.Join(rbac, "local.go")); !strings.Contains(got, "local") {
		t.Fatalf("新版没有的本地新增文件应放回:\n%s", got)
	}
	if got := fxRead(t, filepath.Join(rbac, "added.go")); !strings.Contains(got, `"local"`) {
		t.Fatalf("与新版同名的本地新增文件应保留本地版本:\n%s", got)
	}
	if _, statErr := os.Stat(filepath.Join(rbac, "keep.go")); statErr == nil {
		t.Fatal("本地删除的文件新版没改，应在新版里重新删除")
	}
	if got := fxRead(t, filepath.Join(rbac, "service.go")); got != fxSvcV2 {
		t.Fatalf("本地删除的文件新版改过，应保留新版:\n%s", got)
	}
	out := err.Error()
	for _, want := range []string{"added.go", "service.go"} {
		if !strings.Contains(out, want) {
			t.Errorf("错误应列出需要人工处理的文件 %q: %v", want, err)
		}
	}
	if strings.Contains(out, "keep.go") || strings.Contains(out, "local.go") {
		t.Errorf("放回与重新删除的文件不需要人工处理，不应列入错误: %v", err)
	}
}

// TestUpgradeMergeNeverTouchesStash 使用者的 stash 栈里已有一条无关的条目：--merge
// 升级全程不经过 stash——冲突形态与自检失败回滚形态之后，栈里仍是那一条，工作区
// 也没有弹出它的内容。
func TestUpgradeMergeNeverTouchesStash(t *testing.T) {
	for _, tc := range []struct {
		name          string
		change        func(t *testing.T, target string)
		verify        func(t *testing.T, target string, err error)
		failingVerify bool
	}{
		{"新增的文件被 gitignore", func(t *testing.T, target string) {
			// 基线外的新增文件：git 不跟踪它，升级后照常放回
			fxWrite(t, target, ".gitignore", "modules/rbac/ignored.gen\n")
			fxCommit(t, target, "gitignore")
			fxWrite(t, target, "modules/rbac/ignored.gen", "generated\n")
		}, func(t *testing.T, target string, err error) {
			if err != nil {
				t.Fatalf("新增文件被 gitignore 不影响升级，实得: %v", err)
			}
			if got := fxRead(t, filepath.Join(target, "modules", "rbac", "ignored.gen")); got != "generated\n" {
				t.Fatalf("新增文件应放回，实得:\n%s", got)
			}
		}, false},
		{"合并冲突", func(t *testing.T, target string) {
			fxWrite(t, target, "modules/rbac/service.go", "package rbac\n\nfunc Hello() string { return \"user\" }\n")
			fxCommit(t, target, "local change")
		}, func(t *testing.T, target string, err error) {
			if !errors.Is(err, ErrMergeConflicts) {
				t.Fatalf("应为合并冲突，实得: %v", err)
			}
		}, true},
		{"自检失败后恢复", func(t *testing.T, target string) {
			fxWrite(t, target, "modules/rbac/module.go", fxModuleGo+"\n// 本地改动\n")
		}, func(t *testing.T, target string, err error) {
			if err == nil {
				t.Fatal("自检失败应报错")
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			market, target, cache := buildFxFixture(t)
			fxInstall(t, market, target, cache, "0.1.0")
			fxInitTargetRepo(t, target)
			before := fxSeedUserStash(t, target)
			if len(before) != 1 {
				t.Fatalf("夹具应放入一条 stash: %v", before)
			}
			tc.change(t, target)

			opts := fxUpgradeOpts(market, target, cache, "0.2.0")
			opts.Merge = true
			if tc.failingVerify {
				opts.Verify = func() error { return errors.New("boom") }
			}
			err := Upgrade(opts)
			tc.verify(t, target, err)

			after := fxStashList(t, target)
			if len(after) != 1 || after[0] != before[0] {
				t.Fatalf("升级不应动使用者的 stash，前 %v 后 %v", before, after)
			}
			if got := fxRead(t, filepath.Join(target, "notes.txt")); got != "已提交的笔记\n" {
				t.Fatalf("使用者的 stash 不应被弹到工作区，notes.txt 实得:\n%s", got)
			}
		})
	}
}

// TestUpgradeMergeNotGitRepo 不是 git 仓时用 --merge：装时内容无从查找，明确指引
// 而不是透传 git 的报错。
func TestUpgradeMergeNotGitRepo(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(fxSvcV1+"\n// 改\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("不是 git 仓时 merge 应报错")
	}
	if !strings.Contains(err.Error(), "git 仓") {
		t.Fatalf("错误应含 git 仓指引: %v", err)
	}
}

// TestUpgradeForceMergeConflict 旗标互斥：--force 与 --merge 拒绝。
func TestUpgradeForceMergeConflict(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Force = true
	opts.Merge = true
	if err := Upgrade(opts); err == nil || !strings.Contains(err.Error(), "互斥") {
		t.Fatalf("force+merge 应互斥拒绝: %v", err)
	}
}

// TestUpgradeDirtyRefusalAdvisesMerge 不加旗标时的拒绝报文按 git 状态给出路：
// 已提交与未提交的本地修改都写明 --merge 可用。
func TestUpgradeDirtyRefusalAdvisesMerge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
	}{
		{"未提交的本地修改", false},
		{"已提交的本地修改", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			market, target, cache := buildFxFixture(t)
			fxInstall(t, market, target, cache, "0.1.0")
			fxInitTargetRepo(t, target)
			if err := os.WriteFile(filepath.Join(target, "modules", "rbac", "service.go"), []byte(fxSvcV1+"\n// 本地改动\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.commit {
				fxCommit(t, target, "local change")
			}

			err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0"))
			if err == nil {
				t.Fatal("有本地修改且不加旗标应拒绝")
			}
			if !strings.Contains(err.Error(), "--merge") || !strings.Contains(err.Error(), "service.go") {
				t.Fatalf("拒绝报文应列出改动文件并写明 --merge 可用: %v", err)
			}
		})
	}
}

// TestUpgradeDryRunMentionsMerge 带本地修改的预演（--dry-run --merge）零写盘，提示
// 写明正式执行时加 --merge 的结局。
func TestUpgradeDryRunMentionsMerge(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	if err := os.WriteFile(svc, []byte(fxSvcV1+"\n// 本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.DryRun = true
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	for _, want := range []string{"--merge", "非零退出码", "冲突标记"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("预演提示应写明加 --merge 的结局（含 %q）:\n%s", want, buf.String())
		}
	}
	if got := fxRead(t, svc); got != fxSvcV1+"\n// 本地改动\n" {
		t.Fatalf("预演零写盘，本地修改应原样保留:\n%s", got)
	}
}
