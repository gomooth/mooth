package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// manifestSrc 构造清单形态样本（import 块含指定模块行）。
func manifestSrc(names ...string) string {
	var sb strings.Builder
	sb.WriteString("package modules\n\nimport (\n\t\"server-api/internal/global\"\n")
	for _, n := range names {
		fmt.Fprintf(&sb, "\t\"server-api/modules/%s\"\n", n)
	}
	sb.WriteString("\tsharedlang \"server-api/shared/lang\"\n\n\tfwmod \"github.com/gomooth/framework/module\"\n)\n\nvar all = []fwmod.IModule{}\n")
	return sb.String()
}

// TestDiffModules 清单差集：新增/移除模块名提取。
func TestDiffModules(t *testing.T) {
	old := manifestSrc("account", "example")
	cur := manifestSrc("account", "example", "pay")

	t.Run("新增模块", func(t *testing.T) {
		added, removed := diffModules(old, cur)
		if !slices.Equal(added, []string{"pay"}) || len(removed) != 0 {
			t.Fatalf("added=%v removed=%v, want added=[pay] removed=[]", added, removed)
		}
	})
	t.Run("移除模块", func(t *testing.T) {
		added, removed := diffModules(cur, old)
		if len(added) != 0 || !slices.Equal(removed, []string{"pay"}) {
			t.Fatalf("added=%v removed=%v, want added=[] removed=[pay]", added, removed)
		}
	})
	t.Run("完全相同双空", func(t *testing.T) {
		added, removed := diffModules(old, old)
		if len(added) != 0 || len(removed) != 0 {
			t.Fatalf("added=%v removed=%v, want 双空", added, removed)
		}
	})
	t.Run("旧清单为空串不panic", func(t *testing.T) {
		added, removed := diffModules("", cur)
		want := []string{"account", "example", "pay"}
		if !slices.Equal(added, want) || len(removed) != 0 {
			t.Fatalf("added=%v removed=%v, want added=%v", added, removed, want)
		}
	})
	t.Run("非清单文本按空集合", func(t *testing.T) {
		added, removed := diffModules("not a manifest", cur)
		want := []string{"account", "example", "pay"}
		if !slices.Equal(added, want) || len(removed) != 0 {
			t.Fatalf("added=%v removed=%v, want added=%v", added, removed, want)
		}
	})
}

// v4ModuleStub V4 模块根包 stub（var Module 标记，cmd 层 fixture 用）。
func v4ModuleStub(pkg string) string {
	return "package " + pkg + `

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`
}

// writeModuleDir 落一个 V4 模块目录到 modulesDir。
func writeModuleDir(t *testing.T, modulesDir, name, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(modulesDir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modulesDir, name, name+".go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRunRegenManifestIdempotent 二次重生成（清单已权威）→ no-diff 输出
// 「清单已是最新」（spec 测试节：CLI 级幂等 no-diff 输出）。
func TestRunRegenManifestIdempotent(t *testing.T) {
	dir := t.TempDir()
	writeModuleDir(t, dir, "example", v4ModuleStub("example"))

	if err := runRegen(dir, io.Discard); err != nil {
		t.Fatalf("首次重生成失败: %v", err)
	}
	var buf bytes.Buffer
	if err := runRegen(dir, &buf); err != nil {
		t.Fatalf("二次重生成失败: %v", err)
	}
	if !strings.Contains(buf.String(), "清单已是最新") {
		t.Fatalf("幂等重跑应输出已是最新, got:\n%s", buf.String())
	}
}

// TestRunRegenManifestV3Rejected 剩余模块为 V3 形态 → 报错透传（点名模块
// 与迁移指引），exit 前置错误（spec 测试节：V3 报错透传）。
func TestRunRegenManifestV3Rejected(t *testing.T) {
	dir := t.TempDir()
	writeModuleDir(t, dir, "example", v4ModuleStub("example"))
	writeModuleDir(t, dir, "pay", "package pay\n\nfunc Register() {}\n")

	var buf bytes.Buffer
	err := runRegen(dir, &buf)
	if err == nil {
		t.Fatal("V3 模块应报错")
	}
	for _, want := range []string{"pay", "TEMPLATE_LAYOUT_V3"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("V3 报错应含 %q, got %v", want, err)
		}
	}
}

// TestRunRegenManifestNotTemplateRoot modules 目录不存在 →「非模板仓根」
// 风格报错指路（沿 addconsumer 仓内措辞惯例, 不透传裸 OS 错误）。
func TestRunRegenManifestNotTemplateRoot(t *testing.T) {
	var buf bytes.Buffer
	err := runRegen(filepath.Join(t.TempDir(), "no-modules"), &buf)
	if err == nil {
		t.Fatal("目录缺失应报错")
	}
	for _, want := range []string{"非模板仓根", "模板仓根"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("报错应含 %q, got %v", want, err)
		}
	}
}

// TestReadOldManifest 旧清单读取三分支：正常读出 / 不存在按首跑
// （warn nil）/ 非不存在类失败（如路径被目录占位 EISDIR）返回 warn——
// 调用方据此输出警告而非静默按空集合。
func TestReadOldManifest(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "modules.go")

	// 不存在 → 首跑语义
	content, warn := readOldManifest(p)
	if warn != nil || content != nil {
		t.Fatalf("不存在应 (nil, nil), got (%q, %v)", content, warn)
	}

	// 正常
	if err := os.WriteFile(p, []byte("package modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	content, warn = readOldManifest(p)
	if warn != nil || string(content) != "package modules\n" {
		t.Fatalf("正常读取失败: content=%q warn=%v", content, warn)
	}

	// 路径被目录占位 → EISDIR 警告
	dirPath := filepath.Join(dir, "occupied")
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	_, warn = readOldManifest(dirPath)
	if warn == nil {
		t.Fatal("EISDIR 应返回 warn")
	}
}
