package tmplinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/preflight"
	"github.com/gomooth/mooth/internal/tmplup"
)

// siblingRepo 兄弟目录定位家族仓（addmod e2e 同款：git-common-dir 定位
// mooth 根，取其父目录下的兄弟仓）。
func siblingRepo(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").CombinedOutput()
	if err != nil {
		t.Skipf("非 git 仓形态，跳过: %v", err)
	}
	moothRoot := filepath.Dir(strings.TrimSpace(string(out)))
	return filepath.Join(filepath.Dir(moothRoot), name)
}

// TestInitBornRepoUsesDotMoothLayout 出生仓落新布局：.mooth/origin 与
// .mooth/layout 随首提入库（首提含 .mooth/origin），旧落点 .mooth-origin 与
// .mooth-layout 不再出现在跟踪面。
func TestInitBornRepoUsesDotMoothLayout(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()

	if _, err := runIn(t, work, "app", Options{Source: up}); err != nil {
		t.Fatalf("init 应完成: %v", err)
	}
	target := filepath.Join(work, "app")
	ls := gitOut(t, target, "ls-files")
	for _, want := range []string{".mooth/origin", ".mooth/layout"} {
		if !strings.Contains(ls, want) {
			t.Fatalf("出生仓跟踪面缺 %s:\n%s", want, ls)
		}
	}
	for _, gone := range []string{".mooth-origin", ".mooth-layout"} {
		if strings.Contains(ls, gone) {
			t.Fatalf("出生仓跟踪面不应再含旧落点 %s:\n%s", gone, ls)
		}
	}
	first := gitOut(t, target, "show", "--name-only", "--format=")
	if !strings.Contains(first, ".mooth/origin") {
		t.Fatalf("首提应含 .mooth/origin:\n%s", first)
	}
}

// TestE2EInitFromRealTemplate 真实模板仓端到端真验：init 全链（含真编译
// 自检）。跳过档：-short 或兄弟目录无模板仓（独立 clone 形态）。依赖
// 本机 module cache（go build 拉依赖）；CI 的 -short 档天然跳过。
func TestE2EInitFromRealTemplate(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	tmpl := siblingRepo(t, "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmpl, "go.mod")); err != nil {
		t.Skipf("兄弟目录无模板仓（%s），跳过", tmpl)
	}
	setGitIdent(t)

	target := filepath.Join(t.TempDir(), "server-api")
	if err := Run(target, Options{Source: tmpl, Out: os.Stdout, Verify: preflight.BuildVerify}); err != nil {
		t.Fatalf("真实模板 init 全链应过: %v", err)
	}

	// 基线 = 兄弟仓最新 tag（本地 ls-remote 同样可用）
	tag, _, err := tmplup.LatestTag(tmpl)
	if err != nil {
		t.Fatalf("解析兄弟仓最新 tag 失败: %v", err)
	}
	o, found, err := tmplup.ReadOrigin(target)
	if err != nil || !found || o.Ref != tag {
		t.Fatalf("基线应为兄弟仓最新 tag %s: %+v found=%v err=%v", tag, o, found, err)
	}

	// config.toml：盘上有、跟踪面无
	if _, err := os.Stat(filepath.Join(target, "storage", "config", "config.toml")); err != nil {
		t.Fatalf("config.toml 应在盘: %v", err)
	}
	ls := gitOut(t, target, "ls-files")
	if strings.Contains(ls, "config.toml") {
		t.Fatalf("config.toml 不应被跟踪:\n%s", ls)
	}

	// .env：盘上有、跟踪面无（storage/.gitignore 白名单天然排除）
	if _, err := os.Stat(filepath.Join(target, "storage", "config", ".env")); err != nil {
		t.Fatalf(".env 应在盘: %v", err)
	}
	if strings.Contains(ls, ".env") {
		t.Fatalf(".env 不应被跟踪:\n%s", ls)
	}

	// 零 remote、单提交、干净树
	if out := gitOut(t, target, "remote"); out != "" {
		t.Fatalf("应零 remote，got %q", out)
	}
	if got := gitOut(t, target, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("应单提交，got %s", got)
	}
	if out := gitOut(t, target, "status", "--porcelain"); out != "" {
		t.Fatalf("首提后工作树应干净:\n%s", out)
	}
}
