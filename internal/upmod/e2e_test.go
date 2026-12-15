package upmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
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

// buildE2EMarket 合成市场仓 + 破坏闸 tag（rbac/1.0.0 删字段）+ 坏目标 tag
// （rbac/1.0.1-broken 移走 module.go——失败恢复注入）。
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

	// 0.2.1：在 0.2 之上再演进一步（模型加字段 + service 加函数）；声明随
	// tag 演进，模块 tag 承载版本
	write("modules/rbac/internal/model/thing.go", strings.Replace(synthmarket.ModelV2, "\tRemark string\n", "\tRemark string\n\tNote   string\n", 1))
	write("modules/rbac/service.go", synthmarket.SvcV2+"\nfunc Bye() string { return \"bye\" }\n")
	write("modules/rbac/.mooth-module.toml", synthmarket.Declaration("rbac", "0.2.1"))
	commit("v2.1")
	if err := synthmarket.Tag(market, "rbac", "0.2.1"); err != nil {
		t.Fatal(err)
	}

	// 1.0.0：破坏性——删 Remark 字段（旧有新无）
	write("modules/rbac/internal/model/thing.go", strings.Replace(synthmarket.ModelV2, "\tRemark string\n", "", 1))
	write("modules/rbac/.mooth-module.toml", synthmarket.Declaration("rbac", "1.0.0"))
	commit("v3-breaking")
	if err := synthmarket.Tag(market, "rbac", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	// 1.0.1-broken：坏目标——module.go 缺失（Install V4 校验失败注入）；
	// 预发布形态 tag，不被缺省取版选中
	if err := os.Remove(filepath.Join(market, "modules", "rbac", "module.go")); err != nil {
		t.Fatal(err)
	}
	commit("v4-broken")
	if err := synthmarket.Tag(market, "rbac", "1.0.1-broken"); err != nil {
		t.Fatal(err)
	}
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

// e2eInstall 装 0.1.0 到 app（合成市场真 clone 链路）。
func e2eInstall(t *testing.T, app, market, cache string) {
	t.Helper()
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "0.1.0", CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("安装 0.1 失败: %v", err)
	}
}

