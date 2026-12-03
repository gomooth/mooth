package upmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/synthmarket"
)

// e2eSiblingRepo 经 git 公共目录定位兄弟仓（worktree 与主检出同构可达）。
func e2eSiblingRepo(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").CombinedOutput()
	if err != nil {
		t.Skipf("非 git 仓形态，跳过: %v", err)
	}
	moothRoot := filepath.Dir(strings.TrimSpace(string(out)))
	return filepath.Join(filepath.Dir(moothRoot), name)
}

// e2eGit 临时仓 git 操作。
func e2eGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// buildE2EMarket 合成市场仓 + 破坏闸 tag（v3.0.0 删字段）+ 坏目标 tag
// （v4broken 移走 module.go——失败恢复注入）。
func buildE2EMarket(t *testing.T) string {
	t.Helper()
	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}
	write := func(rel, content string) {
		path := filepath.Join(market, filepath.FromSlash(rel))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) {
		e2eGit(t, market, "add", "-A")
		e2eGit(t, market, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg)
	}

	// v3.0.0：破坏性——删 Remark 字段（旧有新无）
	write("modules/rbac/internal/model/thing.go", strings.Replace(synthmarket.ModelV2, "\tRemark string\n", "", 1))
	commit("v3-breaking")
	e2eGit(t, market, "tag", "v3.0.0")

	// v4broken：坏目标——module.go 缺失（Install V4 校验失败注入）
	if err := os.Remove(filepath.Join(market, "modules", "rbac", "module.go")); err != nil {
		t.Fatal(err)
	}
	commit("v4-broken")
	e2eGit(t, market, "tag", "v4broken")
	return market
}

// e2eApp fresh clone 模板仓 + 本地 sqlite 配置。
func e2eApp(t *testing.T) string {
	t.Helper()
	tmpl := e2eSiblingRepo(t, "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmpl, "go.mod")); err != nil {
		t.Skipf("兄弟目录无模板仓（%s），跳过", tmpl)
	}
	work := t.TempDir()
	app := filepath.Join(work, "app")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", tmpl, app).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	// 模板仓开发中间态（本地 replace 指向未发布依赖）无法在临时目录
	// 解析：跳过，发布态（replace 撤除后）自动恢复运行
	gomodBytes, err := os.ReadFile(filepath.Join(app, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gomodBytes), "=> ../mq") {
		t.Skip("模板仓处于开发中间态（本地 replace + 未发布依赖），跳过——发布态自动恢复")
	}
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
	return app
}

// e2eInstall 装 v1.0.0 到 app（合成市场真 clone 链路）。
func e2eInstall(t *testing.T, app, market, cache string) {
	t.Helper()
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "v1.0.0", CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("安装 v1 失败: %v", err)
	}
}

// e2eOpts 升级参数（目标版本可变）。
func e2eOpts(app, market, cache, version string) Options {
	return Options{
		Name: "rbac", Remote: market, Version: version, CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
	}
}

