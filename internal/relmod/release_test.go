package relmod

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/synthmarket"
)

// ---- 夹具助手（全程零联网：Verify / Freshness 一律注入替身） ----

const todayStub = "2026-06-01"

func okVerify(root string) error           { return nil }
func okFreshness(root string) (int, error) { return 0, nil }

// gitOut 夹具仓内执行 git 只读命令。
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// writeFile 夹具仓内写文件（建目录）。
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// buildMarket 合成市场仓基态：Build + 市场元数据与锚文件（提交）。
// 返回仓根。锚文件对拍 rbac 声明的 requires——缺了锚自检必红。
func buildMarket(t *testing.T) string {
	t.Helper()
	root, err := synthmarket.Build(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(gitOut(t, root, "rev-parse", "HEAD"))
	// 仓级身份：Release 的提交走 marketmod.CommitPaths（不带 -c 身份），
	// 免全局 git 配置在仓级写死。
	gitOut(t, root, "config", "user.name", "mooth-relmod-test")
	gitOut(t, root, "config", "user.email", "relmod@mooth.invalid")
	writeFile(t, root, ".mooth-market.toml", fmt.Sprintf(
		"upstream = \"https://example.invalid/market.git\"\nbaseline = \"%s\"\noverlay = [\"modules/\"]\n", sha))
	writeFile(t, root, "internal/registry/registry.go",
		"package registry\n\nfunc RegisterAdminRoleCheck() {}\n\nfunc RegisterAdminLoginGate() {}\n")
	writeFile(t, root, "internal/config/project.go",
		"package config\n\ntype Project struct {\n\tExtras map[string]interface{}\n}\n")
	if err := synthmarket.Commit(root, "市场元数据与锚点"); err != nil {
		t.Fatal(err)
	}
	return root
}

// rbacV2Extra 0.2.0 基础上再加一个字段（非破坏性新增——对拍产出非破坏清单）。
const rbacV2Extra = `package model

type Thing struct {
	ID     int64
	Name   string
	Remark string
	Extra  string
}
`

// bumpReady rbac 具备发布形态：0.2.0 之后有一笔子树变更提交（模型加字段）
// 且变更记录带一条未发布条目。目标 = --bump minor → 0.3.0。
func bumpReady(t *testing.T) string {
	t.Helper()
	root := buildMarket(t)
	writeFile(t, root, "modules/rbac/internal/model/thing.go", rbacV2Extra)
	writeFile(t, root, "modules/rbac/CHANGELOG.md",
		"# 变更记录\n\n"+synthmarket.Changelog("", "", []string{"模型 Thing 新增 Extra 字段"})+
			synthmarket.Changelog("0.2.0", "2026-01-02", nil)+
			synthmarket.Changelog("0.1.0", "2026-01-01", nil))
	if err := synthmarket.Commit(root, "rbac: 新增 Extra 字段"); err != nil {
		t.Fatal(err)
	}
	return root
}

// breakingRepo 破坏性变更形态：最新正式版 1.0.0（轻量 tag 指向 0.2.0 提交），
// 之后删除模型字段（破坏）+ 未发布条目（无「破坏性变更」小节）。
func breakingRepo(t *testing.T) string {
	t.Helper()
	root := buildMarket(t)
	gitOut(t, root, "tag", "rbac/v1.0.0")
	writeFile(t, root, "modules/rbac/internal/model/thing.go", synthmarket.ModelV1)
	writeFile(t, root, "modules/rbac/.mooth-module.toml", synthmarket.Declaration("rbac", "1.0.0"))
	writeFile(t, root, "modules/rbac/CHANGELOG.md",
		"# 变更记录\n\n"+synthmarket.Changelog("", "", []string{"模型 Thing 删除 Remark 字段"})+
			synthmarket.Changelog("1.0.0", "2026-01-03", nil)+
			synthmarket.Changelog("0.2.0", "2026-01-02", nil)+
			synthmarket.Changelog("0.1.0", "2026-01-01", nil))
	if err := synthmarket.Commit(root, "rbac: 删除 Remark 字段"); err != nil {
		t.Fatal(err)
	}
	return root
}

// firstRepo 首个版本形态：notify 删掉唯一 tag 与声明 version、补未发布条目
// 与子树变更——无任何已发布版本。
func firstRepo(t *testing.T) string {
	t.Helper()
	root := buildMarket(t)
	gitOut(t, root, "tag", "-d", "notify/v0.1.0")
	writeFile(t, root, "modules/notify/.mooth-module.toml", synthmarket.Declaration("notify", ""))
	writeFile(t, root, "modules/notify/service.go", "package notify\n\nfunc Ping() string { return \"pong\" }\n")
	writeFile(t, root, "modules/notify/CHANGELOG.md",
		"# 变更记录\n\n"+synthmarket.Changelog("", "", []string{"notify 首个可用版本"})+
			synthmarket.Changelog("0.1.0", "2026-01-01", nil))
	if err := synthmarket.Commit(root, "notify: 首个版本就绪"); err != nil {
		t.Fatal(err)
	}
	return root
}

func opts(root, name string, mutate func(*Options)) Options {
	o := Options{
		MarketRoot: root,
		Name:       name,
		Verify:     okVerify,
		Freshness:  okFreshness,
		Today:      func() string { return todayStub },
	}
	if mutate != nil {
		mutate(&o)
	}
	return o
}

// ---- Step 1 九个测试 ----

func TestPrepareFirstRelease(t *testing.T) {
	root := firstRepo(t)
	plan, err := Prepare(opts(root, "notify", func(o *Options) { o.Version = "0.1.0" }))
	if err != nil {
		t.Fatalf("首个版本 Prepare 失败: %v", err)
	}
	if plan.Version != "0.1.0" || plan.Prev != "" {
		t.Fatalf("计划版本错: Version=%q Prev=%q", plan.Version, plan.Prev)
	}
	if plan.ChangelogItems != 1 {
		t.Fatalf("未发布条目数错: %d", plan.ChangelogItems)
	}
}

func TestPrepareBump(t *testing.T) {
	root := bumpReady(t)
	plan, err := Prepare(opts(root, "rbac", func(o *Options) { o.Bump = "minor" }))
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if plan.Prev != "0.2.0" || plan.Version != "0.3.0" {
		t.Fatalf("版本推导错: Prev=%q Version=%q", plan.Prev, plan.Version)
	}
	if plan.Commits != 1 {
		t.Fatalf("提交数错: %d（期望 1）", plan.Commits)
	}
	if plan.ChangelogItems != 1 {
		t.Fatalf("未发布条目数错: %d（期望 1）", plan.ChangelogItems)
	}
	if len(plan.NonBreaking) == 0 || len(plan.Breaking) != 0 {
		t.Fatalf("对拍清单错: breaking=%v nonBreaking=%v", plan.Breaking, plan.NonBreaking)
	}
	if plan.Baseline == "" {
		t.Fatal("基线为空")
	}
}

func TestPrepareRejections(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T) Options
		want    string // 报错须含的关键词
		wantErr error  // 或须 errors.Is 的哨兵
	}{
		{
			name: "模块不在索引",
			setup: func(t *testing.T) Options {
				return opts(bumpReady(t), "ghost", func(o *Options) { o.Bump = "minor" })
			},
			want: "先进",
		},
		{
			name: "出厂模块",
			setup: func(t *testing.T) Options {
				root := bumpReady(t)
				writeFile(t, root, ".mooth-index.toml",
					"# 市场模块目录索引\n[[module]]\nname = \"rbac\"\ndescription = \"合成\"\necode_segment = \"101000-101999\"\nfactory = true\n"+
						"[[module]]\nname = \"notify\"\ndescription = \"合成\"\necode_segment = \"102000-102999\"\nfactory = false\n")
				if err := synthmarket.Commit(root, "rbac 改出厂"); err != nil {
					t.Fatal(err)
				}
				return opts(root, "rbac", func(o *Options) { o.Bump = "minor" })
			},
			want: "出厂",
		},
		{
			name: "工作树不干净",
			setup: func(t *testing.T) Options {
				root := bumpReady(t)
				writeFile(t, root, "stray.txt", "未跟踪散落物\n")
				return opts(root, "rbac", func(o *Options) { o.Bump = "minor" })
			},
			want: "不干净",
		},
		{
			name: "子树无变更",
			setup: func(t *testing.T) Options {
				return opts(buildMarket(t), "rbac", func(o *Options) { o.Bump = "minor" })
			},
			wantErr: ErrNothingToRelease,
		},
		{
			name: "无未发布条目",
			setup: func(t *testing.T) Options {
				root := buildMarket(t)
				writeFile(t, root, "modules/rbac/service.go", "package rbac\n\nfunc Hello() string { return \"v3\" }\n")
				if err := synthmarket.Commit(root, "rbac: 改 service 未记条目"); err != nil {
					t.Fatal(err)
				}
				return opts(root, "rbac", func(o *Options) { o.Bump = "minor" })
			},
			want: "变更记录",
		},
		{
			name: "声明版本被手改",
			setup: func(t *testing.T) Options {
				root := bumpReady(t)
				writeFile(t, root, "modules/rbac/.mooth-module.toml", synthmarket.Declaration("rbac", "0.9.9"))
				if err := synthmarket.Commit(root, "rbac: 手改声明版本"); err != nil {
					t.Fatal(err)
				}
				return opts(root, "rbac", func(o *Options) { o.Bump = "minor" })
			},
			want: "手改",
		},
		{
			name: "声明有版本但无 tag",
			setup: func(t *testing.T) Options {
				root := bumpReady(t)
				gitOut(t, root, "tag", "-d", "rbac/v0.1.0")
				gitOut(t, root, "tag", "-d", "rbac/v0.2.0")
				return opts(root, "rbac", func(o *Options) { o.Version = "0.3.0" })
			},
			want: "手改",
		},
		{
			name: "bump 用于首个版本",
			setup: func(t *testing.T) Options {
				return opts(firstRepo(t), "notify", func(o *Options) { o.Bump = "patch" })
			},
			want: "首个版本",
		},
		{
			name: "目标不大于已有版本",
			setup: func(t *testing.T) Options {
				return opts(bumpReady(t), "rbac", func(o *Options) { o.Version = "0.2.0" })
			},
			want: "大于",
		},
		{
			name: "破坏性变更配 patch",
			setup: func(t *testing.T) Options {
				return opts(breakingRepo(t), "rbac", func(o *Options) { o.Bump = "patch" })
			},
			want: "破坏性变更",
		},
		{
			name: "破坏性变更配 1.x 的 minor",
			setup: func(t *testing.T) Options {
				return opts(breakingRepo(t), "rbac", func(o *Options) { o.Bump = "minor" })
			},
			want: "major",
		},
		{
			name: "Verify 错误透传",
			setup: func(t *testing.T) Options {
				root := bumpReady(t)
				return opts(root, "rbac", func(o *Options) {
					o.Bump = "minor"
					o.Verify = func(root string) error { return errVerifyBoom }
				})
			},
			wantErr: errVerifyBoom,
		},
		{
			name: "bump 与 version 同给",
			setup: func(t *testing.T) Options {
				return opts(bumpReady(t), "rbac", func(o *Options) { o.Bump = "minor"; o.Version = "0.3.0" })
			},
			want: "互斥",
		},
		{
			name: "bump 与 version 都不给",
			setup: func(t *testing.T) Options {
				return opts(bumpReady(t), "rbac", nil)
			},
			want: "互斥",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.setup(t)
			before := snapshotRepo(t, o.MarketRoot)
			_, err := Prepare(o)
			if err == nil {
				t.Fatalf("期望被拒绝，实际通过")
			}
			// 通用断言：拒绝路径零写盘（仓状态前后一致）
			if after := snapshotRepo(t, o.MarketRoot); before != after {
				t.Fatalf("拒绝路径改变了仓状态\n前:\n%s\n后:\n%s", before, after)
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望哨兵 %v，实际 %v", tc.wantErr, err)
				}
				return
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("报错须含 %q，实际: %v", tc.want, err)
			}
		})
	}
}

