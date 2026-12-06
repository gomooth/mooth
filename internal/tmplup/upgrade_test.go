package tmplup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
// sha 在上游已不存在（历史被改写形态），错误文案须带「上游历史被改写」
// 判定与 --source 本地逃生门修复指引。
func TestUpgradeOriginUnreachableDiagnostics(t *testing.T) {
	up := buildUpstream(t, 1)
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})
	if err := WriteOrigin(repo, Origin{SHA: strings.Repeat("0", 40), Ref: "v0.1.0"}); err != nil {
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
