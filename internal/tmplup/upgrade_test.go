package tmplup

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
)

// buildUpstream 造两代模板仓（git 仓+tag）：gen1=基线，gen2=演化。
// gen2：internal/a.go 改、internal/old.go 删、modules/example 整树删、
// modules/notify 新增、internal/platform.go 新增。
func buildUpstream(t *testing.T, gen int) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	files := map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"go.mod":                    "module server-api\n\ngo 1.27\n",
		"internal/a.go":             "package internal\n",
		"internal/old.go":           "package internal\n",
		"modules/account/module.go": moduleGo("account"),
		"modules/example/module.go": moduleGo("example"),
	}
	if gen >= 2 {
		delete(files, "internal/old.go")
		delete(files, "modules/example/module.go")
		files["internal/a.go"] = "package internal // v2\n"
		files["internal/platform.go"] = "package internal // new\n"
		files["modules/notify/module.go"] = moduleGo("notify")
	}
	mkTree(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", fmt.Sprintf("gen%d", gen))
	git(t, dir, "tag", fmt.Sprintf("v0.%d.0", gen))
	return dir
}

// buildUser 造使用者仓（git 仓，装自 origin ref 指向上游 HEAD/tag）。
func buildUser(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if files == nil {
		files = map[string]string{}
	}
	if _, ok := files["go.mod"]; !ok {
		files["go.mod"] = "module server-api\n\ngo 1.27\n"
	}
	mkTree(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "init")
	return dir
}

// TestUpgradeOriginUnreachableDiagnostics origin 不可达诊断：装时基线
// sha 在上游已不存在（历史被改写形态——旧 tag 也跟着没了），错误文案须带
// 「上游历史被改写」判定与 --source 本地逃生门修复指引。
func TestUpgradeOriginUnreachableDiagnostics(t *testing.T) {
	up := buildUpstream(t, 1)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	if err := WriteOrigin(repo, Origin{SHA: strings.Repeat("0", 40), Ref: "v0.9.9"}); err != nil {
		t.Fatal(err)
	}

	err := Upgrade(repo, Options{Source: up, Tag: "v0.1.0"})
	if err == nil {
		t.Fatal("origin 不可达应报错")
	}
	if !strings.Contains(err.Error(), "上游历史被改写") {
		t.Errorf("错误应含历史改写判定: %v", err)
	}
	if !strings.Contains(err.Error(), "--source") {
		t.Errorf("错误应含 --source 逃生门修复指引: %v", err)
	}
}

// TestUpgradeModuleGate 模块名非 server-api：硬报错指路。
func TestUpgradeModuleGate(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{"go.mod": "module my-app\n"})
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0"})
	if err == nil {
		t.Fatal("改名仓应硬报错")
	}
	if !strings.Contains(err.Error(), "server-api") {
		t.Fatalf("错误应指路保留模块名: %v", err)
	}
}

// TestUpgradeLayoutGateStd 标准流程 layout 闸：target 结构版本高于本
// mooth 支持 → 硬报错重装指路。
func TestUpgradeLayoutGateStd(t *testing.T) {
	up := buildUpstream(t, 2)
	// 伪造高版本 target 树：直接在 v0.2.0 后追加 V999 提交+tag
	mkTree(t, up, map[string]string{".mooth-layout": "TEMPLATE_LAYOUT_V999"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "bump")
	git(t, up, "tag", "v0.9.9")
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	WriteOrigin(repo, Origin{SHA: gitHeadOf(t, up), Ref: "v0.1.0"})
	err := Upgrade(repo, Options{Source: up, Tag: "v0.9.9"})
	if err == nil {
		t.Fatal("高版本 target 应硬报错")
	}
	if !strings.Contains(err.Error(), "重装") && !strings.Contains(err.Error(), "install") {
		t.Fatalf("错误应含重装指路: %v", err)
	}
}

// TestUpgradeDirtyWorktree 工作树脏（未提交改动）：拒绝+指路先 commit。
func TestUpgradeDirtyWorktree(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	WriteOrigin(repo, Origin{SHA: gitHeadOf(t, up), Ref: "v0.1.0"})
	// 未提交改动
	os.WriteFile(filepath.Join(repo, "internal/a.go"), []byte("dirty"), 0o644)
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0"})
	if err == nil {
		t.Fatal("脏树应拒绝")
	}
	if !strings.Contains(err.Error(), "提交") {
		t.Fatalf("错误应指引先提交: %v", err)
	}
}

// TestUpgradeDirtyWorktreeHintByFlow 工作树闸的出路按流程给：标准流程下
// 未提交的多是上次升级的变更；首跑自举还没有「上次升级」，未提交的只能
// 是使用者自己的在途改动。
func TestUpgradeDirtyWorktreeHintByFlow(t *testing.T) {
	up := buildUpstream(t, 2)
	head := gitHeadOf(t, up)
	files := map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	}

	// 标准流程：出路是提交，或放弃上次升级
	repo := buildUserWithOrigin(t, head, files)
	os.WriteFile(filepath.Join(repo, "internal/a.go"), []byte("dirty"), 0o644)
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: io.Discard})
	if err == nil {
		t.Fatal("脏树应拒绝")
	}
	hint := err.Error()
	if !strings.Contains(hint, "上次升级的变更尚未提交") || !strings.Contains(hint, "git reset --hard HEAD") {
		t.Fatalf("标准流程的出路应指向提交或放弃上次升级:\n%s", hint)
	}
	if strings.Contains(hint, "不要这次升级就恢复到升级前") {
		t.Fatalf("「不要这次升级就恢复到升级前」读起来像反话:\n%s", hint)
	}
	if strings.Contains(hint, "首跑") {
		t.Fatalf("标准流程的提示不应提首跑:\n%s", hint)
	}

	// 首跑自举（只报告的形态被同一闸拦下）：出路是提交或暂存自己的改动
	repo = buildUser(t, files)
	os.WriteFile(filepath.Join(repo, "internal/a.go"), []byte("dirty"), 0o644)
	err = Upgrade(repo, Options{Source: up, Out: io.Discard})
	if err == nil {
		t.Fatal("脏树应拒绝")
	}
	hint = err.Error()
	if strings.Contains(hint, "上次升级") {
		t.Fatalf("首跑自举没有「上次升级」，出路不应指向它:\n%s", hint)
	}
	if !strings.Contains(hint, "首跑") || !strings.Contains(hint, "git stash -u") {
		t.Fatalf("首跑自举的出路应是提交或暂存自己的改动（含未跟踪文件）:\n%s", hint)
	}

	// 这道闸把未跟踪文件也算作脏：不带 -u 的 git stash 暂存不了它们，按提示
	// 做完工作树还是脏的——出路必须带 -u。
	repo = buildUser(t, files)
	mkTree(t, repo, map[string]string{"internal/wip.go": "package internal\n"})
	err = Upgrade(repo, Options{Source: up, Out: io.Discard})
	if err == nil {
		t.Fatal("有未跟踪文件时工作树闸应拦下")
	}
	if !strings.Contains(err.Error(), "git stash -u") {
		t.Fatalf("未跟踪文件也算脏，暂存的出路应带 -u:\n%s", err.Error())
	}
}

