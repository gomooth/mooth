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
	skipIfTemplateDevState(t, tmpl)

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
	src, err := os.ReadFile(filepath.Join(app, "storage", "config", "config.example.toml"))
	if err != nil {
		t.Fatalf("读 config.example 失败: %v", err)
	}
	if werr := os.WriteFile(filepath.Join(app, "storage", "config", "config.toml"), src, 0o644); werr != nil {
		t.Fatal(werr)
	}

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

// TestE2EDualModuleInstall 双模块共存安装：rbac + notify 同源连装——
// 树/清单/配置段/装时基线并存，重复安装按名精确拒绝（平台泛化实证，
// 非单模块专属假设）。
func TestE2EDualModuleInstall(t *testing.T) {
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
	skipIfTemplateDevState(t, tmpl)

	work := t.TempDir()
	app := filepath.Join(work, "app")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", tmpl, app).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(app, "storage", "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcCfg, err := os.ReadFile(filepath.Join(app, "storage", "config", "config.example.toml"))
	if err != nil {
		t.Fatalf("读 config.example 失败: %v", err)
	}
	if werr := os.WriteFile(filepath.Join(app, "storage", "config", "config.toml"), srcCfg, 0o644); werr != nil {
		t.Fatal(werr)
	}

	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)

	for _, name := range []string{"rbac", "notify"} {
		if err := Install(Options{
			Name:     name,
			Remote:   market,
			Version:  "v1.0.0",
			CacheDir: filepath.Join(work, "market-cache"),
		}); err != nil {
			t.Fatalf("安装 %s 失败: %v", name, err)
		}
	}

	// 双子树
	for _, name := range []string{"rbac", "notify"} {
		if _, err := os.Stat(filepath.Join(app, "modules", name, "module.go")); err != nil {
			t.Fatalf("modules/%s 树应落位: %v", name, err)
		}
		b, err := LoadBaseline(filepath.Join(app, "modules", name))
		if err != nil || b == nil {
			t.Fatalf("modules/%s 装时基线应存在: %v %v", name, b, err)
		}
	}

	// 清单双条目
	manifest, _ := os.ReadFile(filepath.Join(app, "modules", "modules.go"))
	if m := string(manifest); !contains(m, "rbac.Module") || !contains(m, "notify.Module") {
		t.Fatalf("清单应含双模块接线: %s", m)
	}

	// 配置双段
	cfg, _ := os.ReadFile(filepath.Join(app, "storage", "config", "config.toml"))
	if c := string(cfg); !contains(c, "[modules.rbac]") || !contains(c, "[modules.notify]") {
		t.Fatalf("配置应含双模块段: %s", c)
	}

	// 重复安装按名精确拒绝（已有 rbac+notify，再装 notify）
	if err := Install(Options{Name: "notify", Remote: market, Version: "v1.0.0", CacheDir: filepath.Join(work, "market-cache")}); err == nil {
		t.Fatal("重复安装 notify 应拒绝")
	} else if !contains(err.Error(), "重复安装拒绝") {
		t.Errorf("拒绝信息应点名重复安装: %v", err)
	}

	// 产物编译（双模块接线零冲突）
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("装后编译失败: %v\n%s", err, out)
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

// TestE2EListModules 端到端：合成市场仓（含索引）→ LoadIndex 正常
// （双模块、零漂移、requires 聚合）+ 双向漂移变体红。
func TestE2EListModules(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}

	// 正常态：双模块零漂移
	entries, drift, err := LoadIndex(market)
	if err != nil {
		t.Fatalf("LoadIndex 失败: %v", err)
	}
	if len(entries) != 2 || entries[0].Name != "notify" || entries[1].Name != "rbac" {
		t.Errorf("条目应双模块按名排序: %+v", entries)
	}
	if len(drift.TreeOnly) != 0 || len(drift.IndexOnly) != 0 {
		t.Errorf("应零漂移: %+v", drift)
	}
	if len(entries[1].Requires) != 3 {
		t.Errorf("rbac requires 应聚合 3 条（.mooth-module 声明）: %v", entries[1].Requires)
	}
	// Build 尾态=v2 提交：索引 version 须随 tag 演进（v2.0.0）
	if entries[1].Version != "v2.0.0" {
		t.Errorf("rbac 索引 version 应 v2.0.0（随 tag 演进）: %q", entries[1].Version)
	}
	if entries[0].Version != "v1.0.0" {
		t.Errorf("notify 索引 version 应 v1.0.0（静态模块）: %q", entries[0].Version)
	}

	// 变体一：树有目录索引无（漏登记）——clone 后删索引条目
	missReg := cloneDir(t, market)
	removeIndexEntry(t, missReg, "notify")
	_, drift, err = LoadIndex(missReg)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.TreeOnly) != 1 || drift.TreeOnly[0] != "notify" {
		t.Errorf("漏登记应红: %+v", drift)
	}

	// 变体二：索引有条目树无（索引幻觉）——clone 后删模块目录
	ghost := cloneDir(t, market)
	if err := os.RemoveAll(filepath.Join(ghost, "modules", "notify")); err != nil {
		t.Fatal(err)
	}
	_, drift, err = LoadIndex(ghost)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.IndexOnly) != 1 || drift.IndexOnly[0] != "notify" {
		t.Errorf("索引幻觉应红: %+v", drift)
	}
}

// cloneDir 目录级浅拷（e2e 变体改造用——不经 git，纯文件面）。
func cloneDir(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatalf("cloneDir 失败: %v", err)
	}
	return dst
}

// removeIndexEntry 从索引文件删指定模块的 [[module]] 块（按段切）。
func removeIndexEntry(t *testing.T, market, name string) {
	t.Helper()
	path := filepath.Join(market, ".mooth-index.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	cur := ""
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "[[module]]") && cur != "" {
			blocks = append(blocks, cur)
			cur = ""
		}
		if strings.HasPrefix(line, "[[module]]") || cur != "" || strings.HasPrefix(line, "#") {
			cur += line + "\n"
		}
	}
	if cur != "" {
		blocks = append(blocks, cur)
	}
	var kept []string
	for _, b := range blocks {
		if strings.Contains(b, "name = \""+name+"\"") {
			continue
		}
		kept = append(kept, b)
	}
	if err := os.WriteFile(path, []byte(strings.Join(kept, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// skipIfTemplateDevState 模板仓开发中间态（本地 replace 指向未发布依赖）
// 无法在临时目录解析：跳过，发布态（replace 撤除后）自动恢复运行
func skipIfTemplateDevState(t *testing.T, tmpl string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(tmpl, "go.mod"))
	if err != nil {
		t.Skipf("读模板仓 go.mod 失败: %v", err)
	}
	if strings.Contains(string(raw), "=> ../mq") {
		t.Skip("模板仓处于开发中间态（本地 replace + 未发布依赖），跳过——发布态自动恢复")
	}
}