// e2eOpts 升级参数（目标版本可变）。输出缺省丢弃——要断言输出的用例自行换成
// 缓冲区。
func e2eOpts(app, market, cache, version string) Options {
	return Options{
		Name: "rbac", Remote: market, Version: version, CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
		Out:        io.Discard,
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
	err := Upgrade(e2eOpts(app, market, cache, "0.2.0"))
	if err == nil || !strings.Contains(err.Error(), "service.go") {
		t.Fatalf("脏树应拒绝且列文件: %v", err)
	}

	// revert（还原到装时形态）
	if err := os.WriteFile(svc, []byte(synthmarket.SvcV1), 0o644); err != nil {
		t.Fatal(err)
	}
	before := e2eTreeSnapshot(t, app)

	var buf bytes.Buffer
	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("干净升级失败: %v", err)
	}

	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("基线应 0.2.0: %v %v", b, err)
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

// TestE2EUpgradeBreakingGate 破坏闸：1.0.0 删字段 → 拒绝、树保持 0.2。
func TestE2EUpgradeBreakingGate(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)

	if err := Upgrade(e2eOpts(app, market, cache, "0.2.0")); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(e2eOpts(app, market, cache, "1.0.0"))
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

// TestE2EUpgradeBreakingGateLegacyBaseline 旧格式基线摊平：装 0.1 后把基线
// 手工改写为旧版格式（模型按文件路径嵌套存放、无 format 键，Thing 与 Extra
// 同记在一个文件名下——旧版 mooth 的快照形态），升级到拆分后的版本
// （Extra 独立成 extra.go + Thing 加字段）→ 不判破坏，报告落非破坏性变更，
// 升级后基线按新格式写回（format = 3，快照格式当前版本）。
func TestE2EUpgradeBreakingGateLegacyBaseline(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)

	// 市场源工作树直接改出拆分形态（--source 直通，无需 commit/tag；
	// 1.0.1-broken 拿掉了 module.go，一并还原保证安装校验过）
	write := func(rel, content string) {
		path := filepath.Join(market, filepath.FromSlash(rel))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("modules/rbac/module.go", synthmarket.ModuleGo)
	write("modules/rbac/internal/model/thing.go", "package model\n\ntype Thing struct {\n\tID     int64\n\tName   string\n\tRemark string\n}\n")
	write("modules/rbac/internal/model/extra.go", "package model\n\ntype Extra struct {\n\tID int64\n}\n")

	// 基线改写为旧版格式：Files 保真（判脏不受影响），Models 嵌套两文件形态
	moduleRoot := filepath.Join(app, "modules", "rbac")
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	legacy := struct {
		Version     string                                     `toml:"version"`
		Source      string                                     `toml:"source"`
		InstalledAt string                                     `toml:"installed_at"`
		Files       map[string]string                          `toml:"files"`
		Models      map[string]map[string][]addmod.StructField `toml:"models"`
	}{
		Version: b.Version, Source: b.Source, InstalledAt: b.InstalledAt, Files: b.Files,
		Models: map[string]map[string][]addmod.StructField{
			"internal/model/thing.go": {
				"Thing": {{Name: "ID", Type: "int64"}, {Name: "Name", Type: "string"}},
				"Extra": {{Name: "ID", Type: "int64"}},
			},
		},
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleRoot, addmod.BaselineFile), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	opts := e2eOpts(app, market, cache, "")
	opts.Source = market // 本地源直通：拆分形态直接取市场仓工作树
	opts.Out = &out
	if err := Upgrade(opts); err != nil {
		t.Fatalf("旧格式基线升级到拆分版本应放行: %v", err)
	}
	if !strings.Contains(out.String(), "非破坏性变更") || !strings.Contains(out.String(), "Remark") {
		t.Errorf("报告应含非破坏性变更段（Thing.Remark 新增）:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "装时基线已按新格式写回（format=3，记录模块版本与取版 ref）") {
		t.Errorf("旧格式基线升级应提示基线已按新格式写回:\n%s", out.String())
	}
	raw, err := os.ReadFile(filepath.Join(moduleRoot, addmod.BaselineFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "format = 3") {
		t.Fatalf("升级后基线应为新格式 format = 3:\n%s", raw)
	}
	nb, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || nb == nil || nb.Format != addmod.BaselineSnapshotFormat {
		t.Fatalf("升级后基线 Format 应为 %d: %+v %v", addmod.BaselineSnapshotFormat, nb, err)
	}
	if _, ok := nb.Models["Thing"]; !ok {
		t.Fatalf("新格式 Models 应以结构体名为键: %v", nb.Models)
	}
	if _, ok := nb.Models["Extra"]; !ok {
		t.Fatalf("拆分后的 Extra 应在快照中: %v", nb.Models)
	}
}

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

	err := Upgrade(e2eOpts(app, market, cache, "1.0.1-broken"))
	if err == nil {
		t.Fatal("坏目标应失败")
	}
	if !strings.Contains(err.Error(), "已恢复") {
		t.Fatalf("错误应说明已恢复: %v", err)
	}
	// 树与配置恢复（内容一致；基线文件时间戳字段差异在作用域内）
	e2eAssertScope(t, before, e2eTreeSnapshot(t, app))
	svc, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "service.go"))
	if string(svc) != synthmarket.SvcV1 {
		t.Fatalf("树应恢复 v1:\n%s", svc)
	}
	cfg, _ := os.ReadFile(filepath.Join(app, "storage", "config", "config.toml"))
	if !strings.Contains(string(cfg), "strict = false") {
		t.Fatalf("配置应恢复原文:\n%s", cfg)
	}
	if _, statErr := os.Stat(filepath.Join(app, ".mooth", "upgrade", "backup-rbac")); statErr == nil {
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
	opts := e2eOpts(app, market, cache, "0.2.0")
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

// e2eCommit 提交 app 的全部改动。
func e2eCommit(t *testing.T, app, msg string) {
	t.Helper()
	e2eGit(t, app, "add", "-A")
	e2eGit(t, app, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg)
}

// e2eGitOut app 内 git 命令的标准输出（只去掉末尾换行——git status --porcelain 的
// 行首空格表示「未暂存」，要留着）。
func e2eGitOut(t *testing.T, app string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", app}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimRight(string(out), "\n")
}

// e2eLocalThing 使用者对 rbac 模型文件的本地修改：把 package 下面的空行换成一行
// 注释（新版改的是结构体里的字段行，中间隔着一行，三方合并不冲突）。
func e2eLocalThing(t *testing.T) string {
	t.Helper()
	local := strings.Replace(synthmarket.ModelV1, "package model\n\ntype Thing struct {", "package model\n// 本地改动\ntype Thing struct {", 1)
	if local == synthmarket.ModelV1 {
		t.Fatal("合成模块的模型应含 ID 字段行")
	}
	return local
}

// e2eMergeApp 装好 0.1.0 并提交的 app（--merge 的合并基准取自 git 历史）。
func e2eMergeApp(t *testing.T) (app, market, cache string) {
	t.Helper()
	market = buildE2EMarket(t)
	app = e2eApp(t)
	cache = filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)
	e2eCommit(t, app, "installed")
	return app, market, cache
}

// TestE2EUpgradeMergeCommittedChange 已提交的本地修改 + --merge，无冲突：本地修改
// 与新版变更在同一文件里都在，模块升到新版，产物不暂存进 index，合并后的树编译通过。
func TestE2EUpgradeMergeCommittedChange(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	app, market, cache := e2eMergeApp(t)

	thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	e2eCommit(t, app, "local change")

	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Merge = true
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	got, _ := os.ReadFile(thing)
	if !strings.Contains(string(got), "本地改动") || !strings.Contains(string(got), "Remark string") {
		t.Fatalf("本地修改与新版字段应都在 thing.go:\n%s", got)
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("基线应推进到 0.2.0: %v %v", b, err)
	}
	if staged := e2eGitOut(t, app, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("升级产物不应暂存进 index:\n%s", staged)
	}

	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("合并后的树编译失败: %v\n%s", err, out)
	}
}

