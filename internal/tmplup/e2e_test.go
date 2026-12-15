package tmplup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/moothpaths"
)

// dotMoothGitignore 新模板布局 .mooth/.gitignore 夹具内容：整目录忽略，
// mooth 自留文件白名单放行（origin/layout/engines 与 .gitignore 自身；
// 与 tmplinit 夹具同款）。
const dotMoothGitignore = "*\n!/.gitignore\n!/origin\n!/layout\n!/engines.toml\n"

// buildUpstreamWithMarket 两代上游（含与使用者市场模块撞名的 rbac）。
// gen2：rbac 模块内容变更（撞名——使用者市场标记优先，永不触碰）、
// internal/a.go 演化、example 删除、notify 新增。
func buildUpstreamWithMarket(t *testing.T, gen int) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	files := map[string]string{
		".mooth/layout":             "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":         dotMoothGitignore,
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
		".mooth/layout":                       "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":                   dotMoothGitignore,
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
	if err := WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	marketBefore := readTree(t, repo)["modules/rbac/module.go"]
	mineBefore := readTree(t, repo)["modules/mine/module.go"]

	// --force：判脏全覆盖 + 市场标记模块仍然不碰（不变量优先于 force）
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Force: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	// 接收数即真实变更数：上游改过的 internal/a.go（--force 覆盖）与上游
	// 新增的 internal/new.go、notify 模块各计 1；上游未改的文件不占接收数
	if out := report.String(); !strings.Contains(out, "接收 3 / 删除 1 / 判脏 1 / 跳过 0 / 保留 0") {
		t.Fatalf("报告计数应按真实变更数:\n%s", out)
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

// enginesGo 平台壳的引擎接线文件（使用者常在这里追加自己的接线）。
func enginesGo() string {
	return "package queuer\n\nvar engines = []string{\"redis\"}\n"
}

// buildUpstreamWithEngines 两代上游（v0.1.1 → v0.2.0）：两代之间只有
// internal/a.go 与 docs/guide.md 变化，引擎接线文件与其余文件内容不变。
// 判脏样板文件用 docs/guide.md（平台权威）：README.md 是项目权威，所有权
// 接线后永不判脏、--force/--merge 都碰不到它，演不了这个角色。
func buildUpstreamWithEngines(t *testing.T) (up, baseHead string) {
	t.Helper()
	up = buildUpstream(t, 1)
	mkTree(t, up, map[string]string{
		"internal/server/queuer/engines.go": enginesGo(),
		"docs/guide.md":                     fiveLineDoc("l4"),
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "engines")
	git(t, up, "tag", "v0.1.1")
	baseHead = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"internal/a.go": "package internal // v2\n",
		"docs/guide.md": fiveLineDoc("upstream"), // 上游改第 4 行
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "next")
	git(t, up, "tag", "v0.2.0")
	return up, baseHead
}

// localWiring 使用者自己接的引擎接线（本地版引擎接线文件的内容）。
const localWiring = "// 本地接线：kafka\n"

// localGuide 使用者版 docs/guide.md：改了第 2 行（上游改的是第 4 行，隔着
// 未改的行——本地与上游都改过，合并时无冲突）。
const localGuide = "l1\nlocal\nl3\nl4\nl5\n"

// buildUserWithLocalWiring 使用者仓：装自 v0.1.1，改了两处——引擎接线文件
// （上游两代都没动它，只有本地改过）与 docs/guide.md（上游也改了）；其余
// 文件与基线相同。布局标记刻意留在旧落点仓根 .mooth-layout：它的上游是
// buildUpstream（升级测试的通用夹具，标记也在旧落点），升级对拍以基线树
// 为锚、跟踪面逐文件对拍，两侧布局标记落点必须一致——一侧迁一侧未迁会
// 产出「上游已删/上游新增 .mooth/layout」的假差异（Q4 跳过 / Q7 保留）。
// 这对夹具因此保留旧布局形态，兼作双读回退的实证面。
func buildUserWithLocalWiring(t *testing.T, baseHead string) string {
	t.Helper()
	repo := buildUser(t, map[string]string{
		".mooth-layout":                     "TEMPLATE_LAYOUT_V6",
		"internal/a.go":                     "package internal\n",
		"internal/old.go":                   "package internal\n",
		"internal/server/queuer/engines.go": enginesGo() + localWiring,
		"docs/guide.md":                     localGuide,
		"modules/account/module.go":         moduleGo("account"),
		"modules/example/module.go":         moduleGo("example"),
		"modules/modules.go":                "package modules\n",
	})
	if err := WriteOrigin(repo, Origin{SHA: baseHead, Ref: "v0.1.1"}); err != nil {
		t.Fatal(err)
	}
	return repo
}

// TestE2EUpgradeLocalOnlyChangeNotDirty 只有本地改过的文件（上游未动）不判脏：
// 默认、--force、--merge、--dry-run 四种模式下它的内容都不变，报告单列
// 「本地改动保留」；判脏清单里只有双边都改过的 docs/guide.md，--force 与
// --merge 只动它；上游真实变更照常接收，接收数即真实变更数。
func TestE2EUpgradeLocalOnlyChangeNotDirty(t *testing.T) {
	up, baseHead := buildUpstreamWithEngines(t)
	wired := enginesGo() + localWiring
	upstreamGuide := fiveLineDoc("upstream")
	mergedGuide := "l1\nlocal\nl3\nupstream\nl5\n"

	cases := []struct {
		name string
		opts Options
		// docs/guide.md（双边都改过）在本模式下的结局
		wantGuide string
		// 计数行：接收数即真实变更数；判脏 1 即 docs/guide.md；本地改动保留
		// 单列，同一个文件不计入「保留」
		wantCount string
	}{
		// 默认跳过，docs/guide.md 保持本地版
		{"默认", Options{}, localGuide, "接收 1 / 删除 0 / 判脏 1 / 跳过 0 / 保留 0"},
		// --force 覆盖为上游版，判脏文件改计入接收
		{"force", Options{Force: true}, upstreamGuide, "接收 2 / 删除 0 / 判脏 1 / 跳过 0 / 保留 0"},
		// --merge 两边都保留；合并落盘的文件不计入接收
		{"merge", Options{Merge: true}, mergedGuide, "接收 1 / 删除 0 / 判脏 1 / 跳过 0 / 保留 0"},
		// 预演不写盘，docs/guide.md 保持本地版
		{"dry-run", Options{DryRun: true}, localGuide, "接收 1 / 删除 0 / 判脏 1 / 跳过 0 / 保留 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := buildUserWithLocalWiring(t, baseHead)
			c.opts.Source, c.opts.Tag = up, "v0.2.0"
			var report strings.Builder
			c.opts.Out = &report
			if err := Upgrade(repo, c.opts); err != nil {
				t.Fatal(err)
			}
			out := report.String()
			tree := readTree(t, repo)
			if got := tree["internal/server/queuer/engines.go"]; got != wired {
				t.Fatalf("只有本地改过的文件不应被改动:\n%s", got)
			}
			if got := tree["docs/guide.md"]; got != c.wantGuide {
				t.Fatalf("双边都改过的文件在本模式下的结局不符, 实得 %q", got)
			}
			// 判脏清单只有 docs/guide.md（判脏 1 即它）：引擎接线文件不在其中
			if !strings.Contains(out, "⚠️ 判脏 1 文件") || !strings.Contains(out, "\n  docs/guide.md\n") {
				t.Fatalf("判脏清单应恰为双边都改过的 docs/guide.md:\n%s", out)
			}
			if !strings.Contains(out, "本地改动保留 1（相对上次升级的基线，") || !strings.Contains(out, "internal/server/queuer/engines.go") {
				t.Fatalf("报告应单列本地改动保留及其文件:\n%s", out)
			}
			if !strings.Contains(out, c.wantCount) {
				t.Fatalf("计数行应为 %s:\n%s", c.wantCount, out)
			}
			// --merge 干净合并的文件在报告里列出（「合并 1，其中冲突 0」后
			// 跟空清单看不出 N 是哪些文件）
			if c.opts.Merge && !c.opts.DryRun && !strings.Contains(out, "  docs/guide.md（干净合并）") {
				t.Fatalf("--merge 干净合并的文件应列出，实际:\n%s", out)
			}
			// 落盘的报告同样列明（预演之外都留痕）
			if !c.opts.DryRun {
				logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
				if len(logs) != 1 {
					t.Fatalf("应恰有一份落盘报告: %v", logs)
				}
				data, _ := os.ReadFile(logs[0])
				if !strings.Contains(string(data), "本地改动保留 1") {
					t.Fatalf("落盘报告应单列本地改动保留:\n%s", data)
				}
			}
			// 上游真实变更照常接收（预演不写盘）
			wantA := "package internal // v2\n"
			if c.opts.DryRun {
				wantA = "package internal\n"
			}
			if got := tree["internal/a.go"]; got != wantA {
				t.Fatalf("上游改过的文件应接收, 实得 %q", got)
			}
		})
	}
}

// TestE2EUpgradeBackupOnlyRealChanges 备份只含真实变更：编译自检失败后保留
// 的备份目录里没有上游未改的文件；恢复后平台文件回到升级前形态。
func TestE2EUpgradeBackupOnlyRealChanges(t *testing.T) {
	up, baseHead := buildUpstreamWithEngines(t)
	repo := buildUserWithLocalWiring(t, baseHead)
	before := readTree(t, repo)

	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Verify: func() error {
		return fmt.Errorf("编译失败（模拟）")
	}})
	if err == nil {
		t.Fatal("编译自检失败应报错")
	}
	backup := readTree(t, filepath.Join(repo, backupDirName))
	// 备份目录里只有：自己的 .gitignore、上游改过的 internal/a.go，以及
	// go.mod 与清单这两个每次升级都会被改写的结构化文件
	if got := pathsOf(backup); got != ".gitignore, "+backupTreeDir+"/go.mod, "+backupTreeDir+"/internal/a.go, "+backupTreeDir+"/modules/modules.go" {
		t.Fatalf("备份应只含会被改写的文件, 实得: %s", got)
	}
	after := readTree(t, repo)
	for k, v := range before {
		if strings.HasPrefix(k, ".git/") {
			continue
		}
		if after[k] != v {
			t.Fatalf("恢复后 %s 应回到原样: %q vs %q", k, after[k], v)
		}
	}
}