// TestWorktreeDirtyIgnoresMoothArtifacts 工作树闸的豁免面（真仓真 porcelain
// 实证）：mooth 自留产物的未跟踪行不算脏——.mooth/ 整目录折叠行、装自记录
// 新旧两落点、升级备份目录新旧两落点及其内容；其余照旧判脏：普通未跟踪
// 文件、.mooth/ 下非豁免文件、已跟踪 .mooth/origin 的改写（基线推进须随
// 升级产物一并提交）。
func TestWorktreeDirtyIgnoresMoothArtifacts(t *testing.T) {
	// anchor 提交一个锚文件：目录不再整体未跟踪，porcelain 才会逐文件列出
	// 目录下的未跟踪项（wholly-untracked 目录被折叠成一行 `?? 目录/`）。
	anchor := func(t *testing.T, root, rel string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("anchor\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, root, "add", rel)
		git(t, root, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "anchor")
	}
	// put 写一个后置文件：路径与锚不同则为未跟踪，相同则为已跟踪文件的改写。
	put := func(t *testing.T, root, rel string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		anchor string // 先提交的锚路径（空 = 不需要）
		put    string // 后写的路径（与锚相同 = 改写照旧判脏）
		want   bool
	}{
		{"整目录未跟踪折叠为 ?? .mooth/", "", moothpaths.OriginFile, false},
		{"新落点未跟踪 ?? .mooth/origin", moothpaths.LayoutFile, moothpaths.OriginFile, false},
		{"旧落点未跟踪 ?? .mooth-origin", "", moothpaths.LegacyOriginFile, false},
		{"旧备份目录未跟踪折叠", "", moothpaths.LegacyBackupDir + "/x", false},
		{"旧备份目录内容未跟踪", moothpaths.LegacyBackupDir + "/.keep", moothpaths.LegacyBackupDir + "/x", false},
		{"新备份目录未跟踪折叠", "", moothpaths.BackupDir + "/x", false},
		{"新备份目录内容未跟踪", moothpaths.BackupDir + "/.keep", moothpaths.BackupDir + "/x", false},
		{"普通未跟踪文件照旧判脏", "", "foo.txt", true},
		{".mooth/ 下非豁免文件照旧判脏 ?? .mooth/layout", moothpaths.OriginFile, moothpaths.LayoutFile, true},
		{"已跟踪 .mooth/origin 改写照旧判脏", moothpaths.OriginFile, moothpaths.OriginFile, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			git(t, root, "init", "-q", "-b", "main")
			if tc.anchor != "" {
				anchor(t, root, tc.anchor)
			}
			put(t, root, tc.put)
			dirty, err := worktreeDirty(root)
			if err != nil {
				t.Fatal(err)
			}
			if dirty != tc.want {
				t.Fatalf("worktreeDirty = %v, want %v", dirty, tc.want)
			}
		})
	}
}

// TestUpgradeApplyFailRestoreBlockedReportsBackupDir 应用阶段失败且恢复
// 受阻（同一个文件既写不进、也拷不回）：报出的错误带着备份目录的位置。
func TestUpgradeApplyFailRestoreBlockedReportsBackupDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限约束，构造不出写失败")
	}
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	// 待接收的文件只读：接收写不进去，恢复时备份也拷不回来
	if err := os.Chmod(filepath.Join(repo, "internal/a.go"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(repo, "internal/a.go"), 0o644) })

	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: io.Discard})
	if err == nil {
		t.Fatal("接收写不进去应报错")
	}
	if !strings.Contains(err.Error(), "恢复") {
		t.Fatalf("恢复受阻应在错误里说明: %v", err)
	}
	if !strings.Contains(err.Error(), filepath.Join(repo, backupDirName)) {
		t.Fatalf("恢复受阻时应报出备份目录的位置: %v", err)
	}
}

// TestUpgradeReplayFailRestoresTree 配置回放失败：升级已写入的平台文件
// 恢复为升级前形态，错误注明已恢复。
func TestUpgradeReplayFailRestoresTree(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受文件权限约束，构造不出写失败")
	}
	up, head1 := buildUpstreamWithConfig(t)
	repo := buildUserWithConfig(t, head1)
	if err := os.Chmod(filepath.Join(repo, "storage", "config", "config.toml"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(repo, "storage", "config", "config.toml"), 0o644) })

	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report})
	if err == nil {
		t.Fatal("配置文件写不进去应报错")
	}
	if !strings.Contains(err.Error(), "已恢复升级前状态") {
		t.Fatalf("恢复成功后错误应注明已恢复: %v", err)
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal\n" {
		t.Fatalf("回放失败后已接收的文件应恢复, 实得 %q", got)
	}
	if !strings.Contains(report.String(), filepath.Join(repo, backupDirName)) {
		t.Fatalf("备份目录保留下来时报告应提示它的位置:\n%s", report.String())
	}
}