// TestE2EUpgradeMergeUncommittedChange 未提交的本地修改 + --merge：与已提交的修改
// 同样合并，合并结果只在工作区。
func TestE2EUpgradeMergeUncommittedChange(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	app, market, cache := e2eMergeApp(t)

	thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Merge = true
	if err := Upgrade(opts); err != nil {
		t.Fatalf("merge 升级失败: %v", err)
	}
	got, _ := os.ReadFile(thing)
	if !strings.Contains(string(got), "本地改动") || !strings.Contains(string(got), "Remark string") {
		t.Fatalf("未提交的本地修改应与新版变更合在一起:\n%s", got)
	}
	if status := e2eGitOut(t, app, "status", "--porcelain", "--", "modules/rbac/internal/model/thing.go"); status != " M modules/rbac/internal/model/thing.go" {
		t.Fatalf("合并结果应只在工作区（未暂存），git status 实得 %q", status)
	}
}

// TestE2EUpgradeMergeConflict 已提交的本地修改 + --merge，与新版改到同一行：模块
// 升到新版，冲突标记留在工作区，命令以非零结果结束并列出冲突文件。
func TestE2EUpgradeMergeConflict(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	app, market, cache := e2eMergeApp(t)

	// 本地改 service.go 同一行（v1→user；v2 同行改 v2）
	svc := filepath.Join(app, "modules", "rbac", "service.go")
	if err := os.WriteFile(svc, []byte("package rbac\n\nfunc Hello() string { return \"user\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e2eCommit(t, app, "local change")

	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Merge = true
	err := Upgrade(opts)
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("合并冲突应以 ErrMergeConflicts 结束，实得: %v", err)
	}
	if !strings.Contains(err.Error(), "service.go") {
		t.Fatalf("错误应列出冲突文件: %v", err)
	}
	got, _ := os.ReadFile(svc)
	if !strings.Contains(string(got), "<<<<<<<") {
		t.Fatalf("工作区应留冲突标记:\n%s", got)
	}
	thing, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go"))
	if string(thing) != synthmarket.ModelV2 {
		t.Fatalf("没有本地修改的文件应是新版内容:\n%s", thing)
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("冲突形态下模块已是新版，基线应为 0.2.0: %v %v", b, err)
	}
}

// TestE2EUpgradeMergeConsecutive 连续两次 --merge：第一次的合并结果提交之后，本地
// 改过的文件相对新版的装时原貌仍是本地修改，而这份原貌不在项目的 git 历史里——
// 装时内容从市场源的已装版本取，第二次合并照常完成，本地修改与两次新版的改动
// 都在，合并后的树编译通过。
func TestE2EUpgradeMergeConsecutive(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	app, market, cache := e2eMergeApp(t)

	thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	e2eCommit(t, app, "local change")

	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Merge = true
	if err := Upgrade(opts); err != nil {
		t.Fatalf("第一次 merge 升级失败: %v", err)
	}
	e2eCommit(t, app, "merged 0.2.0")
	// 0.2.0 的装时原貌从未进入项目的历史：历史里只有 v1 原貌、v1 加本地修改、
	// 合并结果三个版本
	thingPath := "modules/rbac/internal/model/thing.go"
	sum := sha256.Sum256([]byte(synthmarket.ModelV2))
	if _, ok := baselineContent(app, thingPath, hex.EncodeToString(sum[:])); ok {
		t.Fatal("夹具前提不成立：0.2.0 的装时原貌不应出现在项目的 git 历史里")
	}

	opts = e2eOpts(app, market, cache, "0.2.1")
	opts.Merge = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("第二次 merge 升级失败（装时内容应取自市场源的已装版本）: %v", err)
	}

	got, _ := os.ReadFile(thing)
	for _, want := range []string{"本地改动", "Remark string", "Note"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("合并后的 thing.go 应含 %q（本地修改与两版新版的改动都在）:\n%s", want, got)
		}
	}
	if svc, _ := os.ReadFile(filepath.Join(app, "modules", "rbac", "service.go")); !strings.Contains(string(svc), "bye") {
		t.Fatalf("0.2.1 的上游变更应就位:\n%s", svc)
	}
	if !strings.Contains(buf.String(), "合并 1 个文件") {
		t.Errorf("输出应说明合并了本地修改:\n%s", buf.String())
	}
	if staged := e2eGitOut(t, app, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("升级产物不应暂存进 index:\n%s", staged)
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.2.1" || b.Ref != "rbac/v0.2.1" {
		t.Fatalf("基线应推进到 0.2.1: %v %v", b, err)
	}

	old, _ := os.Getwd()
	os.Chdir(app)
	defer os.Chdir(old)
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		t.Fatalf("合并后的树编译失败: %v\n%s", err, out)
	}
}

