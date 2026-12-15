package upmod

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/gomooth/mooth/internal/addmod"
)

const (
	fxModuleGo = "package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n\ntype module struct{}\n"
	fxAcctGo   = "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n\ntype module struct{}\n"
	fxModelV1  = "package model\n\ntype Thing struct {\n\tID int64\n\tName string\n}\n"
	fxModelV2  = "package model\n\ntype Thing struct {\n\tID int64\n\tName string\n\tRemark string\n}\n"
	fxSvcV1    = "package rbac\n\nfunc Hello() string { return \"v1\" }\n"
	fxSvcV2    = "package rbac\n\nfunc Hello() string { return \"v2\" }\n"
	// fxSvcRewritten 市场仓改写已装版本后的 service.go（与任何装出的内容都不同）
	fxSvcRewritten = "package rbac\n\nfunc Hello() string { return \"rewritten\" }\n"
)

// fxWrite 夹具写文件。
func fxWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fxGit 临时仓 git 操作。
func fxGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// fxCommit 暂存并提交（免全局 git 配置）。
func fxCommit(t *testing.T, dir, msg string) {
	t.Helper()
	fxGit(t, dir, "add", "-A")
	fxGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg)
}

// buildFxFixture 市场源（模块 tag rbac/v0.1.0、rbac/v0.2.0 + 坏目标
// rbac/0.3.0-broken，声明带 version）+ 目标仓。
func buildFxFixture(t *testing.T) (market, target, cache string) {
	t.Helper()
	base := t.TempDir()
	market = filepath.Join(base, "market")
	target = filepath.Join(base, "target")
	cache = filepath.Join(base, "cache")

	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/service.go", fxSvcV1)
	fxWrite(t, market, "modules/rbac/internal/model/thing.go", fxModelV1)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.1.0\"\n")
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "v1")
	fxGit(t, market, "tag", "rbac/v0.1.0")

	fxWrite(t, market, "modules/rbac/service.go", fxSvcV2)
	fxWrite(t, market, "modules/rbac/internal/model/thing.go", fxModelV2)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.2.0\"\n")
	fxCommit(t, market, "v2")
	fxGit(t, market, "tag", "rbac/v0.2.0")

	// 坏目标：module.go 被移走（Install 的 V4 校验失败——失败恢复注入）；
	// 预发布形态 tag，不被缺省取版选中
	os.Remove(filepath.Join(market, "modules", "rbac", "module.go"))
	fxCommit(t, market, "broken")
	fxGit(t, market, "tag", "rbac/v0.3.0-broken")

	fxWrite(t, target, "go.mod", "module server-api\n\ngo 1.27\n")
	fxWrite(t, target, "modules/modules.go", "package modules\n\nvar all = []interface{}{account.Module}\n")
	fxWrite(t, target, "modules/account/module.go", fxAcctGo)
	fxWrite(t, target, "storage/config/config.toml", "[app]\nid = \"x\"\n\n[modules.rbac]\nstrict = false\n")
	return market, target, cache
}

// fxInstall 从市场装指定 tag 到目标仓。
func fxInstall(t *testing.T, market, target, cache, version string) {
	t.Helper()
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: version, CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("安装 %s 失败: %v", version, err)
	}
}

// fxUpgradeOpts 标准升级参数（可变注入）。输出缺省丢弃——要断言输出的用例自行
// 换成缓冲区。
func fxUpgradeOpts(market, target, cache, version string) Options {
	return Options{
		Name: "rbac", Remote: market, Version: version, CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
		Out:        io.Discard,
	}
}

// fxRead 读文件内容（不存在返回空串）。
func fxRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// TestUpgradeNoBaseline 无基线（存量安装形态）：拒绝+重装指引。
func TestUpgradeNoBaseline(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	if err := os.Remove(filepath.Join(target, "modules", "rbac", addmod.BaselineFile)); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0"))
	if err == nil {
		t.Fatal("无基线应拒绝")
	}
	if !strings.Contains(err.Error(), "remove-module") || !strings.Contains(err.Error(), "add-module") {
		t.Fatalf("错误应指路重装获得基线: %v", err)
	}
}