// pathsOf 树的路径排序清单（断言失败信息用）。
func pathsOf(tree map[string]string) string {
	paths := make([]string, 0, len(tree))
	for p := range tree {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return strings.Join(paths, ", ")
}

// TestE2EUpgradeReportOnDisk 报告落盘留痕（storage/logs/ 下有实物）。
func TestE2EUpgradeReportOnDisk(t *testing.T) {
	up := buildUpstreamWithMarket(t, 1)
	head1 := gitHeadOf(t, up)
	repo := buildUserWithMarket(t, up, head1)
	if err := WriteOrigin(repo, Origin{SHA: head1, Ref: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}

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

// buildUpstreamWithGuide 两代上游：v0.1.0 有五行文档 docs/guide.md 与含 NUL
// 字节的 assets/logo.bin；v0.2.0 把文档第 4 行改成 upstream，并给二进制
// 文件改版。
func buildUpstreamWithGuide(t *testing.T) (up, head1 string) {
	t.Helper()
	up = t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"go.mod":            "module server-api\n\ngo 1.27\n",
		"docs/guide.md":     fiveLineDoc("l4"),
		"assets/logo.bin":   "PNG\x00base\n",
		"internal/a.go":     "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"docs/guide.md":   fiveLineDoc("upstream"),
		"assets/logo.bin": "PNG\x00upstream\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// fiveLineDoc 五行文档，第 4 行取 line4。
func fiveLineDoc(line4 string) string {
	return "l1\nl2\nl3\n" + line4 + "\nl5\n"
}

// buildUserWithOrigin 使用者仓（装自 head1，装自记录随首提入库——与 init 的
// 形态一致）。装自记录刻意落在旧落点 .mooth-origin：模拟尚未迁移的既有使
// 用者仓，升级链全程经 ReadOrigin 的双读回退读取（写者迁移后旧路径兜底的
// 实证面）。
func buildUserWithOrigin(t *testing.T, head1 string, files map[string]string) string {
	t.Helper()
	repo := buildUser(t, files)
	line := fmt.Sprintf("TEMPLATE_REF %s %s", head1, "v0.1.0")
	if err := os.WriteFile(filepath.Join(repo, moothpaths.LegacyOriginFile), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "origin")
	return repo
}

// TestUpgradeMergeReportsConflicts --merge 有冲突：报告写出合并数、冲突数与
// 冲突文件，Upgrade 返回 ErrMergeConflicts，文件里留冲突标记，基线照常
// 推进；未提交就重跑给出提示；解决并提交后，下次升级该文件按本地改动
// 保留、不再判脏。
func TestUpgradeMergeReportsConflicts(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     fiveLineDoc("local"), // 与上游改在同一行
		"internal/a.go":     "package internal\n",
	})
	head2 := gitHeadOf(t, up)

	// 带冲突标记的树编译必败，而自检失败会回滚整个升级——有冲突时不做自检
	verifyCalled := false
	verify := func() error {
		verifyCalled = true
		return nil
	}
	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, Out: &report, Verify: verify})
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("有冲突应返回 ErrMergeConflicts, 实得 %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "合并 1，其中冲突 1") {
		t.Fatalf("报告应写出合并数与冲突数:\n%s", out)
	}
	// 冲突清单按整行对拍（带情形后缀）：只查文件名的话，前面「判脏 N 文件」
	// 的清单就能让断言成立
	const guideConflict = "  docs/guide.md（冲突标记已留在文件里，解决后再提交）"
	if !strings.Contains(out, "\n"+guideConflict+"\n") {
		t.Fatalf("报告的冲突清单应列出该文件及其情形:\n%s", out)
	}
	// 冲突清单只在报告段出现一次：错误只保留一句结论（命令层据此识别冲突
	// 与给独立退出码），不把文件清单再重复一遍
	if !strings.Contains(err.Error(), "1 个文件需要人工处理") || strings.Contains(err.Error(), guideConflict) {
		t.Fatalf("错误应只保留一句结论、清单归报告段，实得: %v", err)
	}
	if got := readTree(t, repo)["docs/guide.md"]; !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("冲突标记应留在文件里, 实得:\n%s", got)
	}
	if verifyCalled {
		t.Fatal("有冲突时不应做编译自检")
	}
	// 基线照常推进
	o, found, _ := ReadOrigin(repo)
	if !found || o.SHA != head2 || o.Ref != "v0.2.0" {
		t.Fatalf("有冲突时基线也应推进, 实得 %+v", o)
	}
	// 落盘的报告同样写出冲突
	logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
	if len(logs) != 1 {
		t.Fatalf("应恰有一份落盘报告: %v", logs)
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(data), "合并 1，其中冲突 1") || !strings.Contains(string(data), "\n"+guideConflict+"\n") {
		t.Fatalf("落盘报告应与终端一致写出冲突:\n%s", data)
	}

	// 未提交就重跑：明确提示，不透出读跟踪文件的原始错误
	err = Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report})
	if err == nil || !strings.Contains(err.Error(), "未提交改动") || strings.Contains(err.Error(), "读跟踪文件") {
		t.Fatalf("未提交就重跑应提示先提交或恢复, 实得 %v", err)
	}

	// 解决冲突并提交；上游再出一版（没有再动这个文件）
	mkTree(t, repo, map[string]string{"docs/guide.md": fiveLineDoc("resolved")})
	git(t, repo, "add", "-A")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "resolve")
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v3\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen3")
	git(t, up, "tag", "v0.3.0")

	report.Reset()
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.3.0", Out: &report, Merge: true}); err != nil {
		t.Fatalf("解决冲突后的下次升级不应再报冲突: %v", err)
	}
	out = report.String()
	if !strings.Contains(out, "判脏 0") || strings.Contains(out, "冲突") {
		t.Fatalf("解决后的文件下次升级不应再判脏或报冲突:\n%s", out)
	}
	if !strings.Contains(out, "本地改动保留 1") || !strings.Contains(out, "docs/guide.md") {
		t.Fatalf("解决后的文件下次升级应按本地改动保留:\n%s", out)
	}
}

