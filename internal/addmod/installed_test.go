package addmod

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/synthmarket"
)

// writeBaselineFile 写一份最小 format-3 基线（LoadBaseline 可读形态）。
func writeBaselineFile(t *testing.T, moduleRoot, market string, version, ref string) {
	t.Helper()
	if err := os.MkdirAll(moduleRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "version = \"" + version + "\"\n" +
		"ref = \"" + ref + "\"\n" +
		"source = \"" + market + "\"\n" +
		"installed_at = \"2026-12-11T00:00:00Z\"\n" +
		"format = 3\n\n[files]\n\"module.go\" = \"abc\"\n"
	if err := os.WriteFile(filepath.Join(moduleRoot, BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadIndexRetiredVersionKey 索引条目带 version 键（空串与带值两种）即报
// 退役错误（信息含「已退役」与「移除」）——版本事实由模块 tag 承载。
func TestLoadIndexRetiredVersionKey(t *testing.T) {
	for _, ver := range []string{"", "v1.0.0"} {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "modules", "rbac"), 0o755); err != nil {
			t.Fatal(err)
		}
		index := `[[module]]
name = "rbac"
description = "成品"
ecode_segment = "101000-101999"
factory = false
`
		if ver != "" {
			index += "version = \"" + ver + "\"\n"
		} else {
			index += "version = \"\"\n"
		}
		if err := os.MkdirAll(filepath.Join(root, ".mooth"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".mooth", "index.toml"), []byte(index), 0o644); err != nil {
			t.Fatal(err)
		}

		_, _, err := LoadIndex(root)
		if err == nil {
			t.Fatalf("version = %q 应报退役错误", ver)
		}
		if !strings.Contains(err.Error(), "已退役") || !strings.Contains(err.Error(), "移除") {
			t.Errorf("退役错误应含「已退役」与「移除」: %v", err)
		}
	}
}

// TestEnrich Enrich 给成品条目填最新正式版与未发布事实；出厂件跳过；
// 非 git 源走告警路径不报错。
func TestEnrich(t *testing.T) {
	market := buildSynthMarket(t) // rbac/v0.1.0、rbac/v0.2.0、notify/v0.1.0；HEAD=0.2.0

	entries := []ModuleEntry{
		{Name: "account", Factory: true},
		{Name: "notify"},
		{Name: "rbac"},
	}
	warnings := Enrich(entries, market)
	if len(warnings) != 0 {
		t.Fatalf("合成仓应零告警: %v", warnings)
	}
	if entries[0].Version != "" || entries[0].Unreleased != nil {
		t.Errorf("出厂件应 Version 空、Unreleased nil: %+v", entries[0])
	}
	if entries[1].Version != "0.1.0" {
		t.Errorf("notify Version = %q, want 0.1.0", entries[1].Version)
	}
	if entries[2].Version != "0.2.0" {
		t.Errorf("rbac Version = %q, want 0.2.0", entries[2].Version)
	}
	if entries[2].Unreleased == nil || *entries[2].Unreleased {
		t.Errorf("rbac 与最新 tag 同提交应 Unreleased=false: %v", entries[2].Unreleased)
	}
	if entries[1].Unreleased == nil || *entries[1].Unreleased {
		t.Errorf("notify 静态无差异应 Unreleased=false: %v", entries[1].Unreleased)
	}

	// 追加未打 tag 的 rbac 提交 → 未发布指向 true
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", "service.go"), []byte("package rbac\n\nfunc Hello() string { return \"wip\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "wip"); err != nil {
		t.Fatal(err)
	}
	fresh := []ModuleEntry{{Name: "rbac"}}
	Enrich(fresh, market)
	if fresh[0].Unreleased == nil || !*fresh[0].Unreleased {
		t.Errorf("未打 tag 的 rbac 改动应 Unreleased=true: %v", fresh[0].Unreleased)
	}

	// 非 git 目录源：告警非空、Version 空、Unreleased nil
	plain := t.TempDir()
	plainEntries := []ModuleEntry{{Name: "rbac"}}
	warnings = Enrich(plainEntries, plain)
	if len(warnings) == 0 {
		t.Fatal("非 git 源应产生告警")
	}
	if plainEntries[0].Version != "" || plainEntries[0].Unreleased != nil {
		t.Errorf("非 git 源应 Version 空、Unreleased nil: %+v", plainEntries[0])
	}
}

// TestLoadInstalled 扫 modules/ 收已装市场模块：出厂名排除、损坏基线入 corrupt。
func TestLoadInstalled(t *testing.T) {
	market := buildSynthMarket(t)
	modulesDir := filepath.Join(t.TempDir(), "modules")
	writeBaselineFile(t, filepath.Join(modulesDir, "rbac"), market, "0.1.0", "rbac/v0.1.0")
	writeBaselineFile(t, filepath.Join(modulesDir, "notify"), market, "0.1.0", "notify/v0.1.0")
	writeBaselineFile(t, filepath.Join(modulesDir, "account"), market, "", "") // 出厂名带基线
	if err := os.MkdirAll(filepath.Join(modulesDir, "ghost"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modulesDir, "ghost", BaselineFile), []byte("{{{ 非法"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(modulesDir, "naked"), 0o755); err != nil {
		t.Fatal(err) // 无基线的目录：不入列也不算损坏
	}

	installed, corrupt := LoadInstalled(modulesDir)
	if len(installed) != 2 {
		t.Fatalf("应恰 rbac+notify 两条（出厂排除、无基线跳过）: %+v", installed)
	}
	if installed[0].Name != "notify" || installed[1].Name != "rbac" {
		t.Errorf("应按 name 排序: %s %s", installed[0].Name, installed[1].Name)
	}
	if installed[1].Baseline == nil || installed[1].Baseline.Version != "0.1.0" || installed[1].Baseline.Ref != "rbac/v0.1.0" {
		t.Errorf("rbac 基线应读入: %+v", installed[1].Baseline)
	}
	if len(corrupt) != 1 || corrupt[0] != "ghost" {
		t.Errorf("损坏基线应入 corrupt: %v", corrupt)
	}
}

// TestInspect 逐源独立巡检：一源失败不影响其它；override 统一改道。
func TestInspect(t *testing.T) {
	marketA := buildSynthMarket(t)
	marketB := buildSynthMarket(t)
	list := []Installed{
		{Name: "rbac", Root: t.TempDir(), Baseline: &Baseline{Version: "0.1.0", Ref: "rbac/v0.1.0", Source: marketA, Format: BaselineSnapshotFormat}},
		{Name: "rbac", Root: t.TempDir(), Baseline: &Baseline{Version: "0.1.0", Ref: "rbac/v0.1.0", Source: marketB, Format: BaselineSnapshotFormat}},
	}

	st, _ := Inspect(list, "")
	if len(st) != 2 {
		t.Fatalf("应两条状态: %d", len(st))
	}
	if st[0].State != modver.StateBehind || st[0].Latest != "0.2.0" || st[0].Behind != 1 {
		t.Errorf("第一模块应 behind 1: %+v", st[0])
	}

	// 第二条源指到不存在路径 → unknown；第一条不受影响仍 behind
	list[1].Baseline.Source = filepath.Join(t.TempDir(), "no-such-market")
	st, _ = Inspect(list, "")
	if st[0].State != modver.StateBehind {
		t.Errorf("一源失败不应影响另一模块: %+v", st[0])
	}
	if st[1].State != modver.StateUnknown {
		t.Errorf("坏源应 unknown: %+v", st[1])
	}

	// override 非空 → 两者都用 override（均变 behind）
	st, _ = Inspect(list, marketA)
	if st[0].State != modver.StateBehind || st[1].State != modver.StateBehind {
		t.Errorf("override 应统一改道: %+v %+v", st[0], st[1])
	}
}

// TestInspectCachePathBaseline 基线 source 为克隆缓存路径（克隆在、origin 指
// 合成仓）→ 归一回远端后正常判定 behind。
func TestInspectCachePathBaseline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	market := buildSynthMarket(t)
	clone := filepath.Join(home, ".mooth", "market", remoteKeyOf(market), "rbac_0.1.0")
	if err := os.MkdirAll(clone, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", clone}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("remote", "add", "origin", market)

	list := []Installed{
		{Name: "rbac", Root: t.TempDir(), Baseline: &Baseline{Version: "0.1.0", Ref: "rbac/v0.1.0", Source: clone, Format: BaselineSnapshotFormat}},
	}
	st, _ := Inspect(list, "")
	if st[0].State != modver.StateBehind || st[0].Latest != "0.2.0" {
		t.Errorf("缓存路径基线应归一回远端判 behind: %+v", st[0])
	}
}

// TestEnrichInstalled 条目填 Installed 并返回新切片；已装但不在目录的模块追加。
func TestEnrichInstalled(t *testing.T) {
	market := buildSynthMarket(t)
	modulesDir := filepath.Join(t.TempDir(), "modules")
	writeBaselineFile(t, filepath.Join(modulesDir, "rbac"), market, "0.1.0", "rbac/v0.1.0")
	writeBaselineFile(t, filepath.Join(modulesDir, "widget"), market, "0.1.0", "unknown-sha") // 目录里没有

	entries := []ModuleEntry{{Name: "notify"}, {Name: "rbac"}}
	got, _, err := EnrichInstalled(entries, modulesDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("widget 应追加为条目: %d 条", len(got))
	}
	var rbac, widget, notify *ModuleEntry
	for i := range got {
		switch got[i].Name {
		case "rbac":
			rbac = &got[i]
		case "widget":
			widget = &got[i]
		case "notify":
			notify = &got[i]
		}
	}
	if rbac == nil || rbac.Installed == nil {
		t.Fatalf("rbac 应带 Installed: %+v", rbac)
	}
	if rbac.Installed.Version != "0.1.0" || rbac.Installed.Ref != "rbac/v0.1.0" {
		t.Errorf("rbac Installed 版本事实错: %+v", rbac.Installed)
	}
	if rbac.Installed.Head {
		t.Error("tag 安装形态 Head 应 false")
	}
	if rbac.Installed.State != string(modver.StateBehind) || rbac.Installed.Latest != "0.2.0" {
		t.Errorf("rbac 状态应 behind/0.2.0: %+v", rbac.Installed)
	}
	if rbac.Installed.Behind == nil || *rbac.Installed.Behind != 1 {
		t.Errorf("rbac Behind 应 1: %v", rbac.Installed.Behind)
	}
	if widget == nil || widget.Installed == nil || widget.Installed.State != string(modver.StateUnknown) {
		t.Errorf("widget 应追加且 unknown: %+v", widget)
	}
	if widget != nil && widget.Installed.Behind != nil {
		t.Errorf("unknown 态 Behind 应 nil: %v", widget.Installed.Behind)
	}
	if notify == nil || notify.Installed != nil {
		t.Errorf("notify 未安装应 Installed nil: %+v", notify)
	}
	// 原切片不被改写（返回新切片）
	if entries[1].Installed != nil {
		t.Error("原切片不应被就地修改")
	}
}

// TestInspectUnnormalizableSourceWarns 基线源归一失败（缓存已清且非官方市场
// 指纹——私有市场仓形态）：回退 DefaultRemote 并留警告（提示显式 --remote），
// 不静默拿官方版本表比对。
func TestInspectUnnormalizableSourceWarns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	list := []Installed{
		{Name: "rbac", Root: t.TempDir(), Baseline: &Baseline{Version: "0.1.0", Ref: "rbac/v0.1.0",
			Source: filepath.Join(home, ".mooth", "market", "private-market-key", "rbac_0.1.0"), Format: BaselineSnapshotFormat}},
	}
	_, warnings := Inspect(list, "")
	if len(warnings) != 1 || !strings.Contains(warnings[0], "--remote") || !strings.Contains(warnings[0], "rbac") {
		t.Fatalf("归一失败应留一条指路 --remote 的警告: %v", warnings)
	}
	// override 非空时不走归一，无警告
	_, warnings = Inspect(list, t.TempDir())
	if len(warnings) != 0 {
		t.Fatalf("override 形态不应出归一警告: %v", warnings)
	}
}

// TestEnrichInstalledCorruptWarning 损坏基线模块不再静默略去：以警告行摆上
// 台面（指路重装获得基线），其余模块巡检不受影响。
func TestEnrichInstalledCorruptWarning(t *testing.T) {
	market := buildSynthMarket(t)
	modulesDir := filepath.Join(t.TempDir(), "modules")
	writeBaselineFile(t, filepath.Join(modulesDir, "rbac"), market, "0.1.0", "rbac/v0.1.0")
	ghost := filepath.Join(modulesDir, "ghost")
	if err := os.MkdirAll(ghost, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ghost, BaselineFile), []byte("broken_key = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := EnrichInstalled(nil, modulesDir, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "ghost") && strings.Contains(w, "重装") {
			found = true
		}
	}
	if !found {
		t.Fatalf("损坏基线应以警告行点名并指路重装: %v", warnings)
	}
}