// TestE2EUpgradeMergeMissingBase 装时内容在项目的 git 历史与市场源里都取不到（装后
// 没提交过原貌就被改掉，安装基线记录的市场源也已不可用）：写盘之前拒绝并列出
// 文件，仓里零改动，基线不推进。
func TestE2EUpgradeMergeMissingBase(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}
	market := buildE2EMarket(t)
	app := e2eApp(t)
	cache := filepath.Join(t.TempDir(), "cache")
	e2eInstall(t, app, market, cache)

	thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
	if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	e2eCommit(t, app, "edited before committing the installed tree") // 历史里只有改过的版本

	// 安装基线记录的市场源指向不存在的地址：已装版本在市场源与缓存里都取不到
	fxSetBaselineSource(t, app, market, filepath.Join(t.TempDir(), "gone-market"))

	before := e2eTreeSnapshot(t, app)
	opts := e2eOpts(app, market, cache, "0.2.0") // 新版照旧取自合成市场仓
	opts.Merge = true
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("装时内容找不到应拒绝")
	}
	for _, want := range []string{"thing.go", "装时内容", "--force"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误应含 %q: %v", want, err)
		}
	}
	after := e2eTreeSnapshot(t, app)
	for rel, hash := range before {
		if after[rel] != hash {
			t.Errorf("被拒绝时仓里不应有改动: %s", rel)
		}
	}
	for rel := range after {
		if _, ok := before[rel]; !ok {
			t.Errorf("被拒绝时仓里不应多出文件: %s", rel)
		}
	}
	b, err := addmod.LoadBaseline(filepath.Join(app, "modules", "rbac"))
	if err != nil || b == nil || b.Version != "0.1.0" {
		t.Fatalf("被拒绝时基线不应推进: %v %v", b, err)
	}
}

