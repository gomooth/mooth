package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// buildUpstreamWithMarket 两代上游（含与使用者市场模块撞名的 rbac）。
// gen2：rbac 模块内容变更（撞名——使用者市场标记优先，永不触碰）、
// internal/a.go 演化、example 删除、notify 新增。
func buildUpstreamWithMarket(t *testing.T, gen int) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	files := map[string]string{
		".mooth-layout":             "TEMPLATE_LAYOUT_V6",
		"go.mod":                    "module server-api\n\ngo 1.27\n",
		"internal/a.go":             "package internal\n",
		"modules/account/module.go": moduleGo("account"),
		"modules/example/module.go": moduleGo("example"),
		"modules/rbac/module.go":    moduleGo("rbac"),
	}
	if gen >= 2 {
		delete(files, "modules/example/module.go")
		files["internal/a.go"] = "package internal // v2\n"
		files["modules/rbac/module.go"] = moduleGo("rbac") + "// v2\n"
		files["modules/notify/module.go"] = moduleGo("notify")
	}
	mkTree(t, dir, files)
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen")
	git(t, dir, "tag", "v0.1.0")
	return dir
}

// buildUserWithMarket 使用者仓：平台壳 + 自建模块 + 市场标记模块（撞名
// 带基线标记）+ 改过的平台壳文件。
func buildUserWithMarket(t *testing.T, up string, baseHead string) string {
	t.Helper()
	dir := buildUser(t, map[string]string{
		".mooth-layout":                       "TEMPLATE_LAYOUT_V6",
		"internal/a.go":                       "package internal // user-modified\n",
		"modules/account/module.go":           moduleGo("account"),
		"modules/example/module.go":           moduleGo("example"),
		"modules/mine/module.go":              moduleGo("mine"),
		"modules/rbac/module.go":              moduleGo("rbac") + "// market version\n",
		"modules/rbac/" + addmod.BaselineFile: versionTOML(baseHead),
	})
	return dir
}

func versionTOML(head string) string {
	return "version = \"" + head + "\"\nsource = \"https://example.com/modules\"\ninstalled_at = \"2026-12-04T00:00:00Z\"\n\n[files]\n\"module.go\" = \"abc\"\n\n[models]\n"
}

// TestE2EUpgradeFullChain e2e 全链：平台壳判脏保留+散文件接收、市场
// 模块零触碰（--force 亦不越界）、退役模块删除、自建模块零字节、清单
// 重生成与模块树对拍、origin 推进。
func TestE2EUpgradeFullChain(t *testing.T) {
	up := buildUpstreamWithMarket(t, 1)
	head1 := gitHeadOf(t, up)
	// gen2 演进
	mkTree(t, up, map[string]string{
		"internal/a.go":            "package internal // v2\n",
		"internal/new.go":          "package internal // added\n",
		"modules/rbac/module.go":   moduleGo("rbac") + "// v2\n",
		"modules/notify/module.go": moduleGo("notify"),
	})
	os.RemoveAll(filepath.Join(up, "modules/example"))
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	repo := buildUserWithMarket(t, up, head1)
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})
	marketBefore := readTree(t, repo)["modules/rbac/module.go"]
	mineBefore := readTree(t, repo)["modules/mine/module.go"]

	// --force：判脏全覆盖 + 市场标记模块仍然不碰（不变量优先于 force）
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Force: true}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	// 平台壳散文件接收
	if tree["internal/new.go"] != "package internal // added\n" {
		t.Fatal("上游新增散文件应接收")
	}
	// 判脏+force：平台壳覆盖为 v2
	if tree["internal/a.go"] != "package internal // v2\n" {
		t.Fatalf("force 判脏应覆盖: %q", tree["internal/a.go"])
	}
	// 市场标记模块零触碰（不变量机器强制，--force 不越界）
	if tree["modules/rbac/module.go"] != marketBefore {
		t.Fatalf("市场标记模块 --force 也不应触碰:\n%q\nvs\n%q", tree["modules/rbac/module.go"], marketBefore)
	}
	// 自建模块零字节
	if tree["modules/mine/module.go"] != mineBefore {
		t.Fatal("自建模块不应动")
	}
	// 退役模块删除不复活
	if _, ok := tree["modules/example/module.go"]; ok {
		t.Fatal("退役模块应删除")
	}
	// 新模块接收+清单集成
	if _, ok := tree["modules/notify/module.go"]; !ok {
		t.Fatal("新模板模块（标准流程）应接收")
	}
	manifest := tree["modules/modules.go"]
	for _, m := range []string{"account", "mine", "notify", "rbac"} {
		if !strings.Contains(manifest, m+".Module") {
			t.Fatalf("清单应含 %s:\n%s", m, manifest)
		}
	}
	if strings.Contains(manifest, "example.Module") {
		t.Fatalf("清单不应含已删除的 example:\n%s", manifest)
	}
	// 清单与模块树对拍（树里的模块目录=清单登记集）
	entries, _ := os.ReadDir(filepath.Join(repo, "modules"))
	dirNames := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			dirNames[e.Name()] = true
		}
	}
	for _, d := range clsOf(t, manifest) {
		if !dirNames[d] {
			t.Fatalf("清单登记 %s 无对应目录", d)
		}
	}
	// origin 推进
	o, _, _ := ReadOrigin(repo)
	if o.Ref != "v0.2.0" {
		t.Fatalf("origin = %+v", o)
	}
}

// clsOf 从清单源码提取登记模块名（对拍辅助）。
func clsOf(t *testing.T, manifest string) []string {
	t.Helper()
	var names []string
	for _, line := range strings.Split(manifest, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "server-api/modules/") {
			names = append(names, strings.TrimSuffix(strings.TrimPrefix(line, "server-api/modules/"), "\""))
		}
	}
	return names
}

// TestE2EUpgradeReportOnDisk 报告落盘留痕（storage/logs/ 下有实物）。
func TestE2EUpgradeReportOnDisk(t *testing.T) {
	up := buildUpstreamWithMarket(t, 1)
	head1 := gitHeadOf(t, up)
	repo := buildUserWithMarket(t, up, head1)
	WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"})

	if err := Upgrade(repo, Options{Source: up, Tag: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	logs, err := os.ReadDir(filepath.Join(repo, "storage", "logs"))
	if err != nil || len(logs) == 0 {
		t.Fatalf("报告应落盘留痕: %v %v", logs, err)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "storage", "logs", logs[0].Name()))
	if !strings.Contains(string(data), "模板升级报告") {
		t.Fatalf("落盘内容应是升级报告:\n%s", string(data))
	}
}