// TestUpgradeMergeSkipsBinary 判脏文件是非文本（含 NUL 字节）：不合并，
// 本地文件逐字节原样，计入冲突清单并计入冲突数；同一批里的文本文件照常
// 合并。
func TestUpgradeMergeSkipsBinary(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	localLogo := "PNG\x00local\n"
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     "l1-local\nl2\nl3\nl4\nl5\n", // 与上游改不在同一行
		"assets/logo.bin":   localLogo,
	})

	// 没有文件留冲突标记，树可以编译——编译自检照常执行
	verifyCalled := false
	verify := func() error {
		verifyCalled = true
		return nil
	}
	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, Out: &report, Verify: verify})
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("非文本文件应计入冲突、以非零结果结束, 实得 %v", err)
	}
	if !verifyCalled {
		t.Fatal("没有冲突标记时编译自检应照常执行")
	}
	tree := readTree(t, repo)
	if tree["assets/logo.bin"] != localLogo {
		t.Fatalf("非文本文件不应被合并或改写, 实得 %q", tree["assets/logo.bin"])
	}
	if tree["docs/guide.md"] != "l1-local\nl2\nl3\nupstream\nl5\n" {
		t.Fatalf("文本文件应照常合并, 实得 %q", tree["docs/guide.md"])
	}
	out := report.String()
	if !strings.Contains(out, "合并 2，其中冲突 1") {
		t.Fatalf("报告应写出合并数与冲突数（非文本文件计入冲突）:\n%s", out)
	}
	// 整行对拍（带情形后缀）：文件名同时出现在前面的判脏清单里
	if !strings.Contains(out, "\n  assets/logo.bin（非文本文件，未合并，本地版保留）\n") {
		t.Fatalf("冲突清单应列出非文本文件及其情形:\n%s", out)
	}
}

// placeholderConfig 使用者的配置文件内容（占位值，不是真实口令）。
const placeholderConfig = "[app]\nname = \"mine\"\n\n[data]\npassword = \"placeholder\"\n"

// storageGitignore 模板仓 storage/.gitignore 的内容：storage 下默认全部
// 忽略，只放行配置示例与 CI 配置——使用者自己的 config.toml 不入 git。
const storageGitignore = "*\n!.gitignore\n!config\n!config/*.example.*\n!config/config.ci.toml\n"

// exampleConfig 上游的配置示例；newSectionValue 非空时带 [newsection] 段。
func exampleConfig(newSectionValue string) string {
	example := "[app]\nname = \"demo\"\n"
	if newSectionValue != "" {
		example += "\n[newsection]\nkey = \"" + newSectionValue + "\"\n"
	}
	return example
}

// buildUpstreamWithConfig 两代上游：v0.1.0 的配置示例只有 [app] 段；
// v0.2.0 的示例新增 [newsection] 段，internal/a.go 改版。
func buildUpstreamWithConfig(t *testing.T) (up, head1 string) {
	t.Helper()
	up = t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":                      "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":                  dotMoothGitignore,
		"go.mod":                             "module server-api\n\ngo 1.27\n",
		"internal/a.go":                      "package internal\n",
		"storage/.gitignore":                 storageGitignore,
		"storage/config/config.example.toml": exampleConfig(""),
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"internal/a.go":                      "package internal // v2\n",
		"storage/config/config.example.toml": exampleConfig("v"),
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// buildUserWithConfig 使用者仓：装自 head1；本地配置文件 config.toml 不入
// git（与 init 出生的形态一致），里面是占位值。
func buildUserWithConfig(t *testing.T, head1 string) string {
	t.Helper()
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":                      "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":                  dotMoothGitignore,
		"internal/a.go":                      "package internal\n",
		"storage/.gitignore":                 storageGitignore,
		"storage/config/config.example.toml": exampleConfig(""),
	})
	mkTree(t, repo, map[string]string{"storage/config/config.toml": placeholderConfig})
	return repo
}