var errVerifyBoom = errors.New("验证失败：boom（替身注入）")

func TestPrepareSuggestions(t *testing.T) {
	// 非破坏性新增 + patch → 建议升 minor
	root := bumpReady(t)
	plan, err := Prepare(opts(root, "rbac", func(o *Options) { o.Bump = "patch" }))
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if !containsSub(plan.Suggestions, "minor") {
		t.Fatalf("建议须含 minor 升级提示: %v", plan.Suggestions)
	}

	// 破坏性变更 + 未发布节无「破坏性变更」小节 → 建议补小节
	root = breakingRepo(t)
	plan, err = Prepare(opts(root, "rbac", func(o *Options) { o.Bump = "major" }))
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if !containsSub(plan.Suggestions, "破坏性变更") {
		t.Fatalf("建议须含破坏性变更小节提示: %v", plan.Suggestions)
	}
	if len(plan.Breaking) == 0 {
		t.Fatalf("破坏清单为空")
	}
}

func TestReleaseWritesCommitAndTag(t *testing.T) {
	root := bumpReady(t)
	before := commitCount(t, root)
	var out bytes.Buffer
	o := opts(root, "rbac", func(o *Options) { o.Bump = "minor"; o.Out = &out })
	plan, err := Release(o)
	if err != nil {
		t.Fatalf("Release 失败: %v", err)
	}
	if plan.Version != "0.3.0" {
		t.Fatalf("计划版本错: %q", plan.Version)
	}

	// 声明版本推进
	decl := readFile(t, filepath.Join(root, "modules/rbac/.mooth-module.toml"))
	if !strings.Contains(decl, `version = "0.3.0"`) {
		t.Fatalf("声明版本未推进:\n%s", decl)
	}

	// 变更记录：首节空未发布，其后 0.3.0（注入日期）
	cl := readFile(t, filepath.Join(root, "modules/rbac/CHANGELOG.md"))
	if !strings.Contains(cl, "## 0.3.0（"+todayStub+"）") {
		t.Fatalf("变更记录缺版本节:\n%s", cl)
	}
	if strings.Index(cl, "## 未发布") > strings.Index(cl, "## 0.3.0") {
		t.Fatalf("未发布节须在版本节上方:\n%s", cl)
	}

	// 恰一笔新提交、提交信息为 CommitMessage
	if got := commitCount(t, root); got != before+1 {
		t.Fatalf("新提交数错: %d（期望恰 1 笔）", got-before)
	}
	msg := strings.TrimSpace(gitOut(t, root, "log", "-1", "--format=%s"))
	if msg != CommitMessage("rbac", "0.3.0") {
		t.Fatalf("提交信息错: %q（期望 %q）", msg, CommitMessage("rbac", "0.3.0"))
	}

	// 附注 tag 且 message 等于 TagMessage
	kind := strings.TrimSpace(gitOut(t, root, "cat-file", "-t", "rbac/v0.3.0"))
	if kind != "tag" {
		t.Fatalf("rbac/v0.3.0 非附注 tag: %s", kind)
	}
	tagMsg := strings.TrimSpace(gitOut(t, root, "tag", "-l", "rbac/v0.3.0", "--format=%(contents)"))
	if tagMsg != strings.TrimSpace(TagMessage("rbac", "0.3.0", plan.Baseline)) {
		t.Fatalf("tag message 错: %q（期望 %q）", tagMsg, TagMessage("rbac", "0.3.0", plan.Baseline))
	}

	// 工作树干净
	clean, err := marketClean(root)
	if err != nil {
		t.Fatal(err)
	}
	if !clean {
		t.Fatalf("发布后工作树不干净")
	}
}