// e2eSetStrictValue 预置配置用户值（把 install 追加的注释键改为实值行）。
func e2eSetStrictValue(t *testing.T, app string) {
	t.Helper()
	path := filepath.Join(app, "storage", "config", "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := strings.Replace(string(data), "# strict = true", "strict = false", 1)
	if cfg == string(data) {
		t.Fatal("配置应含 strict 注释键（install 追加形态）")
	}
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

// e2eTreeSnapshot 全仓文件哈希快照（排除 .git）。
func e2eTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// e2eAssertScope 写盘作用域断言：前后差异恰落在模块树/清单/该模块配置段。
func e2eAssertScope(t *testing.T, before, after map[string]string) {
	t.Helper()
	inScope := func(rel string) bool {
		return strings.HasPrefix(rel, "modules/rbac/") ||
			rel == "modules/modules.go" ||
			rel == "storage/config/config.toml"
	}
	for rel, hash := range after {
		if before[rel] != hash && !inScope(rel) {
			t.Errorf("作用域外文件被改动: %s", rel)
		}
	}
	for rel := range before {
		if _, ok := after[rel]; !ok && !inScope(rel) {
			t.Errorf("作用域外文件被删除: %s", rel)
		}
	}
}

// TestE2EUpgradeCycle 全链：装 v1 → 制脏 → 拒绝（列文件）→ 还原 → 升级
// v2 → 基线/配置值/作用域/编译全断言。
func TestE2EUpgradeCycle(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	e2eSetStrictValue(t, app)

	svc := filepath.Join(app, "modules", "rbac", "service.go")
	userSvc := synthmarket.SvcV1 + "\n// 本地改动\n"
	if err := os.WriteFile(svc, []byte(userSvc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 脏树拒绝：报文含文件名
	err := Upgrade(e2eOpts(app, market, cache, "v2.0.0"))
	if err == nil || !strings.Contains(err.Error(), "service.go") {
		t.Fatalf("脏树应拒绝且列文件: %v", err)
	}

	// revert（还原到装时形态）
	if err := os.WriteFile(svc, []byte(synthmarket.SvcV1), 0o644); err != nil {
		t.Fatal(err)
	}
	before := e2eTreeSnapshot(t, app)

	var buf bytes.Buffer
	opts := e2eOpts(app, market, cache, "v2.0.0")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("干净升级失败: %v", err)
	}

	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "v2.0.0" {
		t.Fatalf("基线应 v2.0.0: %v %v", b, err)
	}
	if got, _ := os.ReadFile(svc); string(got) != synthmarket.SvcV2 {
		t.Fatalf("service 应为 v2 内容:\n%s", got)
	}
	cfg, _ := os.ReadFile(filepath.Join(app, "storage", "config", "config.toml"))
	if !strings.Contains(string(cfg), "strict = false") {
		t.Fatalf("配置用户值应保留:\n%s", cfg)
	}
	e2eAssertScope(t, before, e2eTreeSnapshot(t, app))

	// 产物编译（真闭环）
	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("升级后编译失败: %v\n%s", err, out)
	}
}

// TestE2EUpgradeBreakingGate 破坏闸：v3.0.0 删字段 → 拒绝、树保持 v2。
func TestE2EUpgradeBreakingGate(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)

	if err := Upgrade(e2eOpts(app, market, cache, "v2.0.0")); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(e2eOpts(app, market, cache, "v3.0.0"))
	if err == nil {
		t.Fatal("破坏性变更应拒绝")
	}
	if !strings.Contains(err.Error(), "Remark") {
		t.Fatalf("拒绝报文应含被删字段名: %v", err)
	}
	model, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go"))
	if string(model) != synthmarket.ModelV2 {
		t.Fatalf("拒绝形态树保持 v2:\n%s", model)
	}
}

// TestE2EUpgradeRestoreOnBadTarget 失败恢复：坏目标 tag → 原样恢复。
func TestE2EUpgradeRestoreOnBadTarget(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	e2eSetStrictValue(t, app)
	before := e2eTreeSnapshot(t, app)

	err := Upgrade(e2eOpts(app, market, cache, "v4broken"))
	if err == nil {
		t.Fatal("坏目标应失败")
	}
	if !strings.Contains(err.Error(), "已恢复") {
		t.Fatalf("错误应说明已恢复: %v", err)
	}
	// 树与配置恢复（内容一致；.mooth-install 时间戳字段差异在作用域内）
	e2eAssertScope(t, before, e2eTreeSnapshot(t, app))
	svc, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "service.go"))
	if string(svc) != synthmarket.SvcV1 {
		t.Fatalf("树应恢复 v1:\n%s", svc)
	}
	cfg, _ := os.ReadFile(filepath.Join(app, "storage", "config", "config.toml"))
	if !strings.Contains(string(cfg), "strict = false") {
		t.Fatalf("配置应恢复原文:\n%s", cfg)
	}
	if _, statErr := os.Stat(filepath.Join(app, ".mooth-upgrade-backup-rbac")); statErr == nil {
		t.Fatal("备份目录不应残留")
	}
}

// TestE2EUpgradeForce --force：脏树明示丢弃后成功。
func TestE2EUpgradeForce(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)

	svc := filepath.Join(app, "modules", "rbac", "service.go")
	if err := os.WriteFile(svc, []byte(synthmarket.SvcV1+"\n// 本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := e2eOpts(app, market, cache, "v2.0.0")
	opts.Force = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("force 升级失败: %v", err)
	}
	if got, _ := os.ReadFile(svc); string(got) != synthmarket.SvcV2 {
		t.Fatalf("force 后应为 v2:\n%s", got)
	}
	if !strings.Contains(buf.String(), "service.go") {
		t.Fatalf("输出应明示丢弃文件: %q", buf.String())
	}
}