// TestUpgradeLocalBaseline local: 基线（非 git 本地源装出）：拒绝+指引。
func TestUpgradeLocalBaseline(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	plain := filepath.Join(t.TempDir(), "plain")
	fxWrite(t, plain, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, plain, "modules/rbac/service.go", fxSvcV1)
	fxWrite(t, plain, "modules/rbac/internal/model/thing.go", fxModelV1)
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Source: plain,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0"))
	if err == nil {
		t.Fatal("local 基线应拒绝")
	}
	if !strings.Contains(err.Error(), "无升级基线") {
		t.Fatalf("错误应说明无升级基线: %v", err)
	}
}

// TestUpgradeClean 干净升级：新基线/新内容/配置值保留/Verify 调过一次。
func TestUpgradeClean(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")

	called := 0
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Verify = func() error { called++; return nil }
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("干净升级失败: %v", err)
	}
	if called != 1 {
		t.Fatalf("Verify 应恰调一次, 实调 %d", called)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有新基线: %v %v", b, err)
	}
	if b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("新基线 Version/Ref = %q/%q, want 0.2.0/rbac/v0.2.0", b.Version, b.Ref)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcV2 {
		t.Fatalf("service.go 应为 v2 内容:\n%s", got)
	}
	cfg := fxRead(t, filepath.Join(target, "storage", "config", "config.toml"))
	if !strings.Contains(cfg, "strict = false") {
		t.Fatalf("配置用户值 strict = false 应保留:\n%s", cfg)
	}
	if !strings.Contains(cfg, "# db_connect") {
		t.Fatalf("新版缺省注释键应保留:\n%s", cfg)
	}
	if !strings.Contains(fxRead(t, filepath.Join(target, "modules", "modules.go")), "rbac.Module") {
		t.Fatal("清单应含 rbac.Module")
	}
}

// TestUpgradeIdempotent 同版幂等：已是该版本、零写盘（mtime 不变）。
func TestUpgradeIdempotent(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	if err := Upgrade(opts); err != nil {
		t.Fatal(err)
	}
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	before, _ := os.Stat(svc)
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("同版再升应幂等: %v", err)
	}
	after, _ := os.Stat(svc)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("同版再升零写盘（mtime 应不变）")
	}
	if !strings.Contains(buf.String(), "已是该版本") {
		t.Fatalf("输出应含已是该版本: %q", buf.String())
	}
}

// TestUpgradeDirtyRefused 脏树拒绝：报文含改动文件与出路。
func TestUpgradeDirtyRefused(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	if err := os.WriteFile(svc, []byte(fxSvcV1+"\n// 本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0"))
	if err == nil {
		t.Fatal("脏树应拒绝")
	}
	if !strings.Contains(err.Error(), "service.go") {
		t.Fatalf("报错应含改动文件名: %v", err)
	}
	if !strings.Contains(err.Error(), "revert") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("报错应含出路指引: %v", err)
	}
	if got := fxRead(t, svc); !strings.Contains(got, "本地改动") {
		t.Fatalf("拒绝形态树不动:\n%s", got)
	}
}

// TestUpgradeForce 脏树+--force：放弃修改升级成功。
func TestUpgradeForce(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	if err := os.WriteFile(svc, []byte(fxSvcV1+"\n// 本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Force = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("force 升级失败: %v", err)
	}
	if got := fxRead(t, svc); got != fxSvcV2 {
		t.Fatalf("force 后应为 v2 内容（本地修改被放弃）:\n%s", got)
	}
	if !strings.Contains(buf.String(), "service.go") {
		t.Fatalf("force 输出应明示放弃的文件: %q", buf.String())
	}
}

// TestUpgradeDryRun --dry-run：零写盘+变更摘要。
func TestUpgradeDryRun(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	cfgPath := filepath.Join(target, "storage", "config", "config.toml")
	manifest := filepath.Join(target, "modules", "modules.go")
	before := map[string]int64{}
	for _, p := range []string{svc, cfgPath, manifest} {
		info, _ := os.Stat(p)
		before[p] = info.ModTime().UnixNano()
	}
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("dry-run 失败: %v", err)
	}
	for p, want := range before {
		info, _ := os.Stat(p)
		if info.ModTime().UnixNano() != want {
			t.Fatalf("dry-run 应零写盘: %s mtime 变了", p)
		}
	}
	if !strings.Contains(buf.String(), "service.go") || !strings.Contains(buf.String(), "thing.go") {
		t.Fatalf("dry-run 摘要应含变更文件: %q", buf.String())
	}
	if got := fxRead(t, svc); got != fxSvcV1 {
		t.Fatalf("dry-run 树不动:\n%s", got)
	}
}