// TestE2EUpgradeRestoresAppendedConfig 配置回放与恢复走完整升级链：上游
// 配置示例新增了段——升级把它追加到使用者 config.toml 的末尾，原有内容
// 不变；升级失败时配置文件截回原长度、与升级前逐字节相同，同批被改写的
// 平台文件（含配置示例）也恢复。备份目录里没有配置文件的副本，带内容为
// * 的 .gitignore；备份目录保留下来时报告提示它的位置。
func TestE2EUpgradeRestoresAppendedConfig(t *testing.T) {
	up, head1 := buildUpstreamWithConfig(t)

	// 成功：新配置段追加在末尾，备份目录清理
	repo := buildUserWithConfig(t, head1)
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if cfg := tree["storage/config/config.toml"]; !strings.HasPrefix(cfg, placeholderConfig) || !strings.Contains(cfg, "[newsection]") {
		t.Fatalf("新配置段应追加在末尾、原有内容不变, 实得:\n%s", cfg)
	}
	if got := tree["storage/config/config.example.toml"]; got != exampleConfig("v") {
		t.Fatalf("配置示例应接收上游新版, 实得 %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, backupDirName)); !os.IsNotExist(err) {
		t.Fatalf("成功后备份目录应清理: %v", err)
	}

	// 失败：配置文件截回，同批改写的文件恢复，备份目录保留并提示位置
	repo = buildUserWithConfig(t, head1)
	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report, Verify: func() error {
		return fmt.Errorf("编译失败（模拟）")
	}})
	if err == nil {
		t.Fatal("编译自检失败应报错")
	}
	after := readTree(t, repo)
	if got := after["storage/config/config.toml"]; got != placeholderConfig {
		t.Fatalf("恢复应把配置文件截回追加前, 实得 %q", got)
	}
	for p, want := range map[string]string{
		"internal/a.go":                      "package internal\n",
		"storage/config/config.example.toml": exampleConfig(""),
	} {
		if got := after[p]; got != want {
			t.Fatalf("恢复后 %s 应回到升级前, 实得 %q", p, got)
		}
	}
	if !strings.Contains(report.String(), filepath.Join(repo, backupDirName)) {
		t.Fatalf("备份目录保留下来时报告应提示它的位置:\n%s", report.String())
	}
	backup := readTree(t, filepath.Join(repo, backupDirName))
	if backup[".gitignore"] != "*" {
		t.Fatalf("备份目录应带内容为 * 的 .gitignore, 实得 %q（备份清单 %s）", backup[".gitignore"], pathsOf(backup))
	}
	// 配置示例是平台文件，照常备份；使用者的 config.toml 没有副本
	if got := backup[backupTreeDir+"/storage/config/config.example.toml"]; got != exampleConfig("") {
		t.Fatalf("配置示例的升级前内容应在备份里, 实得 %q（备份清单 %s）", got, pathsOf(backup))
	}
	for p, content := range backup {
		if strings.Contains(content, "password") {
			t.Fatalf("备份目录里不该有配置文件的副本: %s", p)
		}
	}
}

// buildMergeTrialFixture 两代上游：gen2 把 docs/guide.md 第 4 行改成 upstream
// （与本地改同行——--merge 冲突）、新增 docs/extra.md（使用者自有同名不同
// 内容——无装时基线可比，合并降级）。
func buildMergeTrialFixture(t *testing.T) (up, head1 string) {
	t.Helper()
	up = t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"go.mod":            "module server-api\n\ngo 1.27\n",
		"docs/guide.md":     fiveLineDoc("l4"),
		"internal/a.go":     "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"docs/guide.md": fiveLineDoc("upstream"),
		"docs/extra.md": "upstream extra\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// TestUpgradeMergeDryRunTrialsConflicts --dry-run --merge 预演试算合并冲突：
// git merge-file -p 不落盘算出冲突与降级，报告与执行形态同口径（合并数、
// 冲突清单、降级清单）；文件原样、不落报告。
func TestUpgradeMergeDryRunTrialsConflicts(t *testing.T) {
	up, head1 := buildMergeTrialFixture(t)
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     fiveLineDoc("local"),
		"docs/extra.md":     "local extra\n",
		"internal/a.go":     "package internal\n",
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, DryRun: true, Out: &report}); err != nil {
		t.Fatalf("预演不应报错: %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "合并 2，其中冲突 1") {
		t.Fatalf("预演应试算合并数与冲突数（降级计入合并总数）:\n%s", out)
	}
	if !strings.Contains(out, "  docs/guide.md（冲突标记已留在文件里，解决后再提交）") {
		t.Fatalf("预演应列出试算出的冲突文件:\n%s", out)
	}
	if !strings.Contains(out, "  docs/extra.md（无装时基线可比对，已保留本地版）") {
		t.Fatalf("预演应列出无基线可比的降级文件:\n%s", out)
	}
	tree := readTree(t, repo)
	if got := tree["docs/guide.md"]; got != fiveLineDoc("local") {
		t.Fatalf("预演试算不得改写文件, 实得 %q", got)
	}
	if got := tree["docs/extra.md"]; got != "local extra\n" {
		t.Fatalf("预演试算不得改写文件, 实得 %q", got)
	}
	if logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log")); len(logs) != 0 {
		t.Fatalf("预演不应落盘报告: %v", logs)
	}
}

// TestUpgradeMergeDegradeCountedInReport 合并降级（无装时基线可比）进落盘
// 报告并计入「合并 N」；降级文件保留本地版。
func TestUpgradeMergeDegradeCountedInReport(t *testing.T) {
	up, head1 := buildMergeTrialFixture(t)
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     fiveLineDoc("local"),
		"docs/extra.md":     "local extra\n",
		"internal/a.go":     "package internal\n",
	})

	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, Out: &report})
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("有冲突应以冲突结束, 实得 %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "合并 2，其中冲突 1") {
		t.Fatalf("降级文件应计入合并总数:\n%s", out)
	}
	if !strings.Contains(out, "  docs/extra.md（无装时基线可比对，已保留本地版）") {
		t.Fatalf("终端报告应列出降级文件与原因:\n%s", out)
	}
	logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
	if len(logs) != 1 {
		t.Fatalf("应恰有一份落盘报告: %v", logs)
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(data), "合并 2，其中冲突 1") || !strings.Contains(string(data), "docs/extra.md（无装时基线可比对，已保留本地版）") {
		t.Fatalf("落盘报告应与终端一致计入降级:\n%s", data)
	}
	tree := readTree(t, repo)
	if got := tree["docs/extra.md"]; got != "local extra\n" {
		t.Fatalf("降级文件应保留本地版, 实得 %q", got)
	}
	if got := tree["docs/guide.md"]; !strings.Contains(got, "<<<<<<<") {
		t.Fatalf("冲突文件应留标记, 实得 %q", got)
	}
}