// TestE2EUpgradeMergeNeverTouchesStash 使用者的 stash 栈里已有一条无关的条目：
// --merge 升级全程不经过 stash——冲突形态与自检失败回滚形态之后，栈里仍是那一条，
// 工作区也没有弹出它的内容。
func TestE2EUpgradeMergeNeverTouchesStash(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, app string)
		verify func(t *testing.T, err error)
	}{
		{"合并冲突", func(t *testing.T, app string) {
			if err := os.WriteFile(filepath.Join(app, "modules", "rbac", "service.go"), []byte("package rbac\n\nfunc Hello() string { return \"user\" }\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e2eCommit(t, app, "local change")
		}, func(t *testing.T, err error) {
			if !errors.Is(err, ErrMergeConflicts) {
				t.Fatalf("应为合并冲突，实得: %v", err)
			}
		}},
		{"自检失败后恢复", func(t *testing.T, app string) {
			if err := os.WriteFile(filepath.Join(app, "modules", "rbac", "module.go"), []byte(synthmarket.ModuleGo+"\n// 本地改动\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, err error) {
			if err == nil {
				t.Fatal("自检失败应报错")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, market, cache := e2eMergeApp(t)
			notes := filepath.Join(app, "notes.txt")
			if err := os.WriteFile(notes, []byte("已提交的笔记\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e2eCommit(t, app, "notes")
			if err := os.WriteFile(notes, []byte("还没写完的笔记\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e2eGit(t, app, "-c", "user.name=t", "-c", "user.email=t@example.com", "stash", "push", "-m", "mine", "--", "notes.txt")
			before := e2eGitOut(t, app, "stash", "list")
			if before == "" || strings.Count(before, "\n") != 0 {
				t.Fatalf("夹具应放入恰好一条 stash，实得 %q", before)
			}
			tc.change(t, app)

			opts := e2eOpts(app, market, cache, "0.2.0")
			opts.Merge = true
			opts.Verify = func() error { return errors.New("boom") }
			tc.verify(t, Upgrade(opts))

			if after := e2eGitOut(t, app, "stash", "list"); after != before {
				t.Fatalf("升级不应动使用者的 stash，前 %q 后 %q", before, after)
			}
			if got, _ := os.ReadFile(notes); string(got) != "已提交的笔记\n" {
				t.Fatalf("使用者的 stash 不应被弹到工作区，notes.txt 实得:\n%s", got)
			}
		})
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
		Name: "notify", Remote: market, Version: "0.1.0", CacheDir: cache,
		ModulesDir: filepath.Join(app, "modules"),
		ConfigPath: filepath.Join(app, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("安装 notify 0.1 失败: %v", err)
	}
	e2eSetStrictValue(t, app)

	cfgPath := filepath.Join(app, "storage", "config", "config.toml")
	notifySectionBefore, ok := CaptureSection("notify", cfgPath)
	if !ok {
		t.Fatal("装后应有 [modules.notify] 段")
	}
	before := e2eTreeSnapshot(t, app)

	var buf bytes.Buffer
	opts := e2eOpts(app, market, cache, "0.2.0")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("升级 rbac 失败: %v", err)
	}

	// 全树 scope 断言：modules/notify/** 任何变化（含基线文件）即红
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

// TestE2EUpgradeMergeMixedDirtyShapes --merge 对两类混合形态的处理：已提交
// 修改与未提交修改并存、暂存区已有内容——判脏看工作树实况、合并照常进行，
// 在途改动不被冲掉、升级产物与使用者的暂存区互不相扰。
func TestE2EUpgradeMergeMixedDirtyShapes(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E")
	}

	t.Run("已提交与未提交修改并存", func(t *testing.T) {
		app, market, cache := e2eMergeApp(t)
		thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
		if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
			t.Fatal(err)
		}
		e2eCommit(t, app, "local change")
		moduleGo := filepath.Join(app, "modules", "rbac", "module.go")
		if err := os.WriteFile(moduleGo, []byte(synthmarket.ModuleGo+"\n// 在途改动\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		opts := e2eOpts(app, market, cache, "0.2.0")
		opts.Merge = true
		if err := Upgrade(opts); err != nil {
			t.Fatalf("并存形态的 merge 升级失败: %v", err)
		}
		got, _ := os.ReadFile(thing)
		if !strings.Contains(string(got), "本地改动") || !strings.Contains(string(got), "Remark string") {
			t.Fatalf("已提交修改应与新版变更合并:\n%s", got)
		}
		modGot, _ := os.ReadFile(moduleGo)
		if !strings.Contains(string(modGot), "在途改动") {
			t.Fatalf("未提交的在途改动不应被升级冲掉:\n%s", modGot)
		}
	})

	t.Run("暂存区已有内容", func(t *testing.T) {
		app, market, cache := e2eMergeApp(t)
		thing := filepath.Join(app, "modules", "rbac", "internal", "model", "thing.go")
		if err := os.WriteFile(thing, []byte(e2eLocalThing(t)), 0o644); err != nil {
			t.Fatal(err)
		}
		e2eCommit(t, app, "local change")
		moduleGo := filepath.Join(app, "modules", "rbac", "module.go")
		if err := os.WriteFile(moduleGo, []byte(synthmarket.ModuleGo+"\n// 已暂存的在途改动\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		e2eGitOut(t, app, "add", "modules/rbac/module.go")

		opts := e2eOpts(app, market, cache, "0.2.0")
		opts.Merge = true
		if err := Upgrade(opts); err != nil {
			t.Fatalf("暂存区有内容的 merge 升级失败: %v", err)
		}
		modGot, _ := os.ReadFile(moduleGo)
		if !strings.Contains(string(modGot), "已暂存的在途改动") {
			t.Fatalf("暂存的在途改动不应被升级冲掉:\n%s", modGot)
		}
		if staged := e2eGitOut(t, app, "diff", "--cached", "--name-only"); staged == "" {
			t.Fatal("升级不得清空使用者的暂存区")
		}
		if staged := e2eGitOut(t, app, "diff", "--cached", "--name-only", "--", "modules/rbac/internal/model/thing.go"); strings.Contains(staged, "thing.go") {
			t.Fatalf("升级产物不应进使用者的暂存区:\n%s", staged)
		}
	})
}