// TestUpgradeMissingTag 目标 tag 不存在：错误透传含 tag 名。
func TestUpgradeMissingTag(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	err := Upgrade(fxUpgradeOpts(market, target, cache, "9.9.9"))
	if err == nil {
		t.Fatal("不存在的 tag 应失败")
	}
	if !strings.Contains(err.Error(), "9.9.9") {
		t.Fatalf("错误应含 tag 名: %v", err)
	}
}

// TestUpgradeRestoreOnBadTarget 坏目标（V4 失败注入）：原样恢复。
func TestUpgradeRestoreOnBadTarget(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")
	cfgPath := filepath.Join(target, "storage", "config", "config.toml")

	err := Upgrade(fxUpgradeOpts(market, target, cache, "0.3.0-broken"))
	if err == nil {
		t.Fatal("坏目标应失败")
	}
	if !strings.Contains(err.Error(), "已恢复") {
		t.Fatalf("错误应说明已恢复: %v", err)
	}
	if got := fxRead(t, svc); got != fxSvcV1 {
		t.Fatalf("树应恢复 v1 内容:\n%s", got)
	}
	cfg := fxRead(t, cfgPath)
	if !strings.Contains(cfg, "strict = false") {
		t.Fatalf("配置段应恢复原文（含用户值）:\n%s", cfg)
	}
	if _, statErr := os.Stat(filepath.Join(target, ".mooth", "upgrade", "backup-rbac")); statErr == nil {
		t.Fatal("备份目录不应残留")
	}
}

// TestUpgradeRestoreOnVerifyFail 编译自检失败：原样恢复。
func TestUpgradeRestoreOnVerifyFail(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	svc := filepath.Join(target, "modules", "rbac", "service.go")

	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Verify = func() error { return errors.New("boom") }
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("Verify 失败应报错")
	}
	if !strings.Contains(err.Error(), "编译自检失败") {
		t.Fatalf("错误应含编译自检失败: %v", err)
	}
	if got := fxRead(t, svc); got != fxSvcV1 {
		t.Fatalf("树应恢复 v1 内容:\n%s", got)
	}
}

// TestUpgradeInvalidName 路径穿越名：拒绝。
func TestUpgradeInvalidName(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "0.2.0")
	opts.Name = "../x"
	if err := Upgrade(opts); err == nil {
		t.Fatal("非法模块名应拒绝")
	}
}