// TestUpgradeStdFlow 标准全链：接收/删除传播/保留/origin 推进/清单重生成。
func TestUpgradeStdFlow(t *testing.T) {
	up := buildUpstream(t, 1) // base 仓（v0.1.0）
	head1 := gitHeadOf(t, up)
	up2 := buildUpstream(t, 2)
	// 上游演进：把 gen2 提交并进 gen1 仓（同仓两 tag）
	mkTree(t, up, map[string]string{
		"internal/a.go":            "package internal // v2\n",
		"internal/platform.go":     "package internal // new\n",
		"modules/notify/module.go": moduleGo("notify"),
	})
	os.Remove(filepath.Join(up, "internal/old.go"))
	os.RemoveAll(filepath.Join(up, "modules/example"))
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	_ = up2

	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"internal/a.go":             "package internal\n",
		"internal/old.go":           "package internal\n",
		"modules/account/module.go": moduleGo("account"),
		"modules/example/module.go": moduleGo("example"),
		"modules/mine/module.go":    moduleGo("mine"),
		"modules/modules.go":        "package modules\n",
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0"}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if tree["internal/a.go"] != "package internal // v2\n" {
		t.Fatalf("平台壳应接收 v2: %q", tree["internal/a.go"])
	}
	if _, ok := tree["internal/old.go"]; ok {
		t.Fatal("上游删除应传播")
	}
	if _, ok := tree["modules/example/module.go"]; ok {
		t.Fatal("上游退役模块应删除")
	}
	if tree["modules/mine/module.go"] != moduleGo("mine") {
		t.Fatal("自建模块不应动")
	}
	if !strings.Contains(tree["modules/modules.go"], "notify") {
		t.Fatalf("清单应含新模块 notify:\n%s", tree["modules/modules.go"])
	}
	o, found, err := ReadOrigin(repo)
	if err != nil || !found {
		t.Fatalf("origin 应推进: %v %v", found, err)
	}
	if o.Ref != "v0.2.0" {
		t.Fatalf("origin ref = %q, want v0.2.0", o.Ref)
	}
}

// TestUpgradeStdDirtyDefault 判脏默认：报告+跳过（使用者改动不动）。
func TestUpgradeStdDirtyDefault(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal // user\n", // 使用者改过（≠base）
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "判脏") {
		t.Fatalf("报告应含判脏: %s", report.String())
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal // user\n" {
		t.Fatalf("判脏默认跳过，使用者改动保留: %q", got)
	}
	// 落盘报告与终端报告的判脏数一致
	logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
	if len(logs) != 1 {
		t.Fatalf("应恰有一份落盘报告: %v", logs)
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(report.String(), "/ 判脏 1 /") || !strings.Contains(string(data), "/ 判脏 1 /") {
		t.Fatalf("终端与落盘报告的判脏数应一致:\n终端:\n%s落盘:\n%s", report.String(), data)
	}
	if strings.Contains(string(data), "/ 保留 1") {
		t.Fatalf("判脏文件不应在落盘报告里被计入保留:\n%s", data)
	}
}

// TestUpgradeStdForce --force：判脏文件显式覆盖。
func TestUpgradeStdForce(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal // user\n",
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal // v2\n" {
		t.Fatalf("force 应覆盖: %q", got)
	}
}

// TestUpgradeVerifyFailRestore 编译自检失败：逐文件恢复升级前形态。
func TestUpgradeVerifyFailRestore(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"internal/a.go":   "package internal // v2\n",
		"internal/new.go": "package internal // brandnew\n",
	})
	os.Remove(filepath.Join(up, "internal/old.go"))
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout":   "TEMPLATE_LAYOUT_V6",
		"internal/a.go":   "package internal\n",
		"internal/old.go": "package internal\n",
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})
	before := readTree(t, repo)

	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Verify: func() error {
		return fmt.Errorf("编译失败（模拟）")
	}})
	if err == nil {
		t.Fatal("Verify 失败应报错")
	}
	after := readTree(t, repo)
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("恢复后 %s 应回到原样: %q vs %q", k, after[k], v)
		}
	}
	if _, ok := after["internal/new.go"]; ok {
		t.Fatal("升级新增文件恢复后应消失")
	}
	// 失败后 origin 不推进
	o, _, _ := ReadOrigin(repo)
	if o.Ref != "v0.1.0" {
		t.Fatalf("失败不推进 origin: %+v", o)
	}
}

// TestUpgradeBootstrap 自举：共有差异接收、ours-only 保留、新模块跳过、
// origin 立于 HEAD。
func TestUpgradeBootstrap(t *testing.T) {
	up := buildUpstream(t, 2)
	head := gitHeadOf(t, up)
	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"internal/a.go":             "package internal\n",             // 与 gen2 一致 → 无差异
		"internal/own.go":           "package internal // user own\n", // ours-only 保留
		"modules/account/module.go": moduleGo("account"),
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Out: &report, Yes: true}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if tree["internal/own.go"] != "package internal // user own\n" {
		t.Fatal("自举 ours-only 应保留")
	}
	if _, ok := tree["modules/notify/module.go"]; ok {
		t.Fatal("自举新模块默认跳过（不复活优先）")
	}
	if _, ok := tree["internal/platform.go"]; !ok {
		t.Fatal("上游新增散文件应接收")
	}
	if !strings.Contains(report.String(), "receive-module") && !strings.Contains(report.String(), "notify") {
		t.Fatalf("报告应给新模块接收指路: %s", report.String())
	}
	o, found, _ := ReadOrigin(repo)
	if !found || o.SHA != head {
		t.Fatalf("自举后 origin 应立于上游 HEAD: %+v", o)
	}
}

// TestUpgradeBootstrapReceiveModule 自举显式接收：--receive-module 后
// 模块接收+清单集成。
func TestUpgradeBootstrapReceiveModule(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"modules/account/module.go": moduleGo("account"),
	})

	if err := Upgrade(repo, Options{Source: up, ReceiveModule: []string{"notify"}, Yes: true}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if _, ok := tree["modules/notify/module.go"]; !ok {
		t.Fatal("显式接收的模块应落地")
	}
	if !strings.Contains(tree["modules/modules.go"], "notify") {
		t.Fatal("清单应集成 notify")
	}
}

func gitHeadOf(t *testing.T, dir string) string {
	t.Helper()
	out, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse: %v\n%s", err, out)
	}
	return strings.TrimSpace(out)
}

// 静态引用防漂移：编排层消费的 mooth 支持版本（layout 闸口径）。
var _ = newmod.TemplateLayoutVersion

// moduleGo 合规模块源（清单重生成扫描认可的 fwmod.IModule 形态）。
func moduleGo(name string) string {
	return "package " + name + `

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`
}

