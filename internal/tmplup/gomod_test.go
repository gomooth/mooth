package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMergeGoModUnion require 并集三态：同 path 取 target 版本（并记
// DepChanges）、ours 独有保留、replace 保留使用者侧不引入上游。
func TestMergeGoModUnion(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	oursMod := `module server-api

go 1.27

require (
	github.com/gomooth/framework v0.3.0
	github.com/mine/own v1.0.0
)

replace github.com/gomooth/framework => ../local-framework
`
	upMod := `module server-api

go 1.27

require (
	github.com/gomooth/framework v0.5.0
	github.com/upstream/new v1.1.0
)
`
	mkTree(t, repo, map[string]string{"go.mod": oursMod})
	mkTree(t, up, map[string]string{"go.mod": upMod})

	depChanges, err := MergeGoMod(repo, up)
	if err != nil {
		t.Fatal(err)
	}
	got := readTree(t, repo)["go.mod"]
	if !strings.Contains(got, "github.com/gomooth/framework v0.5.0") {
		t.Fatalf("同 path 应取 target 版本:\n%s", got)
	}
	if strings.Contains(got, "framework v0.3.0") {
		t.Fatalf("旧版本应被替换:\n%s", got)
	}
	if !strings.Contains(got, "github.com/mine/own v1.0.0") {
		t.Fatalf("ours 独有应保留:\n%s", got)
	}
	if !strings.Contains(got, "github.com/upstream/new v1.1.0") {
		t.Fatalf("上游新增依赖应并入:\n%s", got)
	}
	if !strings.Contains(got, "replace github.com/gomooth/framework => ../local-framework") {
		t.Fatalf("replace 应保留使用者侧:\n%s", got)
	}
	if len(depChanges) != 1 || !strings.Contains(depChanges[0], "github.com/gomooth/framework") {
		t.Fatalf("DepChanges = %v", depChanges)
	}
	if !strings.Contains(depChanges[0], "v0.3.0") || !strings.Contains(depChanges[0], "v0.5.0") {
		t.Fatalf("DepChanges 应含旧新版本: %v", depChanges)
	}
}

// TestMergeGoModNoOursGoMod 使用者仓无 go.mod：error（非目标形态）。
func TestMergeGoModNoOursGoMod(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	mkTree(t, up, map[string]string{"go.mod": "module server-api\n"})
	if _, err := MergeGoMod(repo, up); err == nil {
		t.Fatal("无 go.mod 应报错")
	}
}

// TestApplyRegenModules 应用后模块清单重扫（新模块进清单）。
func TestApplyRegenModules(t *testing.T) {
	repo := t.TempDir()
	up := t.TempDir()
	// 既有模块 + 新模块目录（模块形态：module.go 带 Register）
	mkTree(t, repo, map[string]string{
		"go.mod":                 "module server-api\n",
		"modules/keep/module.go": "package keep\n",
		"modules/modules.go":     "package modules\n",
		"internal/a.go":          "x",
	})
	mkTree(t, up, map[string]string{
		"go.mod":                   "module server-api\n",
		"internal/a.go":            "y",
		"modules/notify/module.go": "package notify\n",
	})
	cls := Classify(
		map[string]string{"internal/a.go": "x"},
		map[string]string{"internal/a.go": "x", "modules/keep/module.go": "package keep\n", "modules/modules.go": "package modules\n"},
		map[string]string{"internal/a.go": "y", "modules/notify/module.go": "package notify\n"},
		ClassifyOptions{},
	)
	res, err := Apply(repo, up, cls, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !containsStr(strings.Join(res.RegenModules, ","), "keep") || !containsStr(strings.Join(res.RegenModules, ","), "notify") {
		t.Fatalf("模块清单应含 keep 与 notify: %v", res.RegenModules)
	}
	if !filepathExists(filepath.Join(repo, "modules/modules.go")) {
		t.Fatal("modules.go 应被重生成")
	}
}

func filepathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
