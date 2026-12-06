package tmplup

import (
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