// TestNoteKeptBackupKeepsModuleGitignore 备份是模块整树 rename：模块自带的
// 根级 .gitignore 已在备份根时，保留提示的忽略规则写入跳过——覆盖成 * 会
// 毁掉模块自带的忽略规则。
func TestNoteKeptBackupKeepsModuleGitignore(t *testing.T) {
	backupRoot, backupRel := t.TempDir(), "backup-rbac"
	// 生产形态备份目录已存在（模块整树 rename 落位）
	if err := os.MkdirAll(filepath.Join(backupRoot, backupRel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupRoot, backupRel, ".gitignore"), []byte("build/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	noteKeptBackup(io.Discard, backupRoot, backupRel)
	got, err := os.ReadFile(filepath.Join(backupRoot, backupRel, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "build/\n" {
		t.Errorf("模块自带的 .gitignore 不应被覆盖，实际 %q", got)
	}
}

// TestNoteKeptBackupWritesGitignore 没有自带 .gitignore 的模块：保留提示
// 写入内容为 * 的 .gitignore（备份不出现在 git status 里）。
func TestNoteKeptBackupWritesGitignore(t *testing.T) {
	backupRoot, backupRel := t.TempDir(), "backup-rbac"
	noteKeptBackup(io.Discard, backupRoot, backupRel)
	got, err := os.ReadFile(filepath.Join(backupRoot, backupRel, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "*\n" {
		t.Errorf("应写入内容为 * 的 .gitignore，实际 %q", got)
	}
}

// fxRewriteBaseline 把基线改写后原样写回（手工构造形态用）。
func fxRewriteBaseline(t *testing.T, moduleRoot string, b *addmod.Baseline) {
	t.Helper()
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(b); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleRoot, addmod.BaselineFile), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fxCacheFileCount 缓存目录下的文件总数（零克隆断言用）。
func fxCacheFileCount(t *testing.T, cache string) int {
	t.Helper()
	n := 0
	if err := filepath.Walk(cache, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			n++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// fxMarketCommitSha 市场仓某 ref 指向的提交 sha。
func fxMarketCommitSha(t *testing.T, market, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", market, "rev-parse", ref+"^{commit}").Output()
	if err != nil {
		t.Fatalf("取 %s 提交失败: %v", ref, err)
	}
	return strings.TrimSpace(string(out))
}

// TestUpgradeDefaultsToLatest 缺省取版：不带 --version 升到最新发布版
// （0.3.0-broken 预发布不计）。
func TestUpgradeDefaultsToLatest(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "")
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("缺省升级失败: %v", err)
	}
	b, err := addmod.LoadBaseline(filepath.Join(target, "modules", "rbac"))
	if err != nil || b == nil {
		t.Fatalf("装后应有新基线: %v %v", b, err)
	}
	if b.Version != "0.2.0" || b.Ref != "rbac/v0.2.0" {
		t.Fatalf("新基线 Version/Ref = %q/%q, want 0.2.0/rbac/v0.2.0", b.Version, b.Ref)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcV2 {
		t.Fatalf("service.go 应为 v2 内容:\n%s", got)
	}
}

// TestUpgradeAlreadyLatest 已装即最新发布版：快速出口零克隆（缓存条目不变）。
func TestUpgradeAlreadyLatest(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.2.0")
	before := fxCacheFileCount(t, cache)
	opts := fxUpgradeOpts(market, target, cache, "")
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("已最新再升应幂等直出: %v", err)
	}
	if !strings.Contains(buf.String(), "已是最新发布版（0.2.0）") {
		t.Fatalf("输出应含已是最新发布版文案: %q", buf.String())
	}
	if after := fxCacheFileCount(t, cache); after != before {
		t.Fatalf("快速出口应零克隆（缓存条目 %d → %d）", before, after)
	}
}

// TestUpgradeLegacyCachePathSource 现存缺陷回归：装时基线的 source 被写成
// 缓存克隆路径（旧版 mooth 的记录形态）——缓存克隆只含装时 tag，按它取版
// 永远「已是该版本」；归一回远端后缺省升级必须真正推进到最新发布版。
func TestUpgradeLegacyCachePathSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	market, target, _ := buildFxFixture(t)
	cache := filepath.Join(os.Getenv("HOME"), ".mooth", "market")
	fxInstall(t, market, target, cache, "0.1.0")
	cached := addmod.CachedSource("rbac", market, "0.1.0", cache)
	if cached == "" {
		t.Fatal("装后缓存里应有 0.1.0 克隆")
	}
	moduleRoot := filepath.Join(target, "modules", "rbac")
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	b.Source = cached
	fxRewriteBaseline(t, moduleRoot, b)

	opts := Options{ // 不带旗标：Remote/Source 均空，走基线来源归一
		Name: "rbac", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
		Out:        nil,
	}
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("缓存路径基线的缺省升级应成功: %v", err)
	}
	if got := fxRead(t, filepath.Join(moduleRoot, "service.go")); got != fxSvcV2 {
		t.Fatalf("service.go 应推进到 v2:\n%s", got)
	}
	if strings.Contains(buf.String(), "已是该版本") {
		t.Fatalf("不得误报已是该版本: %q", buf.String())
	}
}

// TestUpgradeLegacyBaselineUpgrades format=2 旧格式基线（version 记装时提交
// sha、无 ref）：缺省升级成功推进，基线按 format=3 写回。
func TestUpgradeLegacyBaselineUpgrades(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	moduleRoot := filepath.Join(target, "modules", "rbac")
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	b.Version = fxMarketCommitSha(t, market, "rbac/v0.1.0")
	b.Ref = ""
	b.Format = 2
	fxRewriteBaseline(t, moduleRoot, b)

	var buf bytes.Buffer
	opts := fxUpgradeOpts(market, target, cache, "")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("旧格式基线缺省升级应成功: %v", err)
	}
	nb, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || nb == nil {
		t.Fatalf("装后应有新基线: %v %v", nb, err)
	}
	if nb.Format != 3 {
		t.Fatalf("新基线 Format = %d, want 3", nb.Format)
	}
	if nb.Version != "0.2.0" || nb.Ref != "rbac/v0.2.0" {
		t.Fatalf("新基线 Version/Ref = %q/%q, want 0.2.0/rbac/v0.2.0", nb.Version, nb.Ref)
	}
	if !strings.Contains(buf.String(), "format=3") {
		t.Fatalf("输出应含 format=3 写回提示: %q", buf.String())
	}
}

// TestUpgradeRejectsMissingModuleVersion 指了市场没有的版本：报错含可用
// 版本与整仓 tag 退役说明。
func TestUpgradeRejectsMissingModuleVersion(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	err := Upgrade(fxUpgradeOpts(market, target, cache, "v0.8.0"))
	if err == nil {
		t.Fatal("不存在的版本应拒绝")
	}
	if !strings.Contains(err.Error(), "可用") || !strings.Contains(err.Error(), "整仓 tag") {
		t.Fatalf("错误应含可用版本与整仓 tag 说明: %v", err)
	}
}

// TestUpgradeHeadInstalledContentDiffers 已装为未发布内容且与最新发布版内容
// 不一致：缺省升级拒绝并给 --version HEAD / --version 0.2.0 两条表态出路；
// 显式表态均可升级。
func TestUpgradeHeadInstalledContentDiffers(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	// 市场在 0.2.0 之后追加一笔改 rbac 的提交（恢复 module.go 并改写
	// service.go，不打 tag——未发布内容）
	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/service.go", fxSvcRewritten)
	fxCommit(t, market, "head work")
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "HEAD", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("HEAD 安装失败: %v", err)
	}

	err := Upgrade(fxUpgradeOpts(market, target, cache, ""))
	if err == nil {
		t.Fatal("未发布内容与最新发布版不一致时缺省升级应拒绝")
	}
	if !strings.Contains(err.Error(), "--version HEAD") || !strings.Contains(err.Error(), "--version 0.2.0") {
		t.Fatalf("报错应含两条表态出路: %v", err)
	}

	// 显式 --version 0.2.0 可升
	if err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0")); err != nil {
		t.Fatalf("显式 0.2.0 升级应成功: %v", err)
	}
	// 显式 --version HEAD 可升（重新取当前主干内容）
	if err := Upgrade(fxUpgradeOpts(market, target, cache, "HEAD")); err != nil {
		t.Fatalf("显式 HEAD 升级应成功: %v", err)
	}
	if got := fxRead(t, filepath.Join(target, "modules", "rbac", "service.go")); got != fxSvcRewritten {
		t.Fatalf("HEAD 升级后 service.go 应为主干内容:\n%s", got)
	}
}

// TestUpgradeHeadInstalledContentEqual HEAD 恰为 0.2.0 提交时经 --version HEAD
// 安装：缺省升级直出「已装内容与最新发布版一致」。
func TestUpgradeHeadInstalledContentEqual(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	// 让默认分支 HEAD 恰为 0.2.0 提交（tag 保留）
	fxGit(t, market, "reset", "-q", "--hard", "rbac/v0.2.0")
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "HEAD", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("HEAD 安装失败: %v", err)
	}
	var buf bytes.Buffer
	opts := fxUpgradeOpts(market, target, cache, "")
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("内容一致时缺省升级应直出: %v", err)
	}
	if !strings.Contains(buf.String(), "已装内容与最新发布版 0.2.0 一致") {
		t.Fatalf("输出应含内容一致文案: %q", buf.String())
	}
}