// TestUpgradeMigratesLegacyMarkersAtTail 旧布局仓的成功收尾迁移：旧布局
// 用户仓（根 .mooth-origin/.mooth-layout/.mooth-engines.toml）升到已迁新
// 布局的上游——预演零写盘，三个根旧文件原样；真升级后 .mooth/origin 立新
// 基线（TEMPLATE_REF <sha> <tag>）、三个根旧文件消失、.mooth/engines.toml
// 与旧文件字节相同、.mooth/layout 在场。
func TestUpgradeMigratesLegacyMarkersAtTail(t *testing.T) {
	// 上游两代：v0.1.0 旧布局（buildUpstream 夹具，根 .mooth-layout），
	// v0.2.0 迁新布局（.mooth/layout + .mooth/.gitignore，根标记删除）
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
	})
	os.Remove(filepath.Join(up, ".mooth-layout"))
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "new layout")
	git(t, up, "tag", "v0.2.0")
	head2 := gitHeadOf(t, up)

	legacyEngines := "[kafka]\nmodules = [\"billing\"]\n"
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout":       "TEMPLATE_LAYOUT_V6",
		".mooth-engines.toml": legacyEngines,
		"internal/a.go":       "package internal\n",
	})
	legacyRootFiles := []string{moothpaths.LegacyOriginFile, moothpaths.LegacyLayoutFile, moothpaths.LegacyEnginesFile}

	// 预演：零写盘，三个根旧文件原样
	var preview strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &preview}); err != nil {
		t.Fatalf("预演不应报错: %v", err)
	}
	for _, rel := range legacyRootFiles {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Fatalf("预演后旧落点 %s 应原样保留: %v", rel, err)
		}
	}

	// 真升级
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, moothpaths.OriginFile))
	if err != nil {
		t.Fatalf("新落点装自记录应存在: %v", err)
	}
	if got := string(data); got != fmt.Sprintf("TEMPLATE_REF %s v0.2.0", head2) {
		t.Fatalf(".mooth/origin 应立 v0.2.0 新基线, 实得 %q", got)
	}
	for _, rel := range legacyRootFiles {
		if _, err := os.Stat(filepath.Join(repo, rel)); !os.IsNotExist(err) {
			t.Fatalf("升级后旧落点 %s 应消失: %v", rel, err)
		}
	}
	got, err := os.ReadFile(filepath.Join(repo, moothpaths.EnginesFile))
	if err != nil {
		t.Fatalf(".mooth/engines.toml 应存在: %v", err)
	}
	if string(got) != legacyEngines {
		t.Fatalf("迁移应逐字搬入, got:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LayoutFile)); err != nil {
		t.Fatalf(".mooth/layout 应在场: %v", err)
	}
	if out := report.String(); !strings.Contains(out, "已迁移到 .mooth/：engines.toml") {
		t.Fatalf("成功收尾应提示已迁移项:\n%s", out)
	}
}

