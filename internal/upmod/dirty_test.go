package upmod

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// buildDirtyFixture 构造模块树两文件（module.go + internal/model/thing.go）
// 及对应基线 Files（用 addmod.TreeHashes 生成——同源对拍）。
func buildDirtyFixture(t *testing.T) (moduleRoot string, b *addmod.Baseline) {
	t.Helper()
	moduleRoot = t.TempDir()
	for rel, content := range map[string]string{
		"module.go":               "package rbac\n",
		"internal/model/thing.go": "package model\n",
	} {
		path := filepath.Join(moduleRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := addmod.TreeHashes(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	return moduleRoot, &addmod.Baseline{Version: "v1.0.0", Files: files}
}

// TestCheckDirtyClean 原样树：Clean。
func TestCheckDirtyClean(t *testing.T) {
	moduleRoot, b := buildDirtyFixture(t)
	rep, err := CheckDirty(moduleRoot, b)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Clean() {
		t.Fatalf("原样树应 Clean: %+v", rep)
	}
}

// TestCheckDirtyChanged 改一字节：Changed 含该键。
func TestCheckDirtyChanged(t *testing.T) {
	moduleRoot, b := buildDirtyFixture(t)
	if err := os.WriteFile(filepath.Join(moduleRoot, "module.go"), []byte("package rbac\n// 本地修改\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := CheckDirty(moduleRoot, b)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Clean() {
		t.Fatal("修改后不应 Clean")
	}
	if len(rep.Changed) != 1 || rep.Changed[0] != "module.go" {
		t.Fatalf("Changed 应恰含 module.go: %+v", rep)
	}
	if len(rep.Extra) != 0 || len(rep.Removed) != 0 {
		t.Fatalf("Extra/Removed 应为空: %+v", rep)
	}
}

// TestCheckDirtyExtra 基线外新文件：Extra（使用者新增文件同样判脏）。
func TestCheckDirtyExtra(t *testing.T) {
	moduleRoot, b := buildDirtyFixture(t)
	if err := os.WriteFile(filepath.Join(moduleRoot, "local_patch.go"), []byte("package rbac\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := CheckDirty(moduleRoot, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Extra) != 1 || rep.Extra[0] != "local_patch.go" {
		t.Fatalf("Extra 应恰含 local_patch.go: %+v", rep)
	}
	if len(rep.Changed) != 0 {
		t.Fatalf("Changed 应为空: %+v", rep)
	}
}

// TestCheckDirtyRemoved 文件被删：Removed（删除同样判脏）。
func TestCheckDirtyRemoved(t *testing.T) {
	moduleRoot, b := buildDirtyFixture(t)
	if err := os.Remove(filepath.Join(moduleRoot, "internal/model/thing.go")); err != nil {
		t.Fatal(err)
	}
	rep, err := CheckDirty(moduleRoot, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Removed) != 1 || rep.Removed[0] != "internal/model/thing.go" {
		t.Fatalf("Removed 应恰含 thing.go: %+v", rep)
	}
}