// TestMergeRefUnreachableReportsVersion 基线 ref 指向不存在的 tag：--merge
// 取不到装时内容的报错含「装时内容」与基线版本号。
func TestMergeRefUnreachableReportsVersion(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	moduleRoot := filepath.Join(target, "modules", "rbac")
	svc := filepath.Join(moduleRoot, "service.go")
	if err := os.WriteFile(svc, []byte(fxSvcV1+"\n// 本地改动\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	b.Ref = "rbac/v9.9.9"
	fxRewriteBaseline(t, moduleRoot, b)
	// --merge 需要 git 仓：目标仓建仓提交（本地改动先于提交——历史里没有
	// 与基线哈希相符的版本，逼出向市场源补取装时内容的路径）
	fxGit(t, target, "init", "-q")
	fxCommit(t, target, "init")

	opts := fxUpgradeOpts(market, target, cache, "")
	opts.Merge = true
	err = Upgrade(opts)
	if err == nil {
		t.Fatal("ref 不可达应拒绝")
	}
	if !strings.Contains(err.Error(), "装时内容") || !strings.Contains(err.Error(), "0.1.0") {
		t.Fatalf("报错应含装时内容与基线版本号: %v", err)
	}
}

// fxSvcV3 市场仓 0.3.0 版的 service.go（fxChlogV2/V3 在 changelog_test.go）。
const fxSvcV3 = "package rbac\n\nfunc Hello() string { return \"v3\" }\n"

// buildFxChangelogFixture 自建市场仓（形态同 buildFxFixture）+ 目标仓：rbac
// 三个模块 tag，0.2.0 与 0.3.0 各带一份变更记录；0.3.0 恢复 module.go 并推进
// service 到 v3。
func buildFxChangelogFixture(t *testing.T) (market, target, cache string) {
	t.Helper()
	base := t.TempDir()
	market = filepath.Join(base, "market")
	target = filepath.Join(base, "target")
	cache = filepath.Join(base, "cache")

	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/service.go", fxSvcV1)
	fxWrite(t, market, "modules/rbac/internal/model/thing.go", fxModelV1)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.1.0\"\n")
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "v1")
	fxGit(t, market, "tag", "rbac/v0.1.0")

	fxWrite(t, market, "modules/rbac/service.go", fxSvcV2)
	fxWrite(t, market, "modules/rbac/internal/model/thing.go", fxModelV2)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.2.0\"\n")
	fxWrite(t, market, "modules/rbac/CHANGELOG.md", fxChlogV2)
	fxCommit(t, market, "v2")
	fxGit(t, market, "tag", "rbac/v0.2.0")

	fxWrite(t, market, "modules/rbac/service.go", fxSvcV3)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.3.0\"\n")
	fxWrite(t, market, "modules/rbac/CHANGELOG.md", fxChlogV3)
	fxCommit(t, market, "v3")
	fxGit(t, market, "tag", "rbac/v0.3.0")

	fxWrite(t, target, "go.mod", "module server-api\n\ngo 1.27\n")
	fxWrite(t, target, "modules/modules.go", "package modules\n\nvar all = []interface{}{account.Module}\n")
	fxWrite(t, target, "modules/account/module.go", fxAcctGo)
	fxWrite(t, target, "storage/config/config.toml", "[app]\nid = \"x\"\n\n[modules.rbac]\nstrict = false\n")
	return market, target, cache
}