func TestReleaseDryRunWritesNothing(t *testing.T) {
	root := bumpReady(t)
	before := snapshotRepo(t, root)
	if _, err := Release(opts(root, "rbac", func(o *Options) { o.Bump = "minor"; o.DryRun = true })); err != nil {
		t.Fatalf("DryRun Release 失败: %v", err)
	}
	after := snapshotRepo(t, root)
	if before != after {
		t.Fatalf("预演改变了仓状态\n前:\n%s\n后:\n%s", before, after)
	}
}

func TestReleaseTagFailureGuidance(t *testing.T) {
	root := bumpReady(t)
	// 注入打 tag 失败：仓级开 tag.gpgSign 并指向不存在的 gpg 程序——
	// 附注 tag 创建时签名失败，而版本发现（tag -l）与提交均不受影响。
	gitOut(t, root, "config", "tag.gpgSign", "true")
	gitOut(t, root, "config", "gpg.program", "/nonexistent-gpg-for-test")
	before := commitCount(t, root)
	_, err := Release(opts(root, "rbac", func(o *Options) { o.Bump = "minor" }))
	if err == nil {
		t.Fatal("期望打 tag 失败报错")
	}
	msg := err.Error()
	for _, want := range []string{"git tag -a", "git reset", "rbac/v0.3.0"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("报错须含 %q，实际: %v", want, err)
		}
	}
	// 新提交短 sha（发布提交 = HEAD）
	sha := strings.TrimSpace(gitOut(t, root, "rev-parse", "--short=7", "HEAD"))
	if !strings.Contains(msg, sha) {
		t.Fatalf("报错须含新提交短 sha %q，实际: %v", sha, err)
	}
	// 不回退：提交保留（+1）、声明版本已推进、工作树干净
	if got := commitCount(t, root); got != before+1 {
		t.Fatalf("tag 失败后提交数错: %d（期望 %d——不回退）", got, before+1)
	}
	decl := readFile(t, filepath.Join(root, "modules/rbac/.mooth-module.toml"))
	if !strings.Contains(decl, `version = "0.3.0"`) {
		t.Fatalf("tag 失败后声明版本不应回退:\n%s", decl)
	}
	clean, err := marketClean(root)
	if err != nil {
		t.Fatal(err)
	}
	if !clean {
		t.Fatalf("tag 失败后工作树须干净（无半恢复残留）")
	}
}

