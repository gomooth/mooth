package upmod

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// TestUpgradeRestoreNoSection 升级前段已被用户删除：失败恢复后零残留段
// （install 追加的缺省段须一并清掉——「已恢复升级前状态」完整成立）。
func TestUpgradeRestoreNoSection(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	cfgPath := filepath.Join(target, "storage", "config", "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[app]\nid = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Verify = func() error { return errors.New("boom") }
	if err := Upgrade(opts); err == nil {
		t.Fatal("Verify 失败应报错")
	}
	cfg, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(cfg), "[modules.rbac]") {
		t.Fatalf("失败恢复应清掉 install 追加的残留段:\n%s", cfg)
	}
}

// TestUpgradeCorruptBaseline 坏 JSON 经 Upgrade 拒绝路径：包装链保留
// 损坏指引（不静默、不误诊为无基线）。
func TestUpgradeCorruptBaseline(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	if err := os.WriteFile(filepath.Join(target, "modules", "rbac", addmod.BaselineFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(fxUpgradeOpts(market, target, cache, "v2.0.0"))
	if err == nil {
		t.Fatal("坏基线应拒绝")
	}
	if !strings.Contains(err.Error(), "基线文件损坏") {
		t.Fatalf("错误应含基线文件损坏: %v", err)
	}
}

// TestUpgradeFlagMutexWithDryRun 互斥校验先于预演：--dry-run 不掩盖
// 旗标组合矛盾。
func TestUpgradeFlagMutexWithDryRun(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Force = true
	opts.Merge = true
	opts.DryRun = true
	if err := Upgrade(opts); err == nil || !strings.Contains(err.Error(), "互斥") {
		t.Fatalf("dry-run 不应掩盖旗标互斥: %v", err)
	}
}

// TestUpgradeCrashRecoveryGuidance 升级中断残留备份（进程被杀形态）：
// 入口检测到备份目录并给移回指引。
func TestUpgradeCrashRecoveryGuidance(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	if err := os.Rename(filepath.Join(target, "modules", "rbac"),
		filepath.Join(target, ".mooth-upgrade-backup-rbac")); err != nil {
		t.Fatal(err)
	}
	err := Upgrade(fxUpgradeOpts(market, target, cache, "v2.0.0"))
	if err == nil {
		t.Fatal("模块缺失应拒绝")
	}
	if !strings.Contains(err.Error(), "备份") || !strings.Contains(err.Error(), "移回") {
		t.Fatalf("错误应给备份归还指引: %v", err)
	}
}

// TestUpgradeFactoryModule 出厂模块：专属指路（勿 remove+add 把出厂件
// 换成市场镜像）。
func TestUpgradeFactoryModule(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.Name = "account"
	err := Upgrade(opts)
	if err == nil {
		t.Fatal("出厂模块应拒绝")
	}
	if !strings.Contains(err.Error(), "出厂") {
		t.Fatalf("错误应指出厂形态: %v", err)
	}
	if strings.Contains(err.Error(), "remove-module") {
		t.Fatalf("不应指路 remove+add（防出厂件换成市场镜像）: %v", err)
	}
}

// TestUpgradeDryRunNewConfigKeys 预演预告配置段新增键（用户未设的
// 缺省键——新版将落缺省值）。
func TestUpgradeDryRunNewConfigKeys(t *testing.T) {
	market, target, cache := buildFxFixture(t)
	fxInstall(t, market, target, cache, "v1.0.0")
	opts := fxUpgradeOpts(market, target, cache, "v2.0.0")
	opts.DryRun = true
	var buf bytes.Buffer
	opts.Out = &buf
	if err := Upgrade(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "db_connect") {
		t.Fatalf("预演应预告新增键 db_connect: %q", buf.String())
	}
}

// TestDirtyReportTextDeterministic 中止报文清单顺序确定（已改/新增/删除）。
func TestDirtyReportTextDeterministic(t *testing.T) {
	d := DirtyReport{
		Changed: []string{"b.go", "a.go"},
		Extra:   []string{"c.go"},
		Removed: []string{"d.go"},
	}
	got := dirtyReportText(d)
	if got != "已改: b.go\n  已改: a.go\n  新增: c.go\n  删除: d.go" {
		t.Fatalf("清单顺序应确定（已改→新增→删除）: %q", got)
	}
}
