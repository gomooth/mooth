package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOriginRoundTrip 写读往返：单行 TEMPLATE_REF <sha> <ref>。
func TestOriginRoundTrip(t *testing.T) {
	root := t.TempDir()
	want := Origin{SHA: strings.Repeat("a", 40), Ref: "v0.1.0"}
	if err := WriteOrigin(root, want); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, OriginFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\n") {
		t.Fatalf("应为单行, 实得 %q", string(data))
	}
	got, found, err := ReadOrigin(root)
	if err != nil || !found {
		t.Fatalf("ReadOrigin: %v %v", found, err)
	}
	if got != want {
		t.Fatalf("往返不一致: %+v vs %+v", got, want)
	}
}

// TestOriginMissing 缺失：零值 + false + nil（自举模式信号，非错误）。
func TestOriginMissing(t *testing.T) {
	got, found, err := ReadOrigin(t.TempDir())
	if err != nil {
		t.Fatalf("缺失应零错误: %v", err)
	}
	if found {
		t.Fatal("缺失应 found=false")
	}
	if got != (Origin{}) {
		t.Fatalf("缺失应零值, 实得 %+v", got)
	}
}

// TestOriginCorrupt 损坏≠缺失：多行与缺前缀均 error。
func TestOriginCorrupt(t *testing.T) {
	for name, content := range map[string]string{
		"多行":        "TEMPLATE_REF abc v0.1.0\nTEMPLATE_REF def v0.2.0",
		"缺前缀":       "abc123 v0.1.0",
		"空文件":       "",
		"段数不足":      "TEMPLATE_REF abc123",
		"sha 非十六进制": "TEMPLATE_REF zzx v0.1.0",
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, OriginFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := ReadOrigin(root)
		if err == nil {
			t.Fatalf("%s 应报损坏", name)
		}
		if !strings.Contains(err.Error(), "损坏") {
			t.Fatalf("%s 错误应含损坏: %v", name, err)
		}
	}
}

// TestLoadTree git 跟踪面加载：逐文件 sha、斜杠相对键；未跟踪文件不入树。
func TestLoadTree(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	writeTree := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTree("internal/a.go", "package internal\n")
	writeTree("modules/demo/module.go", "package demo\n")
	writeTree("untracked.go", "package main\n")
	git(t, root, "add", "internal", "modules")
	git(t, root, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "init")

	tree, err := LoadTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 2 {
		t.Fatalf("跟踪面应恰 2 文件, 实得 %d: %v", len(tree), tree)
	}
	for _, key := range []string{"internal/a.go", "modules/demo/module.go"} {
		sha, ok := tree[key]
		if !ok || len(sha) != 64 {
			t.Fatalf("缺 %q 或 sha 非十六进制64位: %q", key, sha)
		}
	}
	if _, ok := tree["untracked.go"]; ok {
		t.Fatal("未跟踪文件不应入树")
	}
}

// git 测试夹具：跑 git 子命令。
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := runGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