// worktreeFiles 工作树文件清单（路径 → 内容），不含 .git/ 内部文件——git 自身
// 可能顺手刷新索引，不属于升级写盘。
func worktreeFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == ".git" {
			return filepath.SkipDir
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestMergeFileReturnsConflictCount 三方都改且行重叠：返回的冲突数大于 0，
// 冲突标记写进本地文件；改在不同行时冲突数为 0。
func TestMergeFileReturnsConflictCount(t *testing.T) {
	base := "intro\nbase\nusage\n"
	repo := buildUser(t, map[string]string{
		"docs/guide.md": "intro\nlocal\nusage\n",
	})
	baseDir, targetDir := t.TempDir(), t.TempDir()
	mkTree(t, baseDir, map[string]string{"docs/guide.md": base})

	// 行重叠（中间没有共同的行隔开）→ 冲突
	mkTree(t, targetDir, map[string]string{"docs/guide.md": "intro\nupstream\nusage\n"})
	conflicts, err := mergeFile(repo, baseDir, targetDir, "docs/guide.md", false)
	if err != nil {
		t.Fatalf("冲突不是失败: %v", err)
	}
	if conflicts <= 0 {
		t.Fatalf("行重叠应返回大于 0 的冲突数, 实得 %d", conflicts)
	}
	if got := readTree(t, repo)["docs/guide.md"]; !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("冲突标记应留在本地文件, 实得:\n%s", got)
	}

	// 改在不同行 → 干净合并，冲突数 0
	mkTree(t, repo, map[string]string{"docs/guide.md": "local\nbase\nusage\n"})
	mkTree(t, targetDir, map[string]string{"docs/guide.md": "intro\nbase\nupstream\n"})
	conflicts, err = mergeFile(repo, baseDir, targetDir, "docs/guide.md", false)
	if err != nil {
		t.Fatalf("干净合并不应报错: %v", err)
	}
	if conflicts != 0 {
		t.Fatalf("干净合并的冲突数应为 0, 实得 %d", conflicts)
	}
	if got := readTree(t, repo)["docs/guide.md"]; got != "local\nbase\nupstream\n" {
		t.Fatalf("干净合并应两边都保留, 实得 %q", got)
	}
}

// TestUpgradeDryRunWritesNoFile 预演零写盘：仓内（不含 .git 内部文件）没有
// 任何新增或改动的文件，报告文件也不落盘。
func TestUpgradeDryRunWritesNoFile(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal // user\n",
	})
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})
	before := worktreeFiles(t, repo)

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	after := worktreeFiles(t, repo)
	for p, c := range after {
		if old, ok := before[p]; !ok {
			t.Fatalf("预演不应新增文件, 多出 %s（内容 %q）", p, c)
		} else if old != c {
			t.Fatalf("预演不应改动文件, %s 被改写", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Fatalf("预演不应删除文件, 少了 %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "storage", "logs")); !os.IsNotExist(err) {
		t.Fatalf("预演不应写报告文件: %v", err)
	}
	if !strings.Contains(report.String(), "（预演完成，未写盘）") {
		t.Fatalf("预演应给出完成提示:\n%s", report.String())
	}
}

// TestUpgradeDryRunOnDirtyTreeGivesHint 工作树有未提交改动（此处是未提交的
// 删除——升级做了删除传播之后未提交就重跑的形态）时预演：给出与执行形态
// 相同的提示，不透出读跟踪文件的原始错误。
func TestUpgradeDryRunOnDirtyTreeGivesHint(t *testing.T) {
	up := buildUpstream(t, 2)
	repo := buildUser(t, map[string]string{
		".mooth-layout":   "TEMPLATE_LAYOUT_V6",
		"internal/a.go":   "package internal\n",
		"internal/old.go": "package internal\n",
	})
	WriteOrigin(repo, Origin{SHA: gitHeadOf(t, up), Ref: "v0.1.0"})
	// 未提交的删除：文件已不在磁盘上，仍在 git 索引里
	os.Remove(filepath.Join(repo, "internal/old.go"))

	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report})
	if err == nil {
		t.Fatalf("工作树有未提交改动时预演不应继续:\n%s", report.String())
	}
	out := report.String() + err.Error()
	if !strings.Contains(out, "未提交改动") {
		t.Fatalf("应提示工作树有未提交改动:\n%s", out)
	}
	if strings.Contains(out, "读跟踪文件") {
		t.Fatalf("不应透出读跟踪文件的原始错误:\n%s", out)
	}
}

// buildUpstreamTwoGen 单仓两代的上游：v0.1.0 之上再出一版 v0.2.0。返回仓
// 路径与 v0.2.0 的提交 sha。
func buildUpstreamTwoGen(t *testing.T) (up, head2 string) {
	t.Helper()
	up = buildUpstream(t, 1)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, gitHeadOf(t, up)
}

// buildUserAtV2 使用者仓：装自 v0.2.0，平台文件是 v0.2.0 的形态。
func buildUserAtV2(t *testing.T, head2 string) string {
	t.Helper()
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal // v2\n",
	})
	if err := WriteOrigin(repo, Origin{SHA: head2, Ref: "v0.2.0"}); err != nil {
		t.Fatal(err)
	}
	return repo
}

// assertTreeUnchanged 仓内文件（不含 .git 内部文件）与升级前逐个相同：没有
// 新增、改动或删除。
func assertTreeUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, content := range after {
		old, ok := before[p]
		if !ok {
			t.Fatalf("不应新增文件, 多出 %s（内容 %q）", p, content)
		}
		if old != content {
			t.Fatalf("不应改动文件, %s 被改写", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Fatalf("不应删除文件, 少了 %s", p)
		}
	}
}

