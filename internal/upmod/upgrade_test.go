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
	if _, statErr := os.Stat(filepath.Join(target, ".mooth-upgrade-backup-rbac")); statErr == nil {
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
	backupDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(backupDir, ".gitignore"), []byte("build/\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	noteKeptBackup(io.Discard, backupDir)
	got, err := os.ReadFile(filepath.Join(backupDir, ".gitignore"))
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
	backupDir := t.TempDir()
	noteKeptBackup(io.Discard, backupDir)
	got, err := os.ReadFile(filepath.Join(backupDir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "*\n" {
		t.Errorf("应写入内容为 * 的 .gitignore，实际 %q", got)
	}
}
