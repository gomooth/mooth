package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/relmod"
	"github.com/gomooth/mooth/internal/synthmarket"
)

// ---- 夹具助手（全程零联网：Verify / Freshness 一律注入替身） ----

const releaseTodayStub = "2026-06-01"

// releaseMarket 带市场元数据与锚文件的合成市场仓（rbac 0.2.0 为最新正式
// 版、HEAD 停在 0.2.0 提交——rbac 子树自该 tag 起零变更）。
func releaseMarket(t *testing.T) string {
	t.Helper()
	root, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}
	// 仓级 git 身份：Release 的提交走 marketmod.CommitPaths（不带 -c 身份）
	for _, args := range [][]string{{"config", "user.name", "mooth-relcmd-test"},
		{"config", "user.email", "relcmd@mooth.invalid"}} {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v 失败: %v\n%s", args, err, out)
		}
	}
	sha := synthRevParse(t, root)
	writeRel(t, root, ".mooth-market.toml", fmt.Sprintf(
		"upstream = \"https://example.invalid/market.git\"\nbaseline = \"%s\"\noverlay = [\"modules/\"]\n", sha))
	writeRel(t, root, "internal/registry/registry.go",
		"package registry\n\nfunc RegisterAdminRoleCheck() {}\n\nfunc RegisterAdminLoginGate() {}\n")
	writeRel(t, root, "internal/config/project.go",
		"package config\n\ntype Project struct {\n\tExtras map[string]interface{}\n}\n")
	if err := synthmarket.Commit(root, "市场元数据与锚点"); err != nil {
		t.Fatal(err)
	}
	return root
}

// releaseReady rbac 具备发布形态：0.2.0 之后一笔子树变更提交（模型加字段）
// 且变更记录带一条未发布条目。--bump minor → 0.3.0。
func releaseReady(t *testing.T) string {
	t.Helper()
	root := releaseMarket(t)
	writeRel(t, root, "modules/rbac/internal/model/thing.go",
		"package model\n\ntype Thing struct {\n\tID     int64\n\tName   string\n\tRemark string\n\tExtra  string\n}\n")
	writeRel(t, root, "modules/rbac/CHANGELOG.md",
		"# 变更记录\n\n"+synthmarket.Changelog("", "", []string{"模型 Thing 新增 Extra 字段"})+
			synthmarket.Changelog("0.2.0", "2026-01-02", nil)+
			synthmarket.Changelog("0.1.0", "2026-01-01", nil))
	if err := synthmarket.Commit(root, "rbac: 新增 Extra 字段"); err != nil {
		t.Fatal(err)
	}
	return root
}

// releaseOpts 命令层测试的替身注入基座。
func releaseOpts(root, name string, mutate func(*relmod.Options)) relmod.Options {
	o := relmod.Options{
		MarketRoot: root,
		Name:       name,
		Out:        &bytes.Buffer{},
		Verify:     func(root string) error { return nil },
		Freshness:  func(root string) (int, error) { return 0, nil },
		Today:      func() string { return releaseTodayStub },
	}
	if mutate != nil {
		mutate(&o)
	}
	return o
}

func releaseOut(o relmod.Options) string {
	return o.Out.(*bytes.Buffer).String()
}

func synthRevParse(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-parse 失败: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeRel(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- Step 1 四个测试 ----

func TestRunReleaseModuleRendersPlan(t *testing.T) {
	o := releaseOpts(releaseReady(t), "rbac", func(o *relmod.Options) { o.Bump = "minor" })
	if code := runReleaseModule(o); code != 0 {
		t.Fatalf("发布成功应返回 0，实际 %d，输出: %s", code, releaseOut(o))
	}
	out := releaseOut(o)
	for _, want := range []string{"模块: rbac", "打 tag: rbac/v0.3.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("输出应含 %q，实际:\n%s", want, out)
		}
	}
}

func TestRunReleaseModuleNothingToRelease(t *testing.T) {
	o := releaseOpts(releaseMarket(t), "rbac", func(o *relmod.Options) { o.Bump = "minor" })
	if code := runReleaseModule(o); code != 0 {
		t.Fatalf("无需发布应返回 0，实际 %d，输出: %s", code, releaseOut(o))
	}
	out := releaseOut(o)
	if !strings.Contains(out, "无需发布") || !strings.Contains(out, "rbac") || !strings.Contains(out, "0.2.0") {
		t.Fatalf("输出应含「无需发布」与最新版本，实际:\n%s", out)
	}
}

func TestRunReleaseModuleError(t *testing.T) {
	// 空目录非市场仓形态 → 校验链第一步即拒
	o := releaseOpts(t.TempDir(), "rbac", func(o *relmod.Options) { o.Bump = "minor" })
	if code := runReleaseModule(o); code != 1 {
		t.Fatalf("校验失败应返回 1，实际 %d，输出: %s", code, releaseOut(o))
	}
	if out := releaseOut(o); !strings.HasPrefix(out, "❌") {
		t.Fatalf("输出应以 ❌ 开头，实际:\n%s", out)
	}
}

func TestReleaseModuleFlagMutex(t *testing.T) {
	o := releaseOpts(releaseReady(t), "rbac", func(o *relmod.Options) {
		o.Bump = "minor"
		o.Version = "0.3.0"
	})
	if code := runReleaseModule(o); code != 1 {
		t.Fatalf("互斥校验失败应返回 1，实际 %d，输出: %s", code, releaseOut(o))
	}
	if out := releaseOut(o); !strings.Contains(out, "互斥") {
		t.Fatalf("输出应含「互斥」，实际:\n%s", out)
	}
}