// TestUpgradeRefusesDowngrade 降级防护：已装基线是较高的 tag，上游删掉了
// 它、只剩较低的 tag。缺省（取最新 tag）、显式 --tag 指向旧版本、预演三种
// 形态都被拒绝，错误指明目标低于已装基线并给出 --allow-downgrade 出路；
// 被拒绝时仓内没有任何改动（备份与报告都没有落下）。加上该旗标后降级
// 照常完成，基线随之回退到较低的 tag。
func TestUpgradeRefusesDowngrade(t *testing.T) {
	up, head2 := buildUpstreamTwoGen(t)
	git(t, up, "tag", "-d", "v0.2.0") // 上游删掉了较高的 tag，只剩 v0.1.0

	cases := []struct {
		name string
		opts Options
	}{
		{"缺省取最新 tag", Options{}},
		{"显式指定较低 tag", Options{Tag: "v0.1.0"}},
		{"预演", Options{DryRun: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := buildUserAtV2(t, head2)
			before := worktreeFiles(t, repo)
			tc.opts.Source = up
			tc.opts.Out = io.Discard
			err := Upgrade(repo, tc.opts)
			if err == nil {
				t.Fatal("目标低于已装基线应拒绝升级")
			}
			for _, want := range []string{"低于已装基线", "v0.1.0", "v0.2.0", "--allow-downgrade"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("错误应含 %q（目标与已装基线的标注、出路旗标）: %v", want, err)
				}
			}
			assertTreeUnchanged(t, before, worktreeFiles(t, repo))
		})
	}

	repo := buildUserAtV2(t, head2)
	if err := Upgrade(repo, Options{Source: up, AllowDowngrade: true, Out: io.Discard}); err != nil {
		t.Fatalf("显式允许降级时升级应完成: %v", err)
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal\n" {
		t.Fatalf("降级后平台文件应回到较低版本, 实得 %q", got)
	}
	o, found, err := ReadOrigin(repo)
	if err != nil || !found {
		t.Fatalf("降级后基线记录应可读: found=%v err=%v", found, err)
	}
	if o.SHA != gitRevParse(t, up, "v0.1.0^{commit}") || o.Ref != "v0.1.0" {
		t.Fatalf("降级后基线应回退到 v0.1.0, 实得 %+v", o)
	}
}

// TestUpgradeSameCommitNotDowngrade 目标与已装基线是同一个提交不算降级
// （重复升级到同一版本保持现状）：同一 tag 重跑、上游给同一提交另打了 tag、
// 装时记录的是附注 tag 对象而目标按提交解析，三种形态都照常完成。
func TestUpgradeSameCommitNotDowngrade(t *testing.T) {
	up := buildUpstream(t, 1)
	git(t, up, "tag", "-d", "v0.1.0")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "tag", "-a", "-m", "release", "v0.1.0")
	git(t, up, "tag", "v0.1.1") // 同一提交的另一个 tag
	annotated := gitRevParse(t, up, "refs/tags/v0.1.0")
	commit := gitRevParse(t, up, "HEAD")

	cases := []struct {
		name   string
		origin Origin
		tag    string // 空=缺省取最新 tag（v0.1.1）
	}{
		{"同一 tag 重跑", Origin{SHA: annotated, Ref: "v0.1.0"}, "v0.1.0"},
		{"同一提交的另一个 tag", Origin{SHA: annotated, Ref: "v0.1.0"}, ""},
		{"装时记录提交、目标是附注 tag", Origin{SHA: commit, Ref: "v0.1.0"}, "v0.1.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := buildUser(t, map[string]string{
				".mooth-layout": "TEMPLATE_LAYOUT_V6",
				"internal/a.go": "package internal\n",
			})
			if err := WriteOrigin(repo, tc.origin); err != nil {
				t.Fatal(err)
			}
			if err := Upgrade(repo, Options{Source: up, Tag: tc.tag, Out: io.Discard}); err != nil {
				t.Fatalf("目标与基线是同一个提交不应被拒绝: %v", err)
			}
		})
	}
}

// TestUpgradeDivergentTargetNotDowngrade 目标与已装基线互不为对方的祖先
// （上游历史分叉）不是降级：不拦，照常升级。
func TestUpgradeDivergentTargetNotDowngrade(t *testing.T) {
	up, head2 := buildUpstreamTwoGen(t)
	git(t, up, "checkout", "-q", "-b", "legacy", "v0.1.0")
	mkTree(t, up, map[string]string{"internal/legacy.go": "package internal // legacy\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "legacy")
	git(t, up, "tag", "v0.1.5")

	repo := buildUserAtV2(t, head2)
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.1.5", Out: io.Discard}); err != nil {
		t.Fatalf("分叉的目标不是降级, 不应被拒绝: %v", err)
	}
	if got := readTree(t, repo)["internal/legacy.go"]; got != "package internal // legacy\n" {
		t.Fatalf("分叉目标的新增文件应照常接收, 实得 %q", got)
	}
}

// TestUpgradeBootstrapWithoutDowngradeCheck 自举流程（仓内还没有基线记录）
// 没有可比的基线，不做降级检查：仓内文件比上游新也照常对拍并立基线。
func TestUpgradeBootstrapWithoutDowngradeCheck(t *testing.T) {
	up := buildUpstream(t, 1)
	repo := buildUser(t, map[string]string{
		".mooth-layout":   "TEMPLATE_LAYOUT_V6",
		"internal/a.go":   "package internal // newer than upstream\n",
		"internal/own.go": "package internal // user own\n",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Yes: true, Out: &report}); err != nil {
		t.Fatalf("自举没有基线可比, 不应按降级拒绝: %v\n%s", err, report.String())
	}
	if strings.Contains(report.String(), "低于已装基线") {
		t.Fatalf("自举报告不应出现降级字样:\n%s", report.String())
	}
	o, found, err := ReadOrigin(repo)
	if err != nil || !found {
		t.Fatalf("自举后应立基线: found=%v err=%v", found, err)
	}
	if o.SHA != gitHeadOf(t, up) {
		t.Fatalf("基线应立于上游 HEAD: %+v", o)
	}
}

// buildAnnotatedUpstream 三代上游，tag 全是注释 tag：v0.1.0、v0.2.0、v0.3.0
// 依次改写 internal/a.go。
func buildAnnotatedUpstream(t *testing.T) string {
	t.Helper()
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"go.mod":        "module server-api\n\ngo 1.27\n",
		"internal/a.go": "package internal\n",
	})
	for n := 1; n <= 3; n++ {
		if n > 1 {
			mkTree(t, up, map[string]string{"internal/a.go": fmt.Sprintf("package internal // v%d\n", n)})
		}
		git(t, up, "add", "-A")
		git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", fmt.Sprintf("v%d", n))
		git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "tag", "-a", "-m", "release", fmt.Sprintf("v0.%d.0", n))
	}
	return up
}

// commitOfTag tag 指向的提交。
func commitOfTag(t *testing.T, dir, tag string) string {
	t.Helper()
	return gitRevParse(t, dir, tag+"^{commit}")
}

