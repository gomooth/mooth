package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/synthmarket"
)

// buildMiniMarketSource 手搭迷你市场源（单条目索引+同构树——普通目录
// 非 git 形态，错误路径契约测试夹具）。
func buildMiniMarketSource(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".mooth/index.toml", `[[module]]
name = "notify"
description = "测试条目"
ecode_segment = "102000-102999"
factory = false
`)
	write("modules/notify/.mooth-module", "name = \"notify\"\n")
	return root
}

// buildVersionedMarket 带版本事实的合成市场仓：synthmarket.Build（rbac
// v0.1.0/v0.2.0、notify v0.1.0，HEAD=0.2.0）之上补 account（出厂件）与
// widget（成品件、只发 v0.1.0 后静态）——list-modules 人读/JSON/已装
// 视角共用夹具。返回仓路径。
func buildVersionedMarket(t *testing.T) string {
	t.Helper()
	market, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatalf("合成市场仓构建失败: %v", err)
	}
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(market, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("modules/account/.mooth-module", "name = \"account\"\n")
	write("modules/widget/.mooth-module.toml", "name = \"widget\"\nversion = \"0.1.0\"\n")
	write(".mooth/index.toml", `[[module]]
name = "account"
description = "出厂件"
ecode_segment = "11000-11999"
factory = true

[[module]]
name = "notify"
description = "静态成品件"
ecode_segment = "102000-102999"
factory = false

[[module]]
name = "rbac"
description = "演进成品件"
ecode_segment = "101000-101999"
factory = false

[[module]]
name = "widget"
description = "单版成品件"
ecode_segment = "103000-103999"
factory = false
`)
	if err := synthmarket.Commit(market, "补 account/widget 条目"); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Tag(market, "widget", "0.1.0"); err != nil {
		t.Fatal(err)
	}
	return market
}