func TestReleaseCommitFailureRestore(t *testing.T) {
	root := bumpReady(t)
	before := snapshotRepo(t, root)
	// 注入提交失败：仓级 commit.gpgSign + 不存在的 gpg 程序（与 tag 注入同构）
	gitOut(t, root, "config", "commit.gpgSign", "true")
	gitOut(t, root, "config", "gpg.program", "/nonexistent-gpg-for-test")
	_, err := Release(opts(root, "rbac", func(o *Options) { o.Bump = "minor" }))
	if err == nil {
		t.Fatal("期望提交失败报错")
	}
	if !strings.Contains(err.Error(), "未发布，已恢复原状") {
		t.Fatalf("报错须含恢复提示，实际: %v", err)
	}
	// 两文件字节等于原文 + 提交数不变 + 无 tag 新增（snapshotRepo 全覆盖）
	if after := snapshotRepo(t, root); before != after {
		t.Fatalf("恢复原状失败，仓状态漂移\n前:\n%s\n后:\n%s", before, after)
	}
	clean, err := marketClean(root)
	if err != nil {
		t.Fatal(err)
	}
	if !clean {
		t.Fatalf("恢复后工作树须干净")
	}
}

func TestReleaseFirstVersion(t *testing.T) {
	root := firstRepo(t)
	before := commitCount(t, root)
	if _, err := Release(opts(root, "notify", func(o *Options) { o.Version = "0.1.0" })); err != nil {
		t.Fatalf("首个版本 Release 失败: %v", err)
	}
	// 声明无 version 行 → 插到 name 行之后
	lines := strings.Split(readFile(t, filepath.Join(root, "modules/notify/.mooth-module.toml")), "\n")
	nameIdx, verIdx := -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "name = "):
			nameIdx = i
		case strings.HasPrefix(l, "version = "):
			verIdx = i
		}
	}
	if nameIdx < 0 || verIdx != nameIdx+1 || lines[verIdx] != `version = "0.1.0"` {
		t.Fatalf("version 行未插到 name 行之后: nameIdx=%d verIdx=%d\n%s", nameIdx, verIdx, strings.Join(lines, "\n"))
	}
	// 变更记录归档：空未发布节在 0.1.0（注入日期）上方
	cl := readFile(t, filepath.Join(root, "modules/notify/CHANGELOG.md"))
	if !strings.Contains(cl, "## 0.1.0（"+todayStub+"）") {
		t.Fatalf("变更记录缺 0.1.0 版本节:\n%s", cl)
	}
	if strings.Index(cl, "## 未发布") > strings.Index(cl, "## 0.1.0") {
		t.Fatalf("未发布节须在版本节上方:\n%s", cl)
	}
	if got := commitCount(t, root); got != before+1 {
		t.Fatalf("新提交数错: %d", got-before)
	}
	kind := strings.TrimSpace(gitOut(t, root, "cat-file", "-t", "notify/v0.1.0"))
	if kind != "tag" {
		t.Fatalf("notify/v0.1.0 非附注 tag: %s", kind)
	}
	clean, err := marketClean(root)
	if err != nil {
		t.Fatal(err)
	}
	if !clean {
		t.Fatalf("发布后工作树不干净")
	}
}

