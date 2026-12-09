package tmplup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLatestTagSemverOrder 语义版本序取最大（非字典序：v0.10.0 > v0.9.0）。
func TestLatestTagSemverOrder(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tag := range []string{"v0.1.0", "v0.9.0", "v0.10.0"} {
		write("f.txt", tag)
		git(t, repo, "add", "-A")
		git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", tag)
		git(t, repo, "tag", tag)
	}
	tag, sha, err := LatestTag(repo)
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v0.10.0" {
		t.Fatalf("latest tag = %q, want v0.10.0（语义序）", tag)
	}
	if len(sha) != 40 {
		t.Fatalf("sha 应 40 位: %q", sha)
	}
}

// buildBareUpstreamWithTagKinds 裸仓上游（三代提交）：v0.1.0 是轻量 tag，
// v0.2.0、v0.3.0 是注释 tag（在裸仓里打）。返回裸仓路径。
func buildBareUpstreamWithTagKinds(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	git(t, work, "init", "-q", "-b", "main")
	var commits [3]string
	for i := range commits {
		if err := os.WriteFile(filepath.Join(work, "f.txt"), []byte(fmt.Sprintf("v%d", i+1)), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, work, "add", "-A")
		git(t, work, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", fmt.Sprintf("v%d", i+1))
		commits[i] = gitHeadOf(t, work)
	}
	bare := filepath.Join(t.TempDir(), "upstream.git")
	git(t, filepath.Dir(bare), "clone", "-q", "--bare", work, bare)
	tag := func(args ...string) {
		t.Helper()
		git(t, bare, append([]string{"-c", "user.name=t", "-c", "user.email=t@e.c", "tag"}, args...)...)
	}
	tag("v0.1.0", commits[0])
	tag("-a", "-m", "release", "v0.2.0", commits[1])
	tag("-a", "-m", "release", "v0.3.0", commits[2])
	return bare
}

// TestLatestTagPeelsAnnotatedTag 注释 tag 取它指向的提交：ls-remote 对注释
// tag 列两行（tag 对象自身的 sha、解引用后的提交 sha），返回的是提交——等于
// git rev-parse <tag>^{}，不等于 tag 对象；轻量 tag 只有提交一行，照旧。
func TestLatestTagPeelsAnnotatedTag(t *testing.T) {
	bare := buildBareUpstreamWithTagKinds(t)
	assertLatest := func(want string) {
		t.Helper()
		tag, sha, err := LatestTag(bare)
		if err != nil {
			t.Fatal(err)
		}
		if tag != want {
			t.Fatalf("最新 tag = %q, want %s", tag, want)
		}
		if commit := gitRevParse(t, bare, want+"^{commit}"); sha != commit {
			t.Fatalf("%s 的 sha = %s, 应为它指向的提交 %s", want, sha, commit)
		}
		if tagObj := gitRevParse(t, bare, "refs/tags/"+want); want != "v0.1.0" && sha == tagObj {
			t.Fatalf("注释 tag %s 不应取 tag 对象的 sha %s", want, tagObj)
		}
	}

	assertLatest("v0.3.0") // 注释 tag
	git(t, bare, "tag", "-d", "v0.3.0")
	assertLatest("v0.2.0") // 注释 tag
	git(t, bare, "tag", "-d", "v0.2.0")
	assertLatest("v0.1.0") // 轻量 tag
}

// TestTagShaPeelsAnnotatedTag tagSha 对注释 tag 取解引用后的提交，对轻量
// tag 取提交；不存在的 tag 报错点名。
func TestTagShaPeelsAnnotatedTag(t *testing.T) {
	bare := buildBareUpstreamWithTagKinds(t)
	for _, tag := range []string{"v0.1.0", "v0.2.0", "v0.3.0"} {
		sha, err := tagSha(bare, tag)
		if err != nil {
			t.Fatalf("tagSha(%s): %v", tag, err)
		}
		if commit := gitRevParse(t, bare, tag+"^{commit}"); sha != commit {
			t.Fatalf("tagSha(%s) = %s, 应为它指向的提交 %s", tag, sha, commit)
		}
	}
	if _, err := tagSha(bare, "v0.9.9"); err == nil || !strings.Contains(err.Error(), "上游无 tag v0.9.9") {
		t.Fatalf("不存在的 tag 应报错点名, 实得 %v", err)
	}
}

// TestLatestTagNoTags 零 tag：error 并含 tag 纪律指路。
func TestLatestTagNoTags(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "init")
	_, _, err := LatestTag(repo)
	if err == nil {
		t.Fatal("零 tag 应报错")
	}
	if !strings.Contains(err.Error(), "tag") {
		t.Fatalf("错误应指路 tag 纪律: %v", err)
	}
}

// TestResolveUpstreamLocal 本地路径：直用目录、cleanup 无副作用。
func TestResolveUpstreamLocal(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "init")

	dir, cleanup, err := ResolveUpstream(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if dir != repo {
		t.Fatalf("本地源应直用: %q vs %q", dir, repo)
	}
	cleanup()
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("本地源 cleanup 不应删除目录: %v", err)
	}
}

// TestResolveUpstreamLocalAtRef 本地源按 ref 检出（base 树形态）。
func TestResolveUpstreamLocalAtRef(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	write := func(content, msg string) {
		if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "-A")
		git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", msg)
	}
	write("v1", "v1")
	git(t, repo, "tag", "v1.0.0")
	write("v2", "v2")

	dir, cleanup, err := ResolveUpstream(repo, "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v1" {
		t.Fatalf("按 tag 检出应得 v1 内容, 实得 %q", string(data))
	}
}

// TestResolveUpstreamRemoteUnreachableSHADiagnostics 远端源按不可达 sha
// 检出失败：错误文案须带「上游历史被改写」判定与 --source 指路（基线
// 断链排障知识固化）。
func TestResolveUpstreamRemoteUnreachableSHADiagnostics(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "init")

	unreachable := strings.Repeat("0", 40)
	_, _, err := ResolveUpstream("file://"+repo, unreachable)
	if err == nil {
		t.Fatal("不可达 sha 应报错")
	}
	if !strings.Contains(err.Error(), "上游历史被改写") {
		t.Errorf("错误应含历史改写判定: %v", err)
	}
	if !strings.Contains(err.Error(), "--source") {
		t.Errorf("错误应含 --source 指路: %v", err)
	}
}

// TestResolveUpstreamRemoteTag 远端 URL 按 tag 浅克隆（e2e 用 file:// 形态）。
func TestResolveUpstreamRemoteTag(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	write := func(content, msg string) {
		if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "-A")
		git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", msg)
	}
	write("v1", "v1")
	git(t, repo, "tag", "v1.0.0")

	dir, cleanup, err := ResolveUpstream("file://"+repo, "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if dir == repo {
		t.Fatal("远端源应检出到独立目录")
	}
	data, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v1" {
		t.Fatalf("远端 tag 检出内容 = %q, want v1", string(data))
	}
}