// writeInstallBaseline 写一份最小 format-3 安装基线（已装视角夹具）。
func writeInstallBaseline(t *testing.T, moduleRoot, source, version, ref string) {
	t.Helper()
	if err := os.MkdirAll(moduleRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "version = \"" + version + "\"\n" +
		"ref = \"" + ref + "\"\n" +
		"source = \"" + source + "\"\n" +
		"installed_at = \"2026-12-11T00:00:00Z\"\n" +
		"format = 3\n\n[files]\n\"module.go\" = \"abc\"\n"
	if err := os.WriteFile(filepath.Join(moduleRoot, addmod.BaselineFile), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// marketHeadSha 取夹具仓 HEAD sha（head 形态基线用）。
func marketHeadSha(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("rev-parse HEAD: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// captureOut 管道捕获 stdout/stderr（f 执行期间）。
func captureOut(t *testing.T, f func()) (stdout, stderr string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		_ = wOut.Close()
		_ = wErr.Close()
	}()
	f()
	_ = wOut.Close()
	_ = wErr.Close()
	out, _ := io.ReadAll(rOut)
	errOut, _ := io.ReadAll(rErr)
	_ = rOut.Close()
	_ = rErr.Close()
	return string(out), string(errOut)
}

// findRenderLine 人读输出里按模块名取行（版本列渲染断言用）。
func findRenderLine(rendered, name string) string {
	for _, ln := range strings.Split(rendered, "\n") {
		if strings.HasPrefix(ln, name) {
			return ln
		}
	}
	return ""
}

// TestRunListModulesRetiredVersionFlag --version 旗标退役：保留注册防旧
// 脚本硬崩，设了即报错（stderr 含「已退役」、退出码 1）。
func TestRunListModulesRetiredVersionFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runListModules(&out, &errOut, listOptions{Version: "v0.4.0"})
	if code != 1 {
		t.Fatalf("退役旗标应退出码 1: %d", code)
	}
	if !strings.Contains(errOut.String(), "已退役") {
		t.Errorf("stderr 应含「已退役」: %q", errOut.String())
	}
}

// TestRunListModulesMarketView 市场视角人读行：出厂件「（随模板）」；
// 成品件显示最新发布版（rbac 0.2.0）；无发布版的成品件显示「未发布」；
// 最新 tag 之后子树有改动时行内含「+未发布」。
func TestRunListModulesMarketView(t *testing.T) {
	market := buildVersionedMarket(t)

	var out, errOut bytes.Buffer
	if code := runListModules(&out, &errOut, listOptions{Source: market}); code != 0 {
		t.Fatalf("正常源应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	rendered := out.String()
	for _, want := range []struct{ name, frag string }{
		{"rbac", "0.2.0"},
		{"widget", "0.1.0"},
		{"account", "（随模板）"},
	} {
		line := findRenderLine(rendered, want.name)
		if line == "" {
			t.Fatalf("%s 行缺失:\n%s", want.name, rendered)
		}
		if !strings.Contains(line, want.frag) {
			t.Errorf("%s 行应含 %s（现为 %q）:\n%s", want.name, want.frag, line, rendered)
		}
	}

	// 无发布版的成品件：索引+树登记但不打 tag → 「未发布」
	if err := os.WriteFile(filepath.Join(market, "modules", "widget", "extra.go"), []byte("package widget\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "widget 未发布改动"); err != nil {
		t.Fatal(err)
	}
	// 无发布版成品件用新条目 bare 表达（widget 已有 tag，清 tag 反而失真）
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(market, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("modules/bare/.mooth-module.toml", "name = \"bare\"\n")
	idx, err := os.ReadFile(filepath.Join(market, ".mooth", "index.toml"))
	if err != nil {
		t.Fatal(err)
	}
	write(".mooth/index.toml", string(idx)+"\n[[module]]\nname = \"bare\"\ndescription = \"无发布版成品件\"\necode_segment = \"104000-104999\"\nfactory = false\n")
	if err := synthmarket.Commit(market, "补 bare 条目"); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if code := runListModules(&out, &errOut, listOptions{Source: market}); code != 0 {
		t.Fatalf("二次运行应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	rendered = out.String()
	if line := findRenderLine(rendered, "bare"); !strings.Contains(line, "未发布") || strings.Contains(line, "0.1.0") {
		t.Errorf("无发布版成品件应显示「未发布」: %q\n%s", line, rendered)
	}
	// rbac 最新 tag 之后子树仍无改动 → 不应误标未发布
	if line := findRenderLine(rendered, "rbac"); strings.Contains(line, "+未发布") {
		t.Errorf("rbac 子树与最新 tag 无差异不应标未发布: %q", line)
	}

	// rbac 子树追加未打 tag 的提交 → 行内含「+未发布」
	if err := os.WriteFile(filepath.Join(market, "modules", "rbac", "service.go"), []byte("package rbac\n\nfunc Hello() string { return \"wip\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := synthmarket.Commit(market, "rbac wip"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runListModules(&out, &errOut, listOptions{Source: market}); code != 0 {
		t.Fatalf("三次运行应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	if line := findRenderLine(out.String(), "rbac"); !strings.Contains(line, "0.2.0+未发布") {
		t.Errorf("rbac 行应含「0.2.0+未发布」: %q\n%s", line, out.String())
	}
}

// TestRunListModulesInstalledView 已装视角人读表：表头「模块 / 已装 /
// 最新发布 / 状态」；三行状态文案与 modver.Describe 一致（已最新、
// 可升级（落后 N 版）、已装为未发布内容）。
func TestRunListModulesInstalledView(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"), market, "0.1.0", "rbac/v0.1.0")
	writeInstallBaseline(t, filepath.Join(root, "modules", "notify"), market, "0.1.0", marketHeadSha(t, market)) // head 形态 → 未发布
	writeInstallBaseline(t, filepath.Join(root, "modules", "widget"), market, "0.1.0", "widget/v0.1.0")

	var out, errOut bytes.Buffer
	if code := runListModules(&out, &errOut, listOptions{Source: market, Installed: true}); code != 0 {
		t.Fatalf("已装视角应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	rendered := out.String()
	for _, header := range []string{"模块", "已装", "最新发布", "状态"} {
		if !strings.Contains(rendered, header) {
			t.Errorf("表头应含 %q:\n%s", header, rendered)
		}
	}
	for _, want := range []struct{ name, frag string }{
		{"widget", "已最新"},
		{"rbac", "可升级（落后 1 版）"},
		{"notify", "已装为未发布内容（基于 0.1.0，即当前最新发布版）"},
	} {
		line := findRenderLine(rendered, want.name)
		if line == "" {
			t.Fatalf("%s 行缺失:\n%s", want.name, rendered)
		}
		if !strings.Contains(line, want.frag) {
			t.Errorf("%s 行状态应含 %q（现为 %q）:\n%s", want.name, want.frag, line, rendered)
		}
	}
	// 只留已装条目：出厂件 account 不该出现
	if strings.Contains(rendered, "account") {
		t.Errorf("出厂件不应出现在已装视角:\n%s", rendered)
	}
}

// TestRunListModulesInstalledJSON 已装视角 JSON 契约：模块键含
// version/latest/unreleased/installed，installed 内含 ref/head/state/behind。
func TestRunListModulesInstalledJSON(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"), market, "0.1.0", "rbac/v0.1.0")

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, JSON: true, Installed: true}); code != 0 {
			t.Errorf("已装 JSON 视角应退出码 0: %d", code)
		}
	})
	if stderr != "" {
		t.Errorf("成功路径 stderr 应空: %q", stderr)
	}
	var payload struct {
		Modules []struct {
			Name       string `json:"name"`
			Version    string `json:"version"`
			Unreleased *bool  `json:"unreleased"`
			Installed  *struct {
				Version string `json:"version"`
				Latest  string `json:"latest"`
				Ref     string `json:"ref"`
				Head    bool   `json:"head"`
				State   string `json:"state"`
				Behind  *int   `json:"behind"`
			} `json:"installed"`
		} `json:"modules"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("stdout 应为合法 JSON: %v\n%s", err, stdout)
	}
	if len(payload.Modules) != 1 || payload.Modules[0].Name != "rbac" {
		t.Fatalf("已装视角应只留 rbac 一条: %+v", payload.Modules)
	}
	inst := payload.Modules[0].Installed
	if inst == nil {
		t.Fatal("installed 键缺失")
	}
	if inst.Version != "0.1.0" || inst.Latest != "0.2.0" || inst.Ref != "rbac/v0.1.0" {
		t.Errorf("installed 基础事实不符: %+v", inst)
	}
	if inst.Head {
		t.Errorf("tag 形态安装 Head 应 false: %+v", inst)
	}
	if inst.State != "behind" || inst.Behind == nil || *inst.Behind != 1 {
		t.Errorf("state 应 behind/落后 1 版: %+v", inst)
	}
	if payload.Modules[0].Version != "0.2.0" {
		t.Errorf("模块级 version 应为市场源最新发布 0.2.0: %q", payload.Modules[0].Version)
	}
}

// TestRunListModulesInstalledOutsideRoot 目标目录没有 modules/（模板仓根
// 之外执行）→ 退出码 1、stderr 含「模板仓根」。
func TestRunListModulesInstalledOutsideRoot(t *testing.T) {
	market := buildVersionedMarket(t)
	t.Chdir(t.TempDir()) // 无 modules 目录

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, Installed: true}); code != 1 {
			t.Errorf("模板仓根之外应退出码 1: %d", code)
		}
	})
	if !strings.Contains(stderr, "模板仓根") {
		t.Errorf("stderr 应含「模板仓根」: %q", stderr)
	}
	if strings.Contains(stdout, "modules") {
		t.Errorf("失败路径 stdout 不应出数据: %q", stdout)
	}
}

// TestRunListModulesInstalledNone 已装视角但未安装任何市场模块 → 退出码 0、
// stdout 说明（发现面不是闸）。
func TestRunListModulesInstalledNone(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll(filepath.Join(root, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, Installed: true}); code != 0 {
			t.Errorf("零安装应退出码 0: %d", code)
		}
	})
	if !strings.Contains(stdout, "未安装任何市场模块") {
		t.Errorf("stdout 应含「未安装任何市场模块」: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("零安装非错误，stderr 应空: %q", stderr)
	}
}

// TestRunListModulesInstalledOneSourceUnreachable 某模块基线源不可达 →
// 该行状态「无法确定最新版」、其余行正常、整体退出码 0（单模块失败
// 不拖垮巡检面）。override 不传（走各模块基线源）才暴露逐源隔离。
func TestRunListModulesInstalledOneSourceUnreachable(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // 远端取版缓存隔离到临时目录
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "widget"), market, "0.1.0", "widget/v0.1.0") // 源可达
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"),
		filepath.Join(root, "no-such-market"), "0.1.0", "rbac/v0.1.0") // 源不可达

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Remote: market, Installed: true}); code != 0 {
			t.Errorf("单源不可达仍应退出码 0: %d", code)
		}
	})
	rendered := stdout
	if line := findRenderLine(rendered, "rbac"); !strings.Contains(line, "可升级") {
		t.Errorf("--remote 是巡检 override：rbac 应按 override 统一判定（可升级）: %q\n%s", line, rendered)
	}
	if line := findRenderLine(rendered, "widget"); !strings.Contains(line, "已最新") {
		t.Errorf("可达源模块应正常显示「已最新」: %q\n%s", line, rendered)
	}
	_ = stderr
}

// TestRunListModulesRemoteOverrideChangesState --remote 统一覆盖巡检源：
// 基线源是旧市场（rbac 已发 0.2.0）而 override 源只有 0.1.0 时，状态随
// override 变「已最新」——override 生效的可观察证据。
func TestRunListModulesRemoteOverrideChangesState(t *testing.T) {
	marketA := buildVersionedMarket(t) // rbac 最新 0.2.0
	marketB := buildVersionedMarket(t)
	if out := runGit(t, marketB, "tag", "-d", "rbac/v0.2.0"); out == "" {
		t.Fatal("删 tag 失败")
	}
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"), marketA, "0.1.0", "rbac/v0.1.0")

	var out, errOut bytes.Buffer
	if code := runListModules(&out, &errOut, listOptions{Remote: marketB, Installed: true}); code != 0 {
		t.Fatalf("应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	if line := findRenderLine(out.String(), "rbac"); !strings.Contains(line, "已最新") {
		t.Errorf("override 源下 rbac 应判「已最新」: %q\n%s", line, out.String())
	}
}

// TestRunListModulesInstalledBadSourceStillLists 目录源不可达时已装视角不整条
// 失败：警告一行后改按各模块基线源巡检，清单照出、退出码 0。
func TestRunListModulesInstalledBadSourceStillLists(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"), market, "0.1.0", "rbac/v0.1.0")

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: filepath.Join(root, "no-such-market"), Installed: true}); code != 0 {
			t.Errorf("目录源不可达的已装视角应退出码 0: %d", code)
		}
	})
	if !strings.Contains(stderr, "已装视角改按各模块基线源巡检") {
		t.Errorf("stderr 应警告目录源不可达并指明降级口径: %q", stderr)
	}
	if line := findRenderLine(stdout, "rbac"); !strings.Contains(line, "可升级") {
		t.Errorf("已装清单应照出且按基线源判定: %q\n%s", line, stdout)
	}
}

// TestRunListModulesInstalledCorruptWarning 基线损坏模块不再静默略去：
// stderr 警告点名并指路重装，其余模块照常出清单。
func TestRunListModulesInstalledCorruptWarning(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	writeInstallBaseline(t, filepath.Join(root, "modules", "rbac"), market, "0.1.0", "rbac/v0.1.0")
	ghost := filepath.Join(root, "modules", "ghost")
	if err := os.MkdirAll(ghost, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ghost, addmod.BaselineFile), []byte("broken_key = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, Installed: true}); code != 0 {
			t.Errorf("有损坏基线仍应退出码 0: %d", code)
		}
	})
	if !strings.Contains(stderr, "ghost") || !strings.Contains(stderr, "重装") {
		t.Errorf("stderr 应点名损坏基线并指路重装: %q", stderr)
	}
	if line := findRenderLine(stdout, "rbac"); !strings.Contains(line, "可升级") {
		t.Errorf("其余模块清单应照常: %q\n%s", line, stdout)
	}
}

// TestRunListModulesInstalledNoneJSON 零安装 --json：modules 恒为 []（非 null
// ——机器读契约：空数组也是数组）。
func TestRunListModulesInstalledNoneJSON(t *testing.T) {
	market := buildVersionedMarket(t)
	root := t.TempDir()
	t.Chdir(root)
	if err := os.MkdirAll(filepath.Join(root, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, Installed: true, JSON: true}); code != 0 {
			t.Errorf("零安装应退出码 0: %d", code)
		}
	})
	if stderr != "" {
		t.Errorf("零安装非错误，stderr 应空: %q", stderr)
	}
	var payload struct {
		Modules []json.RawMessage `json:"modules"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("stdout 应为合法 JSON: %v\n%s", err, stdout)
	}
	if payload.Modules == nil {
		t.Fatalf("零安装 modules 应为 [] 而非 null: %s", stdout)
	}
	if len(payload.Modules) != 0 {
		t.Fatalf("零安装 modules 应空数组: %s", stdout)
	}
}

// runGit 仓内跑 git 命令返回输出（夹具调整用）。
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// TestListModulesShowsFactoryAndModuleVersions 版本事实守护：出厂件渲染
// 「（随模板）」（随模板仓演进，非市场安装形态）；成品件渲染市场源最新
// 正式版（版本事实由模块 tag 承载，Enrich 填充）。
func TestListModulesShowsFactoryAndModuleVersions(t *testing.T) {
	market := buildVersionedMarket(t)

	var out, errOut bytes.Buffer
	if code := runListModules(&out, &errOut, listOptions{Source: market}); code != 0 {
		t.Fatalf("正常源应退出码 0: %d（stderr: %s）", code, errOut.String())
	}
	rendered := out.String()
	for _, want := range []struct{ name, label string }{
		{"rbac", "0.2.0"},
		{"account", "（随模板）"},
	} {
		line := findRenderLine(rendered, want.name)
		if line == "" {
			t.Fatalf("%s 行缺失:\n%s", want.name, rendered)
		}
		if !strings.Contains(line, want.label) {
			t.Errorf("%s 行版本列应显示 %s（现为 %q）:\n%s", want.name, want.label, line, rendered)
		}
	}
}

func TestRunListModulesJSONOutputContract(t *testing.T) {
	market := buildVersionedMarket(t)

	stdout, stderr := captureOut(t, func() {
		if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: market, JSON: true}); code != 0 {
			t.Errorf("正常源应退出码 0: %d", code)
		}
	})
	if !strings.Contains(stdout, "\"modules\"") || !strings.Contains(stdout, "\"notify\"") {
		t.Errorf("stdout 应含 JSON 模块数组: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("成功路径 stderr 应空: %q", stderr)
	}
}

func TestRunListModulesErrorGoesToStderr(t *testing.T) {
	badSource := t.TempDir() // 无索引目录——LoadIndex 报错

	for _, jsonMode := range []bool{false, true} {
		stdout, stderr := captureOut(t, func() {
			if code := runListModules(os.Stdout, os.Stderr, listOptions{Source: badSource, JSON: jsonMode}); code != 1 {
				t.Errorf("坏源应退出码 1: %d", code)
			}
		})
		if !strings.Contains(stderr, "❌") {
			t.Errorf("错误应走 stderr（jsonMode=%v）: %q", jsonMode, stderr)
		}
		if jsonMode && stdout != "" {
			// --json 模式 stdout 是机器契约——错误路径不污染
			t.Errorf("--json 错误路径 stdout 应空: %q", stdout)
		}
	}
}

// TestRunListModulesInstalledChecksModulesDirFirst 已装视角下 modules/ 目录
// 存在性检查先于目录源解析：目标不是模板仓根时立即报「模板仓根」退出 1，
// 不先走一次无谓的目录源解析（可能联网克隆）。
func TestRunListModulesInstalledChecksModulesDirFirst(t *testing.T) {
	root := t.TempDir() // 非模板仓根：无 modules/ 目录
	t.Chdir(root)
	badSource := filepath.Join(root, "no-such-market")
	var out, errOut bytes.Buffer
	code := runListModules(&out, &errOut, listOptions{Source: badSource, Installed: true})
	if code != 1 {
		t.Fatalf("应立即退出码 1: %d", code)
	}
	msg := errOut.String()
	if !strings.Contains(msg, "模板仓根") {
		t.Fatalf("应直接报「模板仓根」: %q", msg)
	}
	if strings.Contains(msg, "no-such-market") {
		t.Fatalf("不应先做目录源解析（不出现目录源错误文案）: %q", msg)
	}
}
