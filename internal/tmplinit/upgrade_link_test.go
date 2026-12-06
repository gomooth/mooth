package tmplinit

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/gomooth/mooth/internal/tmplup"
)

// TestInitBornRepoUpgradesStandardFlow init 出生的仓直接走标准升级流程：
// 基线出生即立 → 无首跑自举（自举无 --yes 仅报告不写盘——若走了自举，
// 文件不演进，本测试即红）。
func TestInitBornRepoUpgradesStandardFlow(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t) // v0.1.0
	work := t.TempDir()
	t.Chdir(work)

	// init 出生（Verify nil 跳过编译自检——升级衔接关注点不在编译）
	if err := Run("app", Options{Source: up, Verify: nil, Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(work, "app")
	o, found, err := tmplup.ReadOrigin(app)
	if err != nil || !found || o.Ref != "v0.1.0" {
		t.Fatalf("出生基线应为 v0.1.0: %+v found=%v err=%v", o, found, err)
	}

	// 上游演化到 v0.2.0：平台壳演进 + 新模板模块
	mkTree(t, up, map[string]string{
		"internal/a.go":            "package internal // v2\n",
		"modules/notify/module.go": moduleGo("notify"),
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	// 标准升级——【无 --yes】：init 出生的仓不该要求首跑确认
	if err := tmplup.Upgrade(app, tmplup.Options{Source: up, Tag: "v0.2.0", Out: io.Discard}); err != nil {
		t.Fatalf("标准升级应直接执行: %v", err)
	}

	// 演化送达
	if data, err := os.ReadFile(filepath.Join(app, "internal", "a.go")); err != nil || string(data) != "package internal // v2\n" {
		t.Fatalf("平台壳演进应接收: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(app, "modules", "notify", "module.go")); err != nil {
		t.Fatalf("新模板模块应接收: %v", err)
	}
	// 基线推进
	o, _, err = tmplup.ReadOrigin(app)
	if err != nil || o.Ref != "v0.2.0" {
		t.Fatalf("升级后基线应推进到 v0.2.0: %+v err=%v", o, err)
	}
}