// ---- 小助手 ----

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func containsSub(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func marketClean(root string) (bool, error) {
	return execCmd(root, "status", "--porcelain")
}

// execCmd 跑 git 命令并按输出空否/退出码返回（供 marketClean 判断）。
func execCmd(dir string, args ...string) (bool, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("git %v: %w\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out)) == "", nil
}

func commitCount(t *testing.T, root string) int {
	t.Helper()
	return len(strings.Split(strings.TrimSpace(gitOut(t, root, "rev-list", "HEAD")), "\n"))
}

// snapshotRepo 仓状态指纹：全部跟踪文件内容哈希 + 提交数 + tag 清单。
func snapshotRepo(t *testing.T, root string) string {
	t.Helper()
	var sb strings.Builder
	files := strings.Split(strings.TrimSpace(gitOut(t, root, "ls-files")), "\n")
	for _, f := range files {
		if f == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		sb.WriteString(fmt.Sprintf("%s %d %x\n", f, len(data), shaSum(data)))
	}
	sb.WriteString(fmt.Sprintf("commits=%d\n", commitCount(t, root)))
	sb.WriteString(gitOut(t, root, "tag", "-l"))
	return sb.String()
}

func shaSum(data []byte) uint32 {
	var h uint32 = 2166136261
	for _, b := range data {
		h ^= uint32(b)
		h *= 16777619
	}
	return h
}

// prereleaseRepo 预发布形态：手工打过 rbac/v0.3.0-beta.1 tag、声明 version =
// 0.3.0-beta.1，之后子树又有新变更 + 未发布条目（beta 也是已发布事实）。
func prereleaseRepo(t *testing.T) string {
	t.Helper()
	root := buildMarket(t)
	gitOut(t, root, "tag", "rbac/v0.3.0-beta.1")
	writeFile(t, root, "modules/rbac/.mooth-module.toml", synthmarket.Declaration("rbac", "0.3.0-beta.1"))
	writeFile(t, root, "modules/rbac/internal/model/thing.go", rbacV2Extra)
	writeFile(t, root, "modules/rbac/CHANGELOG.md",
		"# 变更记录\n\n"+synthmarket.Changelog("", "", []string{"模型 Thing 新增 Extra 字段"})+
			synthmarket.Changelog("0.3.0-beta.1", "2026-01-03", nil)+
			synthmarket.Changelog("0.2.0", "2026-01-02", nil)+
			synthmarket.Changelog("0.1.0", "2026-01-01", nil))
	if err := synthmarket.Commit(root, "rbac: 预发布后的正式版准备"); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestPrepareAfterPrerelease 发布过预发布版后不被自锁：声明对拍基准取全部
// tag（含预发布）最大值，--bump 仍以最新正式版为基准推导正式版。
func TestPrepareAfterPrerelease(t *testing.T) {
	root := prereleaseRepo(t)
	plan, err := Prepare(opts(root, "rbac", func(o *Options) { o.Bump = "minor" }))
	if err != nil {
		t.Fatalf("发过预发布版后 --bump 应正常推导: %v", err)
	}
	if plan.Version != "0.3.0" {
		t.Errorf("目标应自 0.2.0 bump minor 推得 0.3.0: %q", plan.Version)
	}
	if plan.Prev != "0.3.0-beta.1" {
		t.Errorf("Prev 应取全部 tag 最大值（含预发布）: %q", plan.Prev)
	}
}

// TestReleaseDryRunShowsWritePreviews 预演把「将写入的三样」摆全：声明行、
// 变更记录改写与将打的 tag 名（零写盘——tag 不创建）。
func TestReleaseDryRunShowsWritePreviews(t *testing.T) {
	root := bumpReady(t)
	var buf bytes.Buffer
	o := opts(root, "rbac", func(x *Options) { x.Bump = "minor" })
	o.DryRun = true
	o.Out = &buf
	if _, err := Release(o); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"写入: modules/rbac/.mooth-module.toml（version → 0.3.0）",
		"写入: modules/rbac/CHANGELOG.md（「未发布」→ 0.3.0）",
		"打 tag: rbac/v0.3.0（预演，未创建）",
		"预演（零写盘）",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("预演输出应含 %q:\n%s", want, out)
		}
	}
}

// TestReleaseDryRunShowsChangelogArchivePreview 预演在「写入: CHANGELOG」行后
// 给出归档节内容预览（目标版本标题 + 未发布条目文本——归档后的实际形态），
// 实发输出不含预览块。
func TestReleaseDryRunShowsChangelogArchivePreview(t *testing.T) {
	root := bumpReady(t)
	var buf bytes.Buffer
	o := opts(root, "rbac", func(x *Options) { x.Bump = "minor" })
	o.DryRun = true
	o.Out = &buf
	if _, err := Release(o); err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"变更记录改写预览",
		"0.3.0（" + todayStub + "）",
		"- 模型 Thing 新增 Extra 字段",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("预演输出应含归档预览 %q:\n%s", want, out)
		}
	}
	// 预览块在「写入: CHANGELOG」行之后（次序契约）
	clLine := strings.Index(out, "写入: modules/rbac/CHANGELOG.md")
	pvLine := strings.Index(out, "变更记录改写预览")
	if clLine < 0 || pvLine < clLine {
		t.Errorf("预览块应紧跟「写入: CHANGELOG」行之后:\n%s", out)
	}

	// 实发输出不含预览块
	root = bumpReady(t)
	var real bytes.Buffer
	o = opts(root, "rbac", func(x *Options) { x.Bump = "minor" })
	o.Out = &real
	if _, err := Release(o); err != nil {
		t.Fatalf("实发失败: %v", err)
	}
	if strings.Contains(real.String(), "变更记录改写预览") {
		t.Errorf("实发输出不应含预览块:\n%s", real.String())
	}
}

// TestPreparePrereleaseBumpGuidance 预发布后 --bump 推出的目标无法超过预发布
// 版时报错两行式：第一行说明事实，第二行给出两条出路（发布正式版 / 指定
// 不低于预发布的版本）——只报「必须大于」维护者会困惑。
func TestPreparePrereleaseBumpGuidance(t *testing.T) {
	root := prereleaseRepo(t) // 已有 rbac/v0.3.0-beta.1，最新正式版 0.2.0
	_, err := Prepare(opts(root, "rbac", func(o *Options) { o.Bump = "patch" }))
	if err == nil {
		t.Fatal("期望被拒绝（0.2.1 无法超过 0.3.0-beta.1）")
	}
	msg := err.Error()
	for _, want := range []string{
		"0.3.0-beta.1",
		"--version 0.3.0",
		"不低于 0.3.0-beta.1",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("报错须含出路文案 %q，实际: %v", want, err)
		}
	}
	if !strings.Contains(msg, "\n") {
		t.Fatalf("报错应为两行式（含换行）: %v", err)
	}
}