// TestBootstrapTailRemovesRootLayout 首跑自举的收尾删除：自举没有 base，
// 根 .mooth-layout 按 Q7 保留在盘上；上游新布局的 .mooth/layout 送达后，
// 成功收尾把根标记删掉（收到新布局才删——保留语义不被收尾越过）。
func TestBootstrapTailRemovesRootLayout(t *testing.T) {
	up := buildUpstreamWithMarket(t, 1) // 新布局上游（.mooth/layout + .mooth/.gitignore）
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		"internal/a.go": "package internal\n",
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Yes: true, Out: &report}); err != nil {
		t.Fatalf("自举不应报错: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LegacyLayoutFile)); !os.IsNotExist(err) {
		t.Fatalf("自举收尾应删除根 .mooth-layout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LayoutFile)); err != nil {
		t.Fatalf(".mooth/layout 应随自举送达: %v", err)
	}
	if out := report.String(); !strings.Contains(out, "已迁移到 .mooth/：layout") {
		t.Fatalf("成功收尾应提示已迁移项:\n%s", out)
	}
	if _, found, err := ReadOrigin(repo); err != nil || !found {
		t.Fatalf("自举应立基线: found=%v err=%v", found, err)
	}
}

// TestUpgradeKeepsRootLayoutWhenUpstreamLegacy 目标仍是旧布局时不删根标记：
// 旧布局用户仓升到同样是旧布局的上游（没有 .mooth/layout 可收）——收尾
// 须先确认新布局标记在场才删，否则仓库两处均无布局标记，版本对拍退化为
// 「缺失」警告放行；引擎归属文件照常迁移。
func TestUpgradeKeepsRootLayoutWhenUpstreamLegacy(t *testing.T) {
	up := buildUpstream(t, 1)
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{"internal/a.go": "package internal // v2\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	legacyEngines := "[kafka]\nmodules = [\"billing\"]\n"
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout":       "TEMPLATE_LAYOUT_V6",
		".mooth-engines.toml": legacyEngines,
		"internal/a.go":       "package internal\n",
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LegacyLayoutFile)); err != nil {
		t.Fatalf("目标仍是旧布局时根 .mooth-layout 应保留: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LayoutFile)); !os.IsNotExist(err) {
		t.Fatalf("旧布局上游不应带来 .mooth/layout: %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "已迁移到 .mooth/：engines.toml") {
		t.Fatalf("引擎归属文件应照常迁移并提示:\n%s", out)
	}
	if strings.Contains(out, "、layout") {
		t.Fatalf("未收到新布局标记不得提示 layout 迁移项:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.LegacyOriginFile)); !os.IsNotExist(err) {
		t.Fatalf("根 .mooth-origin 应照常随装自记录写者迁走: %v", err)
	}
}

// TestUpgradeWriteOriginFailureStillReports 写装自记录失败（记录文件只读）
// 时报告已先于写记录打印：统计与冲突清单已在终端，失败路径同样提示备份
// 目录位置；升级写盘照常完成（只差基线记录）。
func TestUpgradeWriteOriginFailureStillReports(t *testing.T) {
	up, head1 := buildUpstreamWithGuide(t)
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     fiveLineDoc("local"),
		"internal/a.go":     "package internal\n",
	})
	// 新落点预置同基线并设为只读：升级读它作基线（双读取新），收尾写装自
	// 记录时写失败（记录文件只读；旧落点 .mooth-origin 随夹具仍在，不拦写）
	if err := os.MkdirAll(filepath.Join(repo, moothpaths.Dir), 0o755); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(repo, moothpaths.OriginFile)
	if err := os.WriteFile(record, []byte(fmt.Sprintf("TEMPLATE_REF %s %s", head1, "v0.1.0")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(record, 0o400); err != nil {
		t.Fatal(err)
	}

	var report strings.Builder
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report})
	if err == nil || !strings.Contains(err.Error(), "写基线记录失败") {
		t.Fatalf("写装自记录失败应报错, 实得: %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "== 模板升级报告 ==") {
		t.Fatalf("报告应先于写基线记录打印（失败路径也能看到统计）:\n%s", out)
	}
	if !strings.Contains(out, "升级前的文件备份在") {
		t.Fatalf("失败路径应提示备份目录位置:\n%s", out)
	}
	logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
	if len(logs) != 1 {
		t.Fatalf("落盘报告应先于写基线记录生成（失败路径留痕）: %v", logs)
	}
	if got := readTree(t, repo)["docs/guide.md"]; got != fiveLineDoc("local") {
		t.Fatalf("默认跳过的判脏文件应保持本地版, 实得 %q", got)
	}
}

// gitignoreBase 追加友好测试共用的 .gitignore 基线内容（v0.1.0，两行）。
const gitignoreBase = "bin/\n*.log\n"

// buildUpstreamWithGitignore 两代上游：v0.1.0 基线带 .gitignore（gitignoreBase）
// 与 CLAUDE.md；v0.2.0 把 .gitignore 改成 gen2Gitignore、internal/a.go 改版。
// gen2 的 .gitignore 形态由调用方给：中段插入一行，与本地尾部追加合净；改
// 第一行则与本地改同一行冲突（行级三方合并对双边同点追加判冲突，干净合并
// 取「上游中段插入对本地尾部追加」的形态）。
func buildUpstreamWithGitignore(t *testing.T, gen2Gitignore string) (up, head1 string) {
	t.Helper()
	up = t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    gitignoreBase,
		"CLAUDE.md":     "# 模板说明\n",
		"go.mod":        "module server-api\n\ngo 1.27\n",
		"internal/a.go": "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		".gitignore":    gen2Gitignore,
		"internal/a.go": "package internal // v2\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// localCLAUDEmd 项目权威测试共用的使用者版 CLAUDE.md（上游未改它）。
const localCLAUDEmd = "# 项目说明（本地版）\n"

// TestAutoMergeGitignoreClean 追加友好文件（.gitignore）双边修改的自动三方
// 合并：本地在尾部追加、上游在中段插入 → 合净落盘（ActMerged），文件同时
// 含两边内容；备份先于合并——备份树里的 .gitignore 是合并前的本地内容；
// 报告列出自动合并段、合净的不再计判脏；项目权威的 CLAUDE.md 本地改动不进
// 「本地改动保留」（applyOwnership 已接线）、文件保持本地版。
func TestAutoMergeGitignoreClean(t *testing.T) {
	up, head1 := buildUpstreamWithGitignore(t, "bin/\ndist/\n*.log\n")
	localGitignore := gitignoreBase + "local-appended\n"
	mergedGitignore := "bin/\ndist/\n*.log\nlocal-appended\n"

	// 成功链：合净落盘，两边内容都在
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	tree := readTree(t, repo)
	if got := tree[".gitignore"]; got != mergedGitignore {
		t.Fatalf("合净结果应同时含上游插入与本地追加, 实得:\n%s", got)
	}
	if !strings.Contains(out, "追加友好文件（.gitignore）自动三方合并：") || !strings.Contains(out, "\n  .gitignore（自动合并干净）\n") {
		t.Fatalf("报告应列出自动合并干净的追加友好文件:\n%s", out)
	}
	if !strings.Contains(out, "/ 判脏 0 /") {
		t.Fatalf("合净的追加友好文件不应再计判脏:\n%s", out)
	}
	// 所有权接线：CLAUDE.md 是项目权威——本地改动保留单列里没有它，
	// 文件保持本地版
	if strings.Contains(out, "本地改动保留") || strings.Contains(out, "\n  CLAUDE.md\n") {
		t.Fatalf("项目权威的 CLAUDE.md 不应进「本地改动保留」:\n%s", out)
	}
	if got := tree["CLAUDE.md"]; got != localCLAUDEmd {
		t.Fatalf("项目权威文件应保持本地版, 实得 %q", got)
	}
	if got := tree["internal/a.go"]; got != "package internal // v2\n" {
		t.Fatalf("平台文件应照常接收, 实得 %q", got)
	}

	// 失败链：编译自检失败恢复后，备份树里的 .gitignore 是合并前的本地
	// 内容（备份先于自动合并），本地文件也回到合并前
	repo = buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: io.Discard, Verify: func() error {
		return fmt.Errorf("编译失败（模拟）")
	}}); err == nil {
		t.Fatal("编译自检失败应报错")
	}
	backup := readTree(t, filepath.Join(repo, backupDirName))
	if got := backup[backupTreeDir+"/.gitignore"]; got != localGitignore {
		t.Fatalf("备份里的 .gitignore 应是合并前本地内容, 实得:\n%s", got)
	}
	if got := readTree(t, repo)[".gitignore"]; got != localGitignore {
		t.Fatalf("恢复后 .gitignore 应回到合并前本地内容, 实得:\n%s", got)
	}
}

// TestAutoMergeGitignoreConflict 追加友好文件双边改到同一行：自动合并不了，
// 保持 ActDirty 交判脏出路——默认执行模式翻为保留（本地文件逐字节原样），
// 报告列出冲突段、文件仍在判脏清单里；--force 下判脏的 .gitignore 照旧
// 覆盖为上游版，而项目权威的 CLAUDE.md 仍保留本地（所有权裁决先于出路，
// 覆盖翻不到它）。
func TestAutoMergeGitignoreConflict(t *testing.T) {
	up, head1 := buildUpstreamWithGitignore(t, "bin-upstream/\n*.log\n")
	localGitignore := "bin-local/\n*.log\n"

	// 默认执行模式：冲突未合净 → 保留本地
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	if got := readTree(t, repo)[".gitignore"]; got != localGitignore {
		t.Fatalf("冲突未合净应保留本地版, 实得:\n%s", got)
	}
	if !strings.Contains(out, "\n  .gitignore（双边改到同一处，按判脏出路处理）\n") {
		t.Fatalf("报告应列出冲突的追加友好文件:\n%s", out)
	}
	// 仍按判脏计（冲突的留在判脏清单里，出路照旧给全）
	if !strings.Contains(out, "/ 判脏 1 /") || !strings.Contains(out, "\n  .gitignore\n") {
		t.Fatalf("冲突的追加友好文件应留在判脏清单:\n%s", out)
	}

	// --force：判脏的 .gitignore 照旧覆盖为上游版；项目权威的 CLAUDE.md
	// 仍保留本地版
	repo = buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Force: true, Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if got := tree[".gitignore"]; got != "bin-upstream/\n*.log\n" {
		t.Fatalf("--force 判脏的追加友好文件应覆盖为上游版, 实得:\n%s", got)
	}
	if got := tree["CLAUDE.md"]; got != localCLAUDEmd {
		t.Fatalf("--force 不应覆盖项目权威文件, 实得 %q", got)
	}

	// --merge：冲突标记留文件里交人工处理。自动合并先行试过一次（冲突标记
	// 已从备份树拷回本地版），mergeDecisions 在干净本地版上重做合并——标记
	// 只有一层，不是叠在旧标记上的两层
	repo = buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	report.Reset()
	err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Merge: true, Out: &report})
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("追加友好文件合并冲突应以冲突结束, 实得 %v", err)
	}
	if got := readTree(t, repo)[".gitignore"]; !strings.Contains(got, "<<<<<<<") || strings.Count(got, "<<<<<<<") != 1 {
		t.Fatalf("--merge 冲突标记应恰有一层, 实得:\n%s", got)
	}
	out = report.String()
	if !strings.Contains(out, "\n  .gitignore（冲突标记已留在文件里，解决后再提交）\n") {
		t.Fatalf("--merge 的冲突清单应列出该文件:\n%s", out)
	}
}