// TestUpgradeDryRunHeaderAndChangelog 预演标题行带途经括注，其后变更记录块
// 含两版小节；文件变更与配置段提示照旧。
func TestUpgradeDryRunHeaderAndChangelog(t *testing.T) {
	market, target, cache := buildFxChangelogFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "0.3.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if lines[0] != "🔍 预演: 模块 rbac 0.1.0 → 0.3.0（途经 0.2.0、0.3.0）" {
		t.Fatalf("标题行不符: %q", lines[0])
	}
	for _, want := range []string{"变更记录:", "0.2.0（2026-01-01）", "0.2.0 变更条目", "0.3.0（2026-02-01）", "0.3.0 变更条目", "service.go", "配置段新增键（将落缺省值）", "db_connect"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("预演输出应含 %q:\n%s", want, buf.String())
		}
	}
}

// TestUpgradeDryRunHeadInstalledShowsTargetOnly 经 --version HEAD 安装后预演：
// 标题行 From 为 0.2.0+head 且不带途经括注，输出「途经版本无法确定」与目标版条目。
func TestUpgradeDryRunHeadInstalledShowsTargetOnly(t *testing.T) {
	market, target, cache := buildFxChangelogFixture(t)
	fxGit(t, market, "reset", "-q", "--hard", "rbac/v0.2.0")
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "HEAD", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("HEAD 安装失败: %v", err)
	}
	opts := fxUpgradeOpts(market, target, cache, "0.3.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if lines[0] != "🔍 预演: 模块 rbac 0.2.0+head → 0.3.0" {
		t.Fatalf("标题行不符（应不带括注）: %q", lines[0])
	}
	for _, want := range []string{"途经版本无法确定，仅列目标版", "变更记录:", "0.3.0（2026-02-01）"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("预演输出应含 %q:\n%s", want, buf.String())
		}
	}
}

