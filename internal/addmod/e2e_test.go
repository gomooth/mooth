package addmod

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/synthmarket"
)

// siblingRepo 经 git 公共目录定位兄弟仓（worktree 与主检出同构可达——
// e2e 与检出位置解耦）。
func siblingRepo(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").CombinedOutput()
	if err != nil {
		t.Skipf("非 git 仓形态，跳过: %v", err)
	}
	moothRoot := filepath.Dir(strings.TrimSpace(string(out)))
	return filepath.Join(filepath.Dir(moothRoot), name)
}

// TestE2EInstallFromMarket 端到端：合成市场仓（本地 git remote 真链路、
// tag 取版——对真实市场仓 tag 状态免疫）→ ResolveSource（tag 缓存）→
// Install（闸+树+清单+配置段）→ 产物编译。
// 跳过档：-short 或兄弟仓不存在（独立 clone 形态）。
func TestE2EInstallFromMarket(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}

	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}
	tmpl := siblingRepo(t, "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmpl, "go.mod")); err != nil {
		t.Skipf("兄弟目录无模板仓（%s），跳过", tmpl)
	}

	work := t.TempDir()
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	// fresh clone 模板仓（装机形态）
	app := filepath.Join(work, "app")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", tmpl, app).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	// 本地配置（零依赖 sqlite 形态）
	if err := os.MkdirAll(filepath.Join(app, "storage", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(filepath.Join(app, "storage", "config", "config.example.toml"))
	os.WriteFile(filepath.Join(app, "storage", "config", "config.toml"), src, 0o644)

	// 安装（cwd=app：模块目录与配置相对路径形态）
	opts := Options{
		Name:     "rbac",
		Remote:   market, // 本地 git 仓作远端（真 clone 链路）
		Version:  "v1.0.0",
		CacheDir: filepath.Join(work, "market-cache"),
	}
	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	if err := Install(opts); err != nil {
		t.Fatalf("安装失败: %v", err)
	}

	// 产物断言：清单接线+树落位+装时基线
	manifest, _ := os.ReadFile(filepath.Join(app, "modules", "modules.go"))
	if m := string(manifest); !contains(m, "rbac.Module") {
		t.Fatal("清单应含 rbac.Module")
	}
	if _, err := os.Stat(filepath.Join(app, "modules", "rbac", "module.go")); err != nil {
		t.Fatal("模块树应落位")
	}
	if b, err := LoadBaseline(filepath.Join(app, "modules", "rbac")); err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}

	// 产物编译（真闭环——闸已保证特征齐备）
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("装后编译失败: %v\n%s", err, out)
	}
}

// TestE2EInstallGateRejectsOldTemplate 对拍闸拒绝路径：伪旧模板（无注入
// 位特征）→ 拒绝且零落盘。
func TestE2EInstallGateRejectsOldTemplate(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}

	app := t.TempDir()
	os.MkdirAll(filepath.Join(app, "modules"), 0o755)
	os.MkdirAll(filepath.Join(app, "internal", "registry"), 0o755)
	os.WriteFile(filepath.Join(app, "internal", "registry", "registry.go"),
		[]byte("package registry\n\nfunc RegisterRoutes() {}\n"), 0o644)

	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	err = Install(Options{Name: "rbac", Source: market})
	if err == nil {
		t.Fatal("旧模板（缺注入位）应拒绝安装")
	}
	if _, statErr := os.Stat(filepath.Join(app, "modules", "rbac")); statErr == nil {
		t.Fatal("闸失败零落盘")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