// TestAutoMergeNoBaseKeepsLocal 首跑对拍的追加友好文件：本地与上游都有
// .gitignore 且内容不同（Q6 差异接收）→ 不整文件覆盖本地，保留本地版并
// 在报告提示无基线可比、手工对照上游同名文件；其余共有差异照常接收对齐。
func TestAutoMergeNoBaseKeepsLocal(t *testing.T) {
	up, _ := buildUpstreamWithGitignore(t, "bin/\ndist/\n*.log\n")
	localGitignore := gitignoreBase + "local-appended\n"
	repo := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    localGitignore,
		"internal/a.go": "package internal\n",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Yes: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	if got := readTree(t, repo)[".gitignore"]; got != localGitignore {
		t.Fatalf("首跑对拍不应整文件覆盖本地 .gitignore, 实得:\n%s", got)
	}
	if !strings.Contains(out, "\n  .gitignore（上游有变化，无基线可比，保留本地版——请手工对照上游同名文件）\n") {
		t.Fatalf("报告应提示无基线可比、保留本地版:\n%s", out)
	}
	if !strings.Contains(out, "接收 1 / 删除 0 / 判脏 0 / 跳过 1 / 保留 1") {
		t.Fatalf("保留本地的 .gitignore 不计接收、计入保留（跳过 1 是项目权威的 CLAUDE.md，本地没有不复活）:\n%s", out)
	}
	if got := readTree(t, repo)["internal/a.go"]; got != "package internal // v2\n" {
		t.Fatalf("首跑对拍的其它差异应照常接收, 实得 %q", got)
	}
}

// TestGateCountsFollowOwnership 闸行与确认闸按所有权口径计数：追加友好文件
// （.gitignore）随后走自动三方合并（首跑恒保留本地版），不进判脏闸行的
// 清单与计数、也不进首跑确认闸的「将接收」清单与计数——终端闸行与报告
// 判脏数是同一本账，确认闸不再预告一个实际会被保留的「接收」。
func TestGateCountsFollowOwnership(t *testing.T) {
	// 上游：gen1 基线带 .gitignore 与 docs/guide.md；gen2 改 .gitignore
	//（与本地尾部追加可合净的中段插入）与 docs/guide.md 第 4 行（双边同点）
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    gitignoreBase,
		"docs/guide.md": fiveLineDoc("base"),
		"CLAUDE.md":     "# 模板说明\n",
		"go.mod":        "module server-api\n\ngo 1.27\n",
		"internal/a.go": "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		".gitignore":    "bin/\ndist/\n*.log\n",
		"docs/guide.md": fiveLineDoc("upstream"),
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	// 预演：判脏实为两件（.gitignore 与 docs/guide.md），闸行只列平台权威
	// 的 docs/guide.md——.gitignore 由自动合并段收走（试算合净）
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    gitignoreBase + "local-appended\n",
		"docs/guide.md": fiveLineDoc("local"),
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	if !strings.Contains(out, "⚠️ 判脏 1 文件") || !strings.Contains(out, "\n  docs/guide.md\n") {
		t.Fatalf("判脏闸行应只列平台权威的 docs/guide.md:\n%s", out)
	}
	if strings.Count(out, "\n  .gitignore\n") != 0 {
		t.Fatalf("追加友好文件不得进判脏闸行清单:\n%s", out)
	}
	if !strings.Contains(out, "追加友好文件（.gitignore）自动三方合并：") {
		t.Fatalf("自动合并段应照常列出试算结果:\n%s", out)
	}

	// 首跑确认闸（无 --yes）：追加友好的共有差异不进「将接收」，单独列明
	// 保留去向；接收计数只数真接收——internal/a.go 的共有差异（CLAUDE.md
	// 是项目权威且本地没有，所有权裁决跳过不复活，不占接收数）
	up2, _ := buildUpstreamWithGitignore(t, "bin/\ndist/\n*.log\n")
	repo2 := buildUser(t, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    gitignoreBase + "local-appended\n",
		"internal/a.go": "package internal\n",
	})
	var confirm strings.Builder
	if err := Upgrade(repo2, Options{Source: up2, Out: &confirm}); err != nil {
		t.Fatal(err)
	}
	cout := confirm.String()
	if !strings.Contains(cout, "首跑对拍：接收 1 个与上游不同的文件") {
		t.Fatalf("确认闸接收计数应只数真接收:\n%s", cout)
	}
	if strings.Contains(cout, "将接收: .gitignore") {
		t.Fatalf("追加友好文件不得进「将接收」清单:\n%s", cout)
	}
	if !strings.Contains(cout, "追加友好保留: .gitignore（本地版保留") {
		t.Fatalf("确认闸应单独列明追加友好保留:\n%s", cout)
	}
}

// TestAutoMergeDryRunWritesNothing 预演形态的追加友好自动合并：merge-file
// -p 试算、零写盘——.gitignore 逐字节原样、git status 干净；报告段照常
// 列出试算结果，判脏数与执行形态同口径（合净的不计判脏）。
func TestAutoMergeDryRunWritesNothing(t *testing.T) {
	up, head1 := buildUpstreamWithGitignore(t, "bin/\ndist/\n*.log\n")
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth-layout": "TEMPLATE_LAYOUT_V6",
		".gitignore":    gitignoreBase + "local-appended\n",
		"CLAUDE.md":     localCLAUDEmd,
		"internal/a.go": "package internal\n",
	})
	before := worktreeFiles(t, repo)

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	out := report.String()
	after := worktreeFiles(t, repo)
	for p, want := range before {
		if got := after[p]; got != want {
			t.Fatalf("预演不得改写文件 %s:\nwant:\n%sgot:\n%s", p, want, got)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Fatalf("预演不应新增文件, 多出 %s", p)
		}
	}
	if status, err := runGit(repo, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		t.Fatalf("预演后 git status 应干净: out=%q err=%v", status, err)
	}
	if !strings.Contains(out, "追加友好文件（.gitignore）自动三方合并：") || !strings.Contains(out, "\n  .gitignore（自动合并干净）\n") {
		t.Fatalf("预演报告应列出试算出的自动合并:\n%s", out)
	}
	if !strings.Contains(out, "/ 判脏 0 /") {
		t.Fatalf("预演的判脏数应与执行形态同口径:\n%s", out)
	}
}