// TestUpgradeDryRunLegacyBaselineShowsTargetOnly 旧格式基线（format=2）预演：
// From 为「旧格式基线（<原值>）」，同样只列目标版。
func TestUpgradeDryRunLegacyBaselineShowsTargetOnly(t *testing.T) {
	market, target, cache := buildFxChangelogFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	moduleRoot := filepath.Join(target, "modules", "rbac")
	b, err := addmod.LoadBaseline(moduleRoot)
	if err != nil || b == nil {
		t.Fatalf("装后应有基线: %v %v", b, err)
	}
	b.Version = fxMarketCommitSha(t, market, "rbac/v0.1.0")
	b.Ref = ""
	b.Format = 2
	fxRewriteBaseline(t, moduleRoot, b)

	opts := fxUpgradeOpts(market, target, cache, "0.3.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if lines[0] != "🔍 预演: 模块 rbac 旧格式基线（"+b.Version+"） → 0.3.0" {
		t.Fatalf("标题行不符: %q", lines[0])
	}
	for _, want := range []string{"途经版本无法确定，仅列目标版", "变更记录:", "0.3.0（2026-02-01）"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("预演输出应含 %q:\n%s", want, buf.String())
		}
	}
}

// buildFxChangelogPartialFixture buildFxFixture 形态追加合法的 rbac/v0.3.0
// （恢复 module.go、service v3），但只在 0.3.0 处带变更记录——0.2.0 tag 处
// 没有（占位渲染与缺失容忍夹具）。
func buildFxChangelogPartialFixture(t *testing.T) (market, target, cache string) {
	t.Helper()
	market, target, cache = buildFxFixture(t)
	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/service.go", fxSvcV3)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.3.0\"\n")
	fxWrite(t, market, "modules/rbac/CHANGELOG.md", fxChlogV3)
	fxCommit(t, market, "v3")
	fxGit(t, market, "tag", "rbac/v0.3.0")
	return market, target, cache
}

// TestUpgradeDryRunMissingChangelogShowsPlaceholder 0.2.0 tag 处无变更记录：
// 预演输出含 0.2.0 占位「（无变更记录）」，0.3.0 条目正常。
func TestUpgradeDryRunMissingChangelogShowsPlaceholder(t *testing.T) {
	market, target, cache := buildFxChangelogPartialFixture(t)
	fxInstall(t, market, target, cache, "0.1.0")
	opts := fxUpgradeOpts(market, target, cache, "0.3.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	if lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n"); lines[0] != "🔍 预演: 模块 rbac 0.1.0 → 0.3.0（途经 0.2.0、0.3.0）" {
		t.Fatalf("标题行不符: %q", lines[0])
	}
	if !strings.Contains(buf.String(), "  0.2.0\n    （无变更记录）") {
		t.Errorf("0.2.0 应渲染占位:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "  0.3.0（2026-02-01）") || !strings.Contains(buf.String(), "0.3.0 变更条目") {
		t.Errorf("0.3.0 条目应正常渲染:\n%s", buf.String())
	}
}

// TestUpgradeDryRunLocalSourceShowsChangelog 本地 git 源升级预演：途经版取
// 本地源的版本列表，变更记录逐版 git show 读出。
func TestUpgradeDryRunLocalSourceShowsChangelog(t *testing.T) {
	market, target, _ := buildFxChangelogFixture(t)
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Source: market, Version: "0.1.0",
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("本地源安装失败: %v", err)
	}
	opts := fxUpgradeOpts(market, target, "", "0.3.0")
	opts.Source = market
	opts.Remote = ""
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	if lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n"); lines[0] != "🔍 预演: 模块 rbac 0.1.0 → 0.3.0（途经 0.2.0、0.3.0）" {
		t.Fatalf("标题行不符（本地源也应有途经括注）: %q", lines[0])
	}
	for _, want := range []string{"变更记录:", "0.2.0（2026-01-01）", "0.2.0 变更条目", "0.3.0（2026-02-01）"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("预演输出应含 %q:\n%s", want, buf.String())
		}
	}
}

