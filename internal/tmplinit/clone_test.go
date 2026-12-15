package tmplinit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveRef 版本锚解析：缺省最新 tag / 钉版 / 分支 / 互斥 / 无 tag 上游。
func TestResolveRef(t *testing.T) {
	up := buildTemplateRepo(t)

	ref, label, err := ResolveRef(up, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "v0.1.0" || label != "v0.1.0" {
		t.Fatalf("缺省应取最新 tag v0.1.0，got (%q, %q)", ref, label)
	}

	// 钉版形态不触 source（空 source 也不碰网）
	ref, label, err = ResolveRef("", "v0.1.0", "")
	if err != nil || ref != "v0.1.0" || label != "v0.1.0" {
		t.Fatalf("--tag 钉版: (%q, %q, %v)", ref, label, err)
	}

	ref, label, err = ResolveRef(up, "", "main")
	if err != nil || ref != "main" || label != "branch=main" {
		t.Fatalf("--branch: (%q, %q, %v)", ref, label, err)
	}

	if _, _, err := ResolveRef(up, "v0.1.0", "main"); err == nil || !strings.Contains(err.Error(), "互斥") {
		t.Fatalf("--tag 与 --branch 同给应互斥报错，got %v", err)
	}

	// 无 tag 上游 → 上游无 tag 既有文案透传
	bare := t.TempDir()
	git(t, bare, "init", "-q", "-b", "main")
	mkTree(t, bare, map[string]string{"go.mod": "module x\n"})
	git(t, bare, "add", "-A")
	git(t, bare, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "x")
	if _, _, err := ResolveRef(bare, "", ""); err == nil || !strings.Contains(err.Error(), "上游无 tag") {
		t.Fatalf("无 tag 上游应报错，got %v", err)
	}
}

// TestResolveRefSemverOrder 语义版本序（非字典序）：v0.10.0 > v0.9.0 > v0.1.0。
func TestResolveRefSemverOrder(t *testing.T) {
	up := buildTemplateRepo(t)
	git(t, up, "tag", "v0.9.0")
	git(t, up, "tag", "v0.10.0")
	ref, _, err := ResolveRef(up, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if ref != "v0.10.0" {
		t.Fatalf("语义序应取 v0.10.0，got %q", ref)
	}
}

// TestCloneLocalPath 本地源：整仓克隆后检出 tag，树与 HEAD 对拍。
func TestCloneLocalPath(t *testing.T) {
	up := buildTemplateRepo(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := Clone(target, up, "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		".mooth/layout", "go.mod", "internal/a.go",
		"storage/.gitignore", "storage/config/config.example.toml",
		"modules/account/module.go",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("克隆树缺 %s: %v", rel, err)
		}
	}
	if gitHeadOf(t, target) != gitHeadOf(t, up) {
		t.Fatal("检出后 HEAD 应等于 tag 提交")
	}
}

// TestCloneURL URL 源（file:// 真实走浅克隆传输路径）。
func TestCloneURL(t *testing.T) {
	up := buildTemplateRepo(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := Clone(target, "file://"+up, "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	if gitHeadOf(t, target) != gitHeadOf(t, up) {
		t.Fatal("浅克隆 --branch tag 后 HEAD 应等于 tag 提交")
	}
	if _, err := os.Stat(filepath.Join(target, ".mooth", "layout")); err != nil {
		t.Fatalf("浅克隆树缺 .mooth/layout: %v", err)
	}
}

// TestCloneBadRef 坏 ref：本地源在检出段失败；URL 源在克隆段失败并指路 --source。
func TestCloneBadRef(t *testing.T) {
	up := buildTemplateRepo(t)
	err := Clone(filepath.Join(t.TempDir(), "app"), up, "v9.9.9")
	if err == nil || !strings.Contains(err.Error(), "克隆模板失败") || !strings.Contains(err.Error(), "v9.9.9") {
		t.Fatalf("本地源坏 ref 应报克隆失败并点名 ref，got %v", err)
	}
	err = Clone(filepath.Join(t.TempDir(), "app2"), "file://"+up, "v9.9.9")
	if err == nil || !strings.Contains(err.Error(), "--source") {
		t.Fatalf("URL 源坏 ref 应指路 --source 离线重试，got %v", err)
	}
}