// TestProjectOwnedStaleCopyOnlyAfterSuccess 项目权威且上游本版也改过的文件
// （stale）：预演零写盘——不落副本目录，报告指向上游 ref 的同名文件；真
// 升级后副本落在 .mooth/upgrade/upstream/<ts>/（内容等于上游版），报告
// 点名副本路径；本地文件保持本地版（所有权裁决不被对照副本越过）。
func TestProjectOwnedStaleCopyOnlyAfterSuccess(t *testing.T) {
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"go.mod":            "module server-api\n\ngo 1.27\n",
		"CLAUDE.md":         "# 模板说明 v1\n",
		"internal/a.go":     "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"CLAUDE.md":     "# 模板说明 v2\n",
		"internal/a.go": "package internal // v2\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	upstreamClaude := "# 模板说明 v2\n"
	localClaude := "# 项目说明（本地版）\n"
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"CLAUDE.md":         localClaude,
		"internal/a.go":     "package internal\n",
	})
	upstreamCopyRoot := filepath.Join(repo, moothpaths.UpstreamDir)

	// 预演：零写盘——不建上游副本目录，报告指向上游同名文件
	var preview strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &preview}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upstreamCopyRoot); !os.IsNotExist(err) {
		t.Fatalf("预演不得创建上游副本目录: %v", err)
	}
	out := preview.String()
	if !strings.Contains(out, "项目权威文件（上游有更新，未接收）：") ||
		!strings.Contains(out, "  CLAUDE.md（+1 −1）→ 上游 v0.2.0 的同名文件") {
		t.Fatalf("预演报告应指向上游同名文件:\n%s", out)
	}
	if got := readTree(t, repo)["CLAUDE.md"]; got != localClaude {
		t.Fatalf("预演不得改写本地 CLAUDE.md, 实得 %q", got)
	}

	// 真升级：副本落 .mooth/upgrade/upstream/<ts>/，报告点名副本路径
	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(upstreamCopyRoot)
	if err != nil {
		t.Fatalf("升级后应有上游副本目录: %v", err)
	}
	var tsDir string
	for _, e := range entries {
		if e.IsDir() {
			tsDir = e.Name()
			break
		}
	}
	if tsDir == "" {
		t.Fatalf("上游副本目录下应有按时间戳的副本目录: %v", entries)
	}
	copied, err := os.ReadFile(filepath.Join(upstreamCopyRoot, tsDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("副本应保留相对路径: %v", err)
	}
	if string(copied) != upstreamClaude {
		t.Fatalf("副本内容应等于上游版, 实得 %q", copied)
	}
	if got := readTree(t, repo)["CLAUDE.md"]; got != localClaude {
		t.Fatalf("升级后本地 CLAUDE.md 应保持本地版, 实得 %q", got)
	}
	wantCopyLine := "  CLAUDE.md（+1 −1）→ 副本 " + filepath.Join(upstreamCopyRoot, tsDir, "CLAUDE.md")
	if !strings.Contains(report.String(), wantCopyLine) {
		t.Fatalf("执行报告应点名副本路径:\n%s", report.String())
	}
}

// TestForceDoesNotTouchProjectOwned --force 语义收窄：判脏覆盖只对平台权威
// 文件生效；项目权威文件（CLAUDE.md/README.md/CHANGELOG.md/.claude/rules/
// project/）即使本地与上游都改过也不被覆盖，平台权威的 Makefile 照旧覆盖。
func TestForceDoesNotTouchProjectOwned(t *testing.T) {
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":              "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":          dotMoothGitignore,
		"go.mod":                     "module server-api\n\ngo 1.27\n",
		"CLAUDE.md":                  "# 模板说明 v1\n",
		"README.md":                  "# 模板 README v1\n",
		"CHANGELOG.md":               "# 变更记录\n\n## v0.1.0（2026-12-01）\n- 初始版本\n",
		".claude/rules/project/x.md": "project rule v1\n",
		"Makefile":                   "build v1\n",
		"internal/a.go":              "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 := gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"CLAUDE.md":                  "# 模板说明 v2\n",
		"README.md":                  "# 模板 README v2\n",
		"CHANGELOG.md":               "# 变更记录\n\n## 未发布\n- 新功能\n\n## v0.1.0（2026-12-01）\n- 初始版本\n",
		".claude/rules/project/x.md": "project rule v2\n",
		"Makefile":                   "build v2\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")

	local := map[string]string{
		"CLAUDE.md":                  "# 项目说明（本地版）\n",
		"README.md":                  "# 项目 README（本地版）\n",
		"CHANGELOG.md":               "# 变更记录（本项目）\n\n## v0.1.0（2026-12-01）\n- 本项目起步\n",
		".claude/rules/project/x.md": "项目自己的规则\n",
		"Makefile":                   "build local\n",
	}
	repo := buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":              "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore":          dotMoothGitignore,
		"CLAUDE.md":                  local["CLAUDE.md"],
		"README.md":                  local["README.md"],
		"CHANGELOG.md":               local["CHANGELOG.md"],
		".claude/rules/project/x.md": local[".claude/rules/project/x.md"],
		"Makefile":                   local["Makefile"],
		"internal/a.go":              "package internal\n",
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Force: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	for _, p := range []string{"CLAUDE.md", "README.md", "CHANGELOG.md", ".claude/rules/project/x.md"} {
		if tree[p] != local[p] {
			t.Fatalf("--force 不应覆盖项目权威文件 %s:\n本地版:\n%s\n实得:\n%s", p, local[p], tree[p])
		}
	}
	if tree["Makefile"] != "build v2\n" {
		t.Fatalf("--force 应覆盖平台权威的判脏文件 Makefile, 实得 %q", tree["Makefile"])
	}
}

// TestBootstrapKeepsProjectOwned 首跑对拍保留项目权威文件：--yes 执行后
// 本地的 CLAUDE.md 与 CHANGELOG.md 原样保留；自举没有基线、不产 stale——
// 报告无「项目权威文件（上游有更新）」段，也不落上游副本目录。
func TestBootstrapKeepsProjectOwned(t *testing.T) {
	up := t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"go.mod":            "module server-api\n\ngo 1.27\n",
		"CLAUDE.md":         "# 模板说明\n",
		"CHANGELOG.md":      "# 变更记录\n\n## v0.1.0（2026-12-01）\n- 初始版本\n",
		"internal/a.go":     "package internal\n",
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")

	localClaude := "# 项目说明（本地版）\n"
	localChangelog := "# 变更记录（本项目）\n\n## v0.1.0（2026-12-01）\n- 本项目起步\n"
	repo := buildUser(t, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"CLAUDE.md":         localClaude,
		"CHANGELOG.md":      localChangelog,
		"internal/a.go":     "package internal\n",
	})

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Yes: true, Out: &report}); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, repo)
	if tree["CLAUDE.md"] != localClaude {
		t.Fatalf("首跑对拍不应覆盖本地 CLAUDE.md, 实得 %q", tree["CLAUDE.md"])
	}
	if tree["CHANGELOG.md"] != localChangelog {
		t.Fatalf("首跑对拍不应覆盖本地 CHANGELOG.md, 实得 %q", tree["CHANGELOG.md"])
	}
	if strings.Contains(report.String(), "项目权威文件（上游有更新") {
		t.Fatalf("自举没有基线，不应有 stale 段:\n%s", report.String())
	}
	if _, err := os.Stat(filepath.Join(repo, moothpaths.UpstreamDir)); !os.IsNotExist(err) {
		t.Fatalf("自举无 stale 不应建上游副本目录: %v", err)
	}
}