// TestE2EUpgradeMergeClean --merge 干净合并：用户改 A、上游改 B。
func TestE2EUpgradeMergeClean(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	// 装后 commit（merge 前提：git 基线干净）
	e2eGit(t, app, "add", "-A")
	e2eGit(t, app, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "installed")

	userMod := synthmarket.ModuleGo + "\n// 用户修改\n"
	if err := os.WriteFile(filepath.Join(app, "modules", "rbac", "module.go"), []byte(userMod), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := e2eOpts(app, market, cache, "v2.0.0")
	opts.Merge = true
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "module.go"))
	if string(got) != userMod {
		t.Fatalf("用户修改应经 pop 归位:\n%s", got)
	}
	svc, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "service.go"))
	if string(svc) != synthmarket.SvcV2 {
		t.Fatalf("上游变更应就位:\n%s", svc)
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "v2.0.0" {
		t.Fatalf("基线 v2.0.0 且不被 pop 覆写: %v %v", b, err)
	}
}

// TestE2EUpgradeMergeConflict --merge 冲突：升级成功、冲突留工作区。
func TestE2EUpgradeMergeConflict(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	e2eGit(t, app, "add", "-A")
	e2eGit(t, app, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "installed")

	// 用户改 service.go 同一行（v1→user；v2 同行改 v2）
	svc := "package rbac\n\nfunc Hello() string { return \"user\" }\n"
	if err := os.WriteFile(filepath.Join(app, "modules", "rbac", "service.go"), []byte(svc), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := e2eOpts(app, market, cache, "v2.0.0")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	err := Upgrade(opts)
	if err != nil {
		t.Fatalf("pop 冲突≠升级失败（应 nil）: %v", err)
	}
	if !strings.Contains(buf.String(), "合并冲突") {
		t.Fatalf("输出应说明合并冲突: %q", buf.String())
	}
	got, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "service.go"))
	if !strings.Contains(string(got), "<<<<<<<") {
		t.Fatalf("工作区应留冲突标记:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "v2.0.0" {
		t.Fatalf("冲突形态基线仍 v2.0.0: %v %v", b, err)
	}
}

// TestE2EUpgradeSiblingUntouched 升级隔离：双模块装（rbac+notify）后
// 升级 rbac——兄弟模块 notify 的树、装时基线、配置段零感知（升级按
// 模块独立作用，非单模块仓假设）。
func TestE2EUpgradeSiblingUntouched(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	// 第二模块（零依赖静态模块）
	if err := addmod.Install(addmod.Options{
		Name: "notify", Remote: market, Version: "v1.0.0", CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("安装 notify v1 失败: %v", err)
	}
	e2eSetStrictValue(t, app)

	cfgPath := filepath.Join(app, "storage", "config", "config.toml")
	notifySectionBefore, ok := CaptureSection("notify", cfgPath)
	if !ok {
		t.Fatal("装后应有 [modules.notify] 段")
	}
	before := e2eTreeSnapshot(t, app)

	var buf bytes.Buffer
	opts := e2eOpts(app, market, cache, "v2.0.0")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("升级 rbac 失败: %v", err)
	}

	// 全树 scope 断言：modules/notify/** 任何变化（含 .mooth-install 基线）即红
	e2eAssertScope(t, before, e2eTreeSnapshot(t, app))

	// notify 装时基线逐字节未变（快照已覆盖——显式断言给失败信息点名语义）
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "notify"))
	if err != nil || b == nil {
		t.Fatalf("notify 基线应仍在: %v %v", b, err)
	}

	// notify 配置段原文未变（rbac 段回放不误伤兄弟段）
	notifySectionAfter, ok := CaptureSection("notify", cfgPath)
	if !ok || notifySectionAfter != notifySectionBefore {
		t.Fatalf("notify 配置段应零变化:\n前: %q\n后: %q", notifySectionBefore, notifySectionAfter)
	}

	// 升级后编译（双模块态）
	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("升级后编译失败: %v\n%s", err, out)
	}
}
