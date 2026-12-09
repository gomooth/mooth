package addmod

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildGitRemote 构造本地 git 仓作为远端（含 rbac 模块树+tag v0.9.9）。
func buildGitRemote(t *testing.T) string {
	t.Helper()
	remote := filepath.Join(t.TempDir(), "remote")
	if err := os.MkdirAll(filepath.Join(remote, "modules", "rbac"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(remote, "modules", "rbac", "module.go"),
		[]byte("package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n"), 0o644)
	os.WriteFile(filepath.Join(remote, "modules", "rbac", "langs", "zh-CN.json"), []byte("{}\n"), 0o644)
	os.MkdirAll(filepath.Join(remote, "modules", "rbac", "langs"), 0o755)

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = remote
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	run("add", "-A")
	run("commit", "-q", "-m", "init")
	run("tag", "v0.9.9")
	return remote
}

// TestResolveSourceLocal 本地路径直通。
func TestResolveSourceLocal(t *testing.T) {
	remote := buildGitRemote(t)
	got, err := ResolveSource(Options{Source: remote, Version: ""})
	if err != nil {
		t.Fatal(err)
	}
	if got != remote {
		t.Errorf("本地源应直通: %s", got)
	}
}

// TestResolveSourceRemoteTag 远端 tag 形态：浅克隆到缓存（tag 目录），
// 二次命中缓存零克隆（缓存目录已存在即复用）。
func TestResolveSourceRemoteTag(t *testing.T) {
	remote := buildGitRemote(t)
	cache := filepath.Join(t.TempDir(), "market")

	opts := Options{Remote: remote, Version: "v0.9.9", CacheDir: cache}
	got, err := ResolveSource(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got, "modules", "rbac", "module.go")); err != nil {
		t.Fatalf("克隆树应含模块: %v", err)
	}

	// 二次：缓存命中（目录存在零克隆——删掉 .git 证复用不重拉）
	if err := os.RemoveAll(filepath.Join(got, ".git")); err != nil {
		t.Fatal(err)
	}
	got2, err := ResolveSource(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got2, ".git")); err == nil {
		t.Error("tag 形态缓存命中应零克隆")
	}
}

// TestResolveSourceRemoteMain 无版本=main 形态：每次重拉（HEAD 移动）。
func TestResolveSourceRemoteMain(t *testing.T) {
	remote := buildGitRemote(t)
	cache := filepath.Join(t.TempDir(), "market")

	got, err := ResolveSource(Options{Remote: remote, CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got, ".git")); err != nil {
		t.Fatal(err)
	}

	// 再拉（main 形态强制刷新——目录存在也重新 clone（浅克隆覆盖）
	if err := os.RemoveAll(filepath.Join(got, ".git")); err != nil {
		t.Fatal(err)
	}
	got2, err := ResolveSource(Options{Remote: remote, CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(got2, ".git")); err != nil {
		t.Error("main 形态应每次重拉")
	}
}

// TestResolveSourceRemoteIsolatedCache 缓存按远端+取版双键：换源同名
// tag 不命中旧源缓存（防静默用错版本谱系）。
func TestResolveSourceRemoteIsolatedCache(t *testing.T) {
	r1 := buildGitRemote(t)
	r2 := buildGitRemote(t)
	if err := os.WriteFile(filepath.Join(r2, "modules", "rbac", "module.go"),
		[]byte("package rbac\n\n// remote-two\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(r2, "add", "-A")
	run(r2, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "two")
	run(r2, "tag", "-f", "v0.9.9")

	cache := filepath.Join(t.TempDir(), "market")
	src1, err := ResolveSource(Options{Remote: r1, Version: "v0.9.9", CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	data1, _ := os.ReadFile(filepath.Join(src1, "modules", "rbac", "module.go"))
	if strings.Contains(string(data1), "remote-two") {
		t.Fatal("第一个远端的内容不应含 remote-two 标记")
	}
	src2, err := ResolveSource(Options{Remote: r2, Version: "v0.9.9", CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	data2, _ := os.ReadFile(filepath.Join(src2, "modules", "rbac", "module.go"))
	if !strings.Contains(string(data2), "remote-two") {
		t.Fatalf("换源同名 tag 应重新取版（不命中旧源缓存）:\n%s", data2)
	}
}

// TestCachedSource 远端取版的缓存命中：克隆过一次之后不联网就能拿到取版目录，与
// ResolveSource 用同一套缓存键；没有克隆过的版本、换了远端或取版都不命中。
func TestCachedSource(t *testing.T) {
	remote := buildGitRemote(t)
	cache := filepath.Join(t.TempDir(), "market")
	if got := CachedSource(remote, "v0.9.9", cache); got != "" {
		t.Fatalf("还没有克隆过不应命中缓存: %s", got)
	}

	src, err := ResolveSource(Options{Remote: remote, Version: "v0.9.9", CacheDir: cache})
	if err != nil {
		t.Fatal(err)
	}
	if got := CachedSource(remote, "v0.9.9", cache); got != src {
		t.Fatalf("应命中 ResolveSource 取回的目录 %s，实得 %q", src, got)
	}
	for _, tc := range []struct {
		name, remote, version string
	}{
		{"换了远端", filepath.Join(remote, "another"), "v0.9.9"},
		{"换了取版", remote, "v0.8.8"},
		{"默认分支形态没有可复用的缓存", remote, ""},
	} {
		if got := CachedSource(tc.remote, tc.version, cache); got != "" {
			t.Errorf("%s不应命中缓存，实得 %s", tc.name, got)
		}
	}
}