// TestUpgradeDryRunHeadTargetShowsHeadForm 目标为主干当前内容（--version HEAD）
// 的预演：To 与 From 同源带 +head 后缀；基线同为未发布内容（via 空）时文案
// 改说「目标为主干当前内容，无途经版本」。
func TestUpgradeDryRunHeadTargetShowsHeadForm(t *testing.T) {
	market, target, cache := buildFxChangelogFixture(t)
	// 场景：装 v0.2.0 处的 HEAD（0.2.0+head），市场源再回到 v3 提交（声明
	// 0.3.0）后以 HEAD 为目标预演——目标内容与已装分叉，不会命中同版幂等
	// 快速出口，To 解析出 0.3.0+head，via 空走「主干当前内容」文案
	headBefore, _ := exec.Command("git", "-C", market, "rev-parse", "HEAD").Output()
	fxGit(t, market, "reset", "-q", "--hard", "rbac/v0.2.0")
	if err := addmod.Install(addmod.Options{
		Name: "rbac", Remote: market, Version: "HEAD", CacheDir: cache,
		ModulesDir: filepath.Join(target, "modules"),
		ConfigPath: filepath.Join(target, "storage", "config", "config.toml"),
	}); err != nil {
		t.Fatalf("HEAD 安装失败: %v", err)
	}
	fxGit(t, market, "reset", "-q", "--hard", strings.TrimSpace(string(headBefore)))
	opts := fxUpgradeOpts(market, target, cache, "HEAD")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if lines[0] != "🔍 预演: 模块 rbac 0.2.0+head → 0.3.0+head" {
		t.Fatalf("标题行不符（目标 HEAD 应带 +head）: %q", lines[0])
	}
	for _, banned := range []string{"途经版本无法确定"} {
		if strings.Contains(buf.String(), banned) {
			t.Errorf("HEAD 目标不应再说「途经版本无法确定」:\n%s", buf.String())
		}
	}
	if !strings.Contains(buf.String(), "（目标为主干当前内容，无途经版本）") {
		t.Errorf("HEAD 目标应说明无途经版本:\n%s", buf.String())
	}
}

// TestModuleBackupUnderDotMooth 模块升级备份迁入 .mooth/upgrade/backup-<模块>/：
// 中断残留的备份在归还指引里点名新路径；--merge 留冲突而保留的备份落同一新路径、
// 自带内容为 * 的 .gitignore（不出现在 git status 里），输出也写明它的位置。
func TestModuleBackupUnderDotMooth(t *testing.T) {
	backupRel := filepath.Join(".mooth", "upgrade", "backup-rbac")

	t.Run("中断残留的归还指引点名新路径", func(t *testing.T) {
		market, target, cache := buildFxFixture(t)
		fxInstall(t, market, target, cache, "0.1.0")
		// 残留形态：备份父目录在上次升级时已建立
		if err := os.MkdirAll(filepath.Join(target, ".mooth", "upgrade"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(target, "modules", "rbac"),
			filepath.Join(target, backupRel)); err != nil {
			t.Fatal(err)
		}
		err := Upgrade(fxUpgradeOpts(market, target, cache, "0.2.0"))
		if err == nil {
			t.Fatal("模块缺失应拒绝")
		}
		if !strings.Contains(err.Error(), backupRel) {
			t.Fatalf("归还指引应点名新路径 %s: %v", backupRel, err)
		}
	})

	t.Run("留冲突保留的备份落新路径且自带 .gitignore", func(t *testing.T) {
		market, target, cache := buildFxFixture(t)
		fxInstall(t, market, target, cache, "0.1.0")
		fxInitTargetRepo(t, target)

		svc := "package rbac\n\nfunc Hello() string { return \"user\" }\n"
		fxWrite(t, target, "modules/rbac/service.go", svc)
		fxCommit(t, target, "local change")

		opts := fxUpgradeOpts(market, target, cache, "0.2.0")
		opts.Merge = true
		var buf bytes.Buffer
		opts.Out = &buf
		if err := Upgrade(opts); !errors.Is(err, ErrMergeConflicts) {
			t.Fatalf("应为合并冲突，实得: %v", err)
		}

		backup := filepath.Join(target, backupRel)
		if _, err := os.Stat(backup); err != nil {
			t.Fatalf("备份目录应保留在 %s: %v", backupRel, err)
		}
		// 备份里是升级前的工作区：本地版本原样在，不是合并结果
		if got := fxRead(t, filepath.Join(backup, "service.go")); got != svc {
			t.Fatalf("备份里应是升级前的本地版本:\n%s", got)
		}
		if ignore := fxRead(t, filepath.Join(backup, ".gitignore")); ignore != "*\n" {
			t.Errorf("备份目录应自带内容为 * 的 .gitignore，实际 %q", ignore)
		}
		if out := buf.String(); !strings.Contains(out, backupRel) {
			t.Errorf("输出应写明备份目录的位置 %s:\n%s", backupRel, out)
		}
		// 备份目录不出现在 git status 里：不会被连同升级结果一并提交
		if status := fxGitOut(t, target, "status", "--porcelain"); strings.Contains(status, backupRel) {
			t.Errorf("备份目录不应出现在 git status 里:\n%s", status)
		}
	})
}