// tagObjectOf 注释 tag 对象自身的 sha（与它指向的提交不同）。
func tagObjectOf(t *testing.T, dir, tag string) string {
	t.Helper()
	return gitRevParse(t, dir, "refs/tags/"+tag)
}

// commitAll 提交仓内全部改动（升级之后工作树必须干净才能再升级）。
func commitAll(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "upgrade")
}

// TestUpgradeRecordsCommitShaForAnnotatedTag 上游的 tag 是注释 tag（tag 对象
// 的 sha 不等于它指向的提交）：升级把基线记到 tag 指向的提交上。上游把装过
// 的 tag 删掉重建（提交不变，tag 对象换了一个）之后再升级，照常完成，不报
// 「上游历史被改写」。源用 file:// 形态——走传输协议，上游已不可达的对象
// 不会像本地路径克隆那样被连带拷过来。
func TestUpgradeRecordsCommitShaForAnnotatedTag(t *testing.T) {
	up := buildAnnotatedUpstream(t)
	source := "file://" + up
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	if err := WriteOrigin(repo, Origin{SHA: commitOfTag(t, up, "v0.1.0"), Ref: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}

	// 第一次升级：显式 --tag
	if err := Upgrade(repo, Options{Source: source, Tag: "v0.2.0", Out: io.Discard}); err != nil {
		t.Fatalf("注释 tag 的上游升级应完成: %v", err)
	}
	o, _, _ := ReadOrigin(repo)
	commit2, tagObj2 := commitOfTag(t, up, "v0.2.0"), tagObjectOf(t, up, "v0.2.0")
	if o.SHA != commit2 || o.SHA == tagObj2 {
		t.Fatalf("基线应记 tag 指向的提交 %s，不记 tag 对象 %s，实得 %s", commit2, tagObj2, o.SHA)
	}
	commitAll(t, repo)

	// 上游把装过的 tag 删掉重建：提交不变，tag 对象换了一个
	git(t, up, "tag", "-d", "v0.2.0")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "tag", "-a", "-m", "re-release", "v0.2.0", commit2)
	if got := tagObjectOf(t, up, "v0.2.0"); got == tagObj2 {
		t.Fatalf("夹具：重建后的 tag 对象应是另一个 sha, 实得 %s", got)
	}

	// 第二次升级：缺省取最新 tag
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: source, Out: &report}); err != nil {
		t.Fatalf("装过的提交仍在上游历史里，tag 重建后的第二次升级不应失败: %v", err)
	}
	out := report.String()
	if strings.Contains(out, "上游历史被改写") || strings.Contains(out, "改按 tag") {
		t.Fatalf("基线按记录的提交直接取到，不应报历史改写、也不该走按 tag 取基线:\n%s", out)
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal // v3\n" {
		t.Fatalf("第二次升级应把上游变更送达, 实得 %q", got)
	}
	o, _, _ = ReadOrigin(repo)
	if o.SHA != commitOfTag(t, up, "v0.3.0") || o.Ref != "v0.3.0" {
		t.Fatalf("基线应推进到 v0.3.0 指向的提交, 实得 %+v", o)
	}
}

// TestCloneTargetShaFromCheckedOutTree 按 tag 取目标：目标的 sha 取自检出树
// 的 HEAD（tag 指向的提交），本地路径与远端两种源一致。
func TestCloneTargetShaFromCheckedOutTree(t *testing.T) {
	bare := buildBareUpstreamWithTagKinds(t)
	for name, source := range map[string]string{"本地路径": bare, "URL": "file://" + bare} {
		t.Run(name, func(t *testing.T) {
			tgt, err := cloneTarget(source, "v0.3.0")
			if err != nil {
				t.Fatal(err)
			}
			defer tgt.cleanup()
			if commit := commitOfTag(t, bare, "v0.3.0"); tgt.sha != commit || tgt.sha != gitHeadOf(t, tgt.dir) {
				t.Fatalf("目标的 sha 应取自检出树（%s）, 实得 %s", commit, tgt.sha)
			}
		})
	}
}

// TestUpgradeTagObjectOrigin 基线记录里是注释 tag 对象的 sha（旧版本 mooth
// 留下的记录）：tag 还在时，基线树与降级判定都落在它指向的提交上；tag 被
// 删掉重建后旧 tag 对象在上游不可达，改按记录的 tag 取回装时的树；tag 也被
// 删掉时无从解析，报基线不可达。
func TestUpgradeTagObjectOrigin(t *testing.T) {
	buildRepoAtV2 := func(t *testing.T, origin Origin) string {
		t.Helper()
		repo := buildUser(t, map[string]string{
			".mooth-layout": "TEMPLATE_LAYOUT_V6",
			"internal/a.go": "package internal // v2\n",
		})
		if err := WriteOrigin(repo, origin); err != nil {
			t.Fatal(err)
		}
		return repo
	}

	t.Run("tag 还在", func(t *testing.T) {
		up := buildAnnotatedUpstream(t)
		source := "file://" + up
		origin := Origin{SHA: tagObjectOf(t, up, "v0.2.0"), Ref: "v0.2.0"}

		// 基线树取自 tag 指向的提交：本地没改过的文件照常接收上游变更
		repo := buildRepoAtV2(t, origin)
		var report strings.Builder
		if err := Upgrade(repo, Options{Source: source, Tag: "v0.3.0", Out: &report}); err != nil {
			t.Fatalf("tag 对象的 sha 可达时升级应完成: %v", err)
		}
		if got := readTree(t, repo)["internal/a.go"]; got != "package internal // v3\n" {
			t.Fatalf("基线树应取自 v0.2.0 的提交, 实得 internal/a.go = %q", got)
		}
		if strings.Contains(report.String(), "改按 tag") {
			t.Fatalf("记录的 sha 可达时不应走按 tag 取基线:\n%s", report.String())
		}

		// 降级判定拿它指向的提交与目标比：目标 v0.1.0 更早，拒绝
		repo = buildRepoAtV2(t, origin)
		err := Upgrade(repo, Options{Source: source, Tag: "v0.1.0", Out: io.Discard})
		if err == nil || !strings.Contains(err.Error(), "低于已装基线") {
			t.Fatalf("目标早于基线指向的提交应拒绝, 实得 %v", err)
		}
	})

	t.Run("tag 被重建", func(t *testing.T) {
		up := buildAnnotatedUpstream(t)
		oldTagObj, commit2 := tagObjectOf(t, up, "v0.2.0"), commitOfTag(t, up, "v0.2.0")
		git(t, up, "tag", "-d", "v0.2.0")
		git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "tag", "-a", "-m", "re-release", "v0.2.0", commit2)

		repo := buildRepoAtV2(t, Origin{SHA: oldTagObj, Ref: "v0.2.0"})
		var report strings.Builder
		if err := Upgrade(repo, Options{Source: "file://" + up, Tag: "v0.3.0", Out: &report}); err != nil {
			t.Fatalf("装时的提交仍在上游，不应报基线不可达: %v", err)
		}
		if got := readTree(t, repo)["internal/a.go"]; got != "package internal // v3\n" {
			t.Fatalf("按 tag 取回的基线树应是装时的提交, 实得 internal/a.go = %q", got)
		}
		if out := report.String(); !strings.Contains(out, "改按 tag v0.2.0") {
			t.Fatalf("报告应说明基线改按 tag 取:\n%s", out)
		}
	})

	t.Run("tag 也被删掉", func(t *testing.T) {
		up := buildAnnotatedUpstream(t)
		oldTagObj := tagObjectOf(t, up, "v0.2.0")
		git(t, up, "tag", "-d", "v0.2.0") // 提交仍在 main 上，记录的 tag 对象已不可达

		repo := buildRepoAtV2(t, Origin{SHA: oldTagObj, Ref: "v0.2.0"})
		err := Upgrade(repo, Options{Source: "file://" + up, Tag: "v0.3.0", Out: io.Discard})
		if err == nil || !strings.Contains(err.Error(), "上游历史被改写") || !strings.Contains(err.Error(), "--source") {
			t.Fatalf("记录的 sha 与 tag 都解析不到时应报基线不可达并给 --source 指路, 实得 %v", err)
		}
	})
}

// gitRevParse 在 dir 解析 rev（rev-parse --verify）。
func gitRevParse(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := runGit(dir, "rev-parse", "--verify", rev)
	if err != nil {
		t.Fatalf("rev-parse %s: %v\n%s", rev, err, out)
	}
	return strings.TrimSpace(out)
}

// TestMigrateLegacyLayoutWordingAndGuard 收尾迁移的措辞与守卫：新旧归属
// 文件并存时只删旧（以新落点为准，不搬运），措辞是「已归一」而非「已迁移」；
// layout 项仅在 .mooth/layout 在场时才删根标记并计入「已迁移」。
func TestMigrateLegacyLayoutWordingAndGuard(t *testing.T) {
	dir := t.TempDir()
	legacyEngines := "[kafka]\nmodules = [\"billing\"]\n"
	freshEngines := "[kafka]\nmodules = [\"other\"]\n"
	if err := os.MkdirAll(filepath.Join(dir, moothpaths.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{
		moothpaths.LegacyEnginesFile: legacyEngines,
		moothpaths.EnginesFile:       freshEngines,
		moothpaths.LayoutFile:        "TEMPLATE_LAYOUT_V6\n",
		moothpaths.LegacyLayoutFile:  "TEMPLATE_LAYOUT_V6\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out strings.Builder
	if err := migrateLegacyLayout(dir, &out); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, moothpaths.EnginesFile)); err != nil || string(got) != freshEngines {
		t.Fatalf("新旧并存应以新落点为准（不搬运）, 实得 (%q, %v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyEnginesFile)); !os.IsNotExist(err) {
		t.Fatalf("并存时旧落点应删除: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, moothpaths.LegacyLayoutFile)); !os.IsNotExist(err) {
		t.Fatalf(".mooth/layout 在场时根标记应删除: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "已归一到 .mooth/：engines.toml") {
		t.Fatalf("新旧并存的删旧应措辞为「已归一」:\n%s", text)
	}
	if !strings.Contains(text, "已迁移到 .mooth/：layout") {
		t.Fatalf("删根布局标记应计入「已迁移」:\n%s", text)
	}
	if strings.Contains(text, "已迁移到 .mooth/：engines.toml") {
		t.Fatalf("删旧不是搬运，不得对并存情形声称「已迁移」:\n%s", text)
	}
}

// TestRefuseDowngradeUncomparable 两个提交无法比较先后（目标提交不在基线
// 克隆的历史里）：报错并指路 --allow-downgrade，不静默放行。
func TestRefuseDowngradeUncomparable(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	tgt := &targetRef{sha: strings.Repeat("a", 40), ref: "v9.9.9"}

	downgraded, err := refuseDowngrade(up, head1, "v0.1.0", tgt, false)
	if err == nil || downgraded {
		t.Fatalf("无法比较先后应报错, 实得 (downgraded=%v, err=%v)", downgraded, err)
	}
	if !strings.Contains(err.Error(), "--allow-downgrade") {
		t.Errorf("错误应指路 --allow-downgrade: %v", err)
	}
}

// TestRefuseDowngradeNamesBranchHEADCause 降级拒绝提示并列三种成因：基线立在
// 上游分支 HEAD（mooth init --branch）而其已高于最新 tag 时，缺省升级（取
// 最新 tag）同样会被判为降级——提示不只列「上游删掉较高 tag」「--tag 指向
// 旧版本」两种。
func TestRefuseDowngradeNamesBranchHEADCause(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	base := gitHeadOf(t, up) // gen2 提交，高于 head1
	tgt := &targetRef{sha: head1, ref: "v0.1.0"}

	downgraded, err := refuseDowngrade(up, base, "branch=main", tgt, false)
	if err == nil || !downgraded {
		t.Fatalf("目标早于基线应判降级, 实得 (downgraded=%v, err=%v)", downgraded, err)
	}
	if !strings.Contains(err.Error(), "分支 HEAD") || !strings.Contains(err.Error(), "--allow-downgrade") {
		t.Errorf("拒绝提示应含分支 HEAD 成因与 --allow-downgrade 出路: %v", err)
	}
}

// TestRefuseDowngradeSameCommitNotDowngrade 重复升级到同一版本不算降级、
// 不误拒。
func TestRefuseDowngradeSameCommitNotDowngrade(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	tgt := &targetRef{sha: head1, ref: "v0.1.0"}

	downgraded, err := refuseDowngrade(up, head1, "v0.1.0", tgt, false)
	if err != nil || downgraded {
		t.Fatalf("同一提交不应判降级, 实得 (downgraded=%v, err=%v)", downgraded, err)
	}
}

// TestResolveBaseFallbackJoinsBothErrors 记录的 sha 不可达、记录的 tag 也不
// 在上游：两次失败的错误一并报出（回退自身的错误不再被丢弃——网络抖动、
// 认证失败时标题不再是「上游历史被改写」一种）。
func TestResolveBaseFallbackJoinsBothErrors(t *testing.T) {
	up, _ := buildUpstreamWithGuide(t)
	var w strings.Builder

	_, _, _, err := resolveBase(&w, up, Origin{SHA: strings.Repeat("f", 40), Ref: "v0.7.7"})
	if err == nil {
		t.Fatal("sha 与 tag 都不可达应报错")
	}
	if !strings.Contains(err.Error(), "上游历史被改写") || !strings.Contains(err.Error(), "按记录的 tag") {
		t.Fatalf("错误应合并 sha 与 tag 两次失败的原因: %v", err)
	}
}

// TestResolveBaseBranchRefNoTagFallback 记录的是分支（branch=）时 sha 不可达
// 不走按 tag 回退（分支头会移动，取回的不是装时的树），直接报错。
func TestResolveBaseBranchRefNoTagFallback(t *testing.T) {
	up, _ := buildUpstreamWithGuide(t)
	var w strings.Builder

	_, _, _, err := resolveBase(&w, up, Origin{SHA: strings.Repeat("f", 40), Ref: "branch=main"})
	if err == nil || !strings.Contains(err.Error(), "上游历史被改写") {
		t.Fatalf("分支形态应直接报错: %v", err)
	}
	if strings.Contains(err.Error(), "按记录的 tag") || strings.Contains(w.String(), "改按 tag") {
		t.Fatalf("分支形态不得回退到按 tag 取基线: %v / %s", err, w.String())
	}
}

// TestResolveBaseTagFallbackCheckoutFullRef tag 回退按 refs/tags/<ref> 全称
// 检出：上游同时存在同名分支与 tag（名字歧义）时仍确定落到 tag 指向的
// 装时提交；一次克隆服务两次检出（不再为回退做第二次完整克隆）。
func TestResolveBaseTagFallbackCheckoutFullRef(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	head2 := gitHeadOf(t, up)
	git(t, up, "branch", "v0.2.0", head1) // 与 tag v0.2.0 同名的分支，指到旧提交

	var w strings.Builder
	_, sha, cleanup, err := resolveBase(&w, up, Origin{SHA: strings.Repeat("f", 40), Ref: "v0.2.0"})
	if err != nil {
		t.Fatalf("按 tag 回退应成功: %v", err)
	}
	defer cleanup()
	if sha != head2 {
		t.Fatalf("回退应落到 tag v0.2.0 指向的装时提交，实际 %s", sha)
	}
	if !strings.Contains(w.String(), "改按 tag") {
		t.Fatalf("回退时应提示已改按 tag 取基线: %s", w.String())
	}
}

// TestReportDirtyHintForPlatformRules 判脏清单的模板维护文件去向提示：
// 平台权威的 .claude 树文件（顶层规则文件/技能/CLAUDE.md）判脏时行尾带
// 去向提示——正解是回流上游或迁入项目约定目录；普通平台文件不带提示，
// 项目权威路径则根本不进判脏清单（applyOwnership 改写在判脏收集之前，
// writeReport 对直驱输入同样守这道口径）。
func TestReportDirtyHintForPlatformRules(t *testing.T) {
	cls := Classification{
		Decisions: []FileDecision{
			{".claude/rules/jwt.md", ActDirty, Q2},
			{"Makefile", ActDirty, Q2},
		},
	}
	var sb strings.Builder
	writeReport(&sb, cls, ApplyResult{}, reportContext{dirty: []string{
		".claude/rules/jwt.md", "Makefile", ".claude/rules/project/x.md",
	}})
	out := sb.String()
	const wantHint = "  ← 模板维护文件，勿就地修改——平台规则修正请回流上游，项目约定迁入 .claude/rules/project/"
	if !strings.Contains(out, "\n  .claude/rules/jwt.md"+wantHint+"\n") {
		t.Fatalf("判脏的 .claude/rules 顶层文件应带去向提示:\n%s", out)
	}
	if !strings.Contains(out, "\n  Makefile\n") {
		t.Fatalf("普通平台文件的判脏行不应带提示:\n%s", out)
	}
	if !strings.Contains(out, "判脏 2 ") {
		t.Fatalf("判脏计数应按过滤后的清单（项目权威不占判脏数）:\n%s", out)
	}
	if strings.Contains(out, ".claude/rules/project/x.md") {
		t.Fatalf("项目权威文件不应出现在判脏清单:\n%s", out)
	}
}

// TestChangelogMigrationHint CHANGELOG.md 迁移提示：本地件原样带着基线的
// 模板版本节标题时逐行列出、提示可自行删除；无重合或基线为空时不提示。
func TestChangelogMigrationHint(t *testing.T) {
	base := []byte("# 变更记录\n\n## v0.1.0（2026-12-01）\n- 初始版本\n\n## v0.2.0\n- 新功能\n")
	ours := []byte("# 本项目变更记录\n\n## v0.1.0（2026-12-01）\n- 初始版本\n\n## 本项目 v1\n- 自己的记录\n")

	hint := changelogMigrationHint(ours, base)
	if !strings.Contains(hint, "检测到含模板的版本节 1 个（逐行）") ||
		!strings.Contains(hint, "  ## v0.1.0（2026-12-01）\n") || !strings.Contains(hint, "可自行删除") {
		t.Fatalf("含模板版本节时应逐行列出并可自行删除, 实得:\n%s", hint)
	}
	if strings.Contains(hint, "v0.2.0") {
		t.Fatalf("ours 没有的版本节不应列出:\n%s", hint)
	}
	// ours 不含基线任何版本节标题 → 无提示
	if got := changelogMigrationHint([]byte("# 本项目变更记录\n\n## 本项目 v1\n"), base); got != "" {
		t.Fatalf("无重合版本节不应提示, 实得:\n%s", got)
	}
	// base 为空 → 无提示
	if got := changelogMigrationHint(ours, nil); got != "" {
		t.Fatalf("基线为空不应提示, 实得:\n%s", got)
	}
}
