package marketmod

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const fixtureFeature = "func RegisterAdminRoleCheck"

// templateMoothGitignore 模板仓侧 .mooth/.gitignore 白名单内容（平台自留件
// 放行 origin/layout/engines 与 .gitignore 自身）。上游夹具必须带这份真形态
// ——市场侧同名文件是市场自有件（白名单五件放行 index/market），拷贝计划
// 不得触碰它，否则迁移落的市场白名单被模板版覆盖、市场自留件反被忽略。
const templateMoothGitignore = "*\n!/.gitignore\n!/origin\n!/layout\n!/engines.toml\n"

// buildFixturePair 双仓 fixture：upstream 两提交（c1 基线四文件；c2 新增
// docs/x.md + 改 main.go），market 镜像 c1 + 市场自有三件（.mooth-market /
// modules/rbac / 声明标记锚）。requires 传空串则不带锚声明。
// 返回 (market, upstream, sha1, sha2)。
func buildFixturePair(t *testing.T, requires string) (string, string, string, string) {
	t.Helper()

	// upstream 仓
	upstream := t.TempDir()
	execGit(t, upstream, "init", "-q")
	execGit(t, upstream, "config", "user.email", "t@example.com")
	execGit(t, upstream, "config", "user.name", "t")
	writeTree(t, upstream, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth/.gitignore":             templateMoothGitignore,
	})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c1")
	sha1 := strings.TrimSpace(execGit(t, upstream, "rev-parse", "HEAD"))

	writeTree(t, upstream, map[string]string{
		"main.go":   "package main\n\nfunc main() { println() }\n",
		"docs/x.md": "x",
		"go.mod":    "module server-api\n\ngo 1.27\n\n// v2\n",
	})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c2")
	sha2 := strings.TrimSpace(execGit(t, upstream, "rev-parse", "HEAD"))

	// market 仓：镜像 c1 + 市场自有件
	market := t.TempDir()
	execGit(t, market, "init", "-q")
	execGit(t, market, "config", "user.email", "t@example.com")
	execGit(t, market, "config", "user.name", "t")
	files := map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		"modules/rbac/module.go":        "package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth-market.toml":            fmt.Sprintf("upstream = %q\nbaseline = %q\noverlay = [\n    \"modules/rbac\",\n]\n", upstream, sha1),
	}
	if requires != "" {
		files["modules/rbac/.mooth-module.toml"] = fmt.Sprintf("name = \"rbac\"\nrequires = [\n    %q,\n]\n", requires)
	}
	writeTree(t, market, files)
	execGit(t, market, "add", "-A")
	execGit(t, market, "commit", "-q", "-m", "m1")
	return market, upstream, sha1, sha2
}

// writeTree 批量落文件（相对路径 → 内容）。
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// gitIgnoreExit git check-ignore -q 的退出码：0=被忽略、1=未被忽略
// （execGit 遇非零即 Fatal，判定忽略态须自取退出码）。
func gitIgnoreExit(t *testing.T, repo, rel string) int {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "check-ignore", "-q", rel)
	err := cmd.Run()
	var ee *exec.ExitError
	if err == nil {
		return 0
	}
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	t.Fatalf("git check-ignore 执行失败: %v", err)
	return -1
}

// logCount 提交计数。
func logCount(t *testing.T, repo string) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(execGit(t, repo, "rev-list", "--count", "HEAD")))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func syncOpts(market string, buf *strings.Builder) Options {
	return Options{
		MarketRoot: market,
		Verify:     func(string) error { return nil },
		Out:        buf,
	}
}

func TestSyncHappyPath(t *testing.T) {
	market, _, _, sha2 := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	var buf strings.Builder
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}

	// 基线推进：新文件落位、修改文件更新、市场自有件原样
	if data, err := os.ReadFile(filepath.Join(market, "docs/x.md")); err != nil || string(data) != "x" {
		t.Errorf("docs/x.md 应落位: err=%v content=%q", err, string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(market, "main.go")); !strings.Contains(string(data), "println") {
		t.Errorf("main.go 应更新至 c2 版: %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(market, "go.mod")); !strings.Contains(string(data), "// v2") {
		t.Errorf("go.mod（派生类）应拷贝模板仓版: %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(market, "modules/rbac/module.go")); !strings.Contains(string(data), "package rbac") {
		t.Errorf("modules/rbac/module.go 应原样: %q", string(data))
	}

	// pin 推进 + 单提交收齐
	meta, err := LoadMarketMeta(market)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Baseline != sha2 {
		t.Errorf("baseline 应推进至 sha2: %s", meta.Baseline)
	}
	if logCount(t, market) != 2 {
		t.Errorf("应恰一笔新提交: %d", logCount(t, market))
	}
	if subject := strings.TrimSpace(execGit(t, market, "log", "-1", "--format=%s")); subject != "feat(sync): 基线推进至 "+sha2[:7] {
		t.Errorf("提交主题错: %q", subject)
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Errorf("同步后应干净: clean=%v err=%v", clean, err)
	}
}

func TestSyncDryRunZeroWrite(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	var buf strings.Builder
	opts := syncOpts(market, &buf)
	opts.DryRun = true
	if err := Sync(opts); err != nil {
		t.Fatal(err)
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Errorf("dry-run 应零写盘: clean=%v err=%v", clean, err)
	}
	if _, err := os.Stat(filepath.Join(market, "docs/x.md")); err == nil {
		t.Fatal("dry-run 不得落盘新文件")
	}
	if !strings.Contains(buf.String(), "覆盖") || !strings.Contains(buf.String(), "删除") {
		t.Errorf("dry-run 输出应含覆盖/删除字样: %q", buf.String())
	}
	// 派生类（go.mod/go.sum 同样会被覆盖）必须在预演中可见——依赖升版是影响最大的变更
	if !strings.Contains(buf.String(), "go.mod") || !strings.Contains(buf.String(), "派生") {
		t.Errorf("dry-run 输出应含派生清单（含 go.mod）: %q", buf.String())
	}
}

func TestSyncVerifyFailNoCommit(t *testing.T) {
	market, _, sha1, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	opts := syncOpts(market, &strings.Builder{})
	opts.Verify = func(string) error { return fmt.Errorf("注入失败") }
	err := Sync(opts)
	if err == nil {
		t.Fatal("验证失败应返回错误")
	}
	// 恢复处方必须完整：失败 sync 的未跟踪落盘残留，checkout 清不掉
	if !strings.Contains(err.Error(), "git clean -fd") {
		t.Errorf("失败处方应含 git clean -fd: %v", err)
	}
	if logCount(t, market) != 1 {
		t.Errorf("验证失败不得落提交: %d", logCount(t, market))
	}
	// baseline 未推进（meta 重写在验证之后）
	meta, err := LoadMarketMeta(market)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Baseline != sha1 {
		t.Errorf("验证失败 baseline 不得推进: %s", meta.Baseline)
	}
}

func TestSyncDirtyTreeRefused(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	if err := os.WriteFile(filepath.Join(market, "main.go"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Sync(syncOpts(market, &strings.Builder{}))
	if err == nil || !strings.Contains(err.Error(), "不干净") {
		t.Fatalf("脏树应拒绝: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(market, "docs/x.md")); statErr == nil {
		t.Fatal("拒绝形态零写盘（前置先于克隆落盘）")
	}
}

func TestSyncAnchorMissingAborts(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:func NoSuchCapability")
	err := Sync(syncOpts(market, &strings.Builder{}))
	if err == nil || !strings.Contains(err.Error(), "锚") {
		t.Fatalf("锚缺失应中止: %v", err)
	}
	if logCount(t, market) != 1 {
		t.Errorf("锚缺失不得落提交: %d", logCount(t, market))
	}
}

func TestSyncSameBaselineIdempotent(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	var buf strings.Builder
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	if logCount(t, market) != 2 {
		t.Errorf("幂等重跑不得新增提交: %d", logCount(t, market))
	}
	if !strings.Contains(buf.String(), "已是该版本") {
		t.Errorf("幂等出口应提示已是该版本: %q", buf.String())
	}
}

func TestCheckAnchors(t *testing.T) {
	// 锚齐 → 空
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	missing, err := CheckAnchors(market)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Errorf("锚齐应零缺失: %v", missing)
	}

	// 锚缺 → 清单含该项
	market, _, _, _ = buildFixturePair(t, "internal/registry/registry.go:func NoSuchCapability")
	missing, err = CheckAnchors(market)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || !strings.Contains(missing[0], "NoSuchCapability") {
		t.Errorf("锚缺失清单应含该项: %v", missing)
	}

	// 无声明标记的模块（account）跳过不报错
	market, _, _, _ = buildFixturePair(t, "")
	missing, err = CheckAnchors(market)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Errorf("无声明模块应跳过: %v", missing)
	}
}

func TestSyncDeletionPropagation(t *testing.T) {
	market, _, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	// 市场侧多出一个基线命名空间文件（上游没有）——同步应删除并入提交
	if err := os.MkdirAll(filepath.Join(market, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(market, "docs/old.md"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	execGit(t, market, "add", "docs/old.md")
	execGit(t, market, "commit", "-q", "-m", "add stale")
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(market, "docs/old.md")); !os.IsNotExist(err) {
		t.Fatal("上游没有的基线残留应被同步删除")
	}
	files, _ := TrackedFiles(market)
	if slices.Contains(files, "docs/old.md") {
		t.Fatal("删除应入提交（跟踪集移除）")
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Errorf("删除后树应干净: clean=%v err=%v", clean, err)
	}
}

// TestSyncUpstreamDeletedFileUntracked 上游相对基线删除了文件（模板仓清理
// CI 专属配置删除 config.ci.toml 的形态）：删除若只撤盘上不撤索引，验证
// 阶段任何读 git ls-files 的守护测试必然失败、同步链中断——注入同构守卫
// （读跟踪集、命中即报错）证明索引随删除同步撤除：守卫通过、删除入提交、
// 树干净。
func TestSyncUpstreamDeletedFileUntracked(t *testing.T) {
	// upstream：c1 含 config.ci.toml；c2 删除它（连同常规新增/修改）
	upstream := t.TempDir()
	execGit(t, upstream, "init", "-q")
	execGit(t, upstream, "config", "user.email", "t@example.com")
	execGit(t, upstream, "config", "user.name", "t")
	writeTree(t, upstream, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth/.gitignore":             templateMoothGitignore,
		"config.ci.toml":                "ci-only = true\n",
	})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c1")
	sha1 := strings.TrimSpace(execGit(t, upstream, "rev-parse", "HEAD"))

	writeTree(t, upstream, map[string]string{
		"main.go":   "package main\n\nfunc main() { println() }\n",
		"docs/x.md": "x",
		"go.mod":    "module server-api\n\ngo 1.27\n\n// v2\n",
	})
	execGit(t, upstream, "rm", "-q", "config.ci.toml")
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c2")

	// market：镜像 c1（含 config.ci.toml）+ 市场自有件
	market := t.TempDir()
	execGit(t, market, "init", "-q")
	execGit(t, market, "config", "user.email", "t@example.com")
	execGit(t, market, "config", "user.name", "t")
	writeTree(t, market, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		"modules/rbac/module.go":        "package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		"config.ci.toml":                "ci-only = true\n",
		".mooth-market.toml": fmt.Sprintf("upstream = %q\nbaseline = %q\noverlay = [\n    \"modules/rbac\",\n]\n",
			upstream, sha1),
	})
	execGit(t, market, "add", "-A")
	execGit(t, market, "commit", "-q", "-m", "m1")

	// 注入守护形态验证器：读 git ls-files（下游守护测试的真实读法），
	// config.ci.toml 仍在跟踪集即失败
	var buf strings.Builder
	opts := syncOpts(market, &buf)
	opts.Verify = func(root string) error {
		files, err := TrackedFiles(root)
		if err != nil {
			return err
		}
		if slices.Contains(files, "config.ci.toml") {
			return fmt.Errorf("仓库不得跟踪 CI 专属配置: config.ci.toml 仍在 git ls-files")
		}
		return nil
	}
	if err := Sync(opts); err != nil {
		t.Fatalf("上游删除文件的索引跟踪应随删除撤除（注入守卫不得失败）: %v\n输出:\n%s", err, buf.String())
	}

	files, err := TrackedFiles(market)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(files, "config.ci.toml") {
		t.Errorf("config.ci.toml 应已移出跟踪集: %v", files)
	}
	if _, err := os.Stat(filepath.Join(market, "config.ci.toml")); !os.IsNotExist(err) {
		t.Errorf("config.ci.toml 盘上应已删除: %v", err)
	}
	if logCount(t, market) != 2 {
		t.Errorf("应恰一笔新提交: %d", logCount(t, market))
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Errorf("同步后树应干净: clean=%v err=%v", clean, err)
	}
}

func TestSyncMigratesLegacyLayout(t *testing.T) {
	// upstream：模板新布局形态（.mooth/layout 由模板送达），单提交
	upstream := t.TempDir()
	execGit(t, upstream, "init", "-q")
	execGit(t, upstream, "config", "user.email", "t@example.com")
	execGit(t, upstream, "config", "user.name", "t")
	writeTree(t, upstream, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth/layout":                 "TEMPLATE_LAYOUT_V6\n",
		".mooth/.gitignore":             templateMoothGitignore,
	})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c1")
	sha := strings.TrimSpace(execGit(t, upstream, "rev-parse", "HEAD"))

	// market：旧布局三件在仓根（元数据/索引/布局标记），索引入 overlay
	market := t.TempDir()
	execGit(t, market, "init", "-q")
	execGit(t, market, "config", "user.email", "t@example.com")
	execGit(t, market, "config", "user.name", "t")
	writeTree(t, market, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth-market.toml": "# 市场仓基线元数据（mooth sync-market 独占维护）\n" +
			fmt.Sprintf("upstream = %q\nbaseline = %q\noverlay = [\n    \".mooth-index.toml\",  # 市场模块目录索引\n]\n", upstream, sha),
		".mooth-index.toml": "# 市场模块目录索引\n[[module]]\nname = \"rbac\"\ndescription = \"合成\"\necode_segment = \"101000-101999\"\nfactory = false\n",
		".mooth-layout":     "TEMPLATE_LAYOUT_V5\n",
	})
	execGit(t, market, "add", "-A")
	execGit(t, market, "commit", "-q", "-m", "m1")

	var buf strings.Builder
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	// 仓根三旧件消失；.mooth/layout 由 Copies 到位
	for _, p := range []string{".mooth-market.toml", ".mooth-index.toml", ".mooth-layout"} {
		if _, err := os.Stat(filepath.Join(market, p)); !os.IsNotExist(err) {
			t.Errorf("旧布局根件应消失: %s err=%v", p, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(market, ".mooth", "layout")); err != nil || string(data) != "TEMPLATE_LAYOUT_V6\n" {
		t.Errorf(".mooth/layout 应随模板拷贝落位: err=%v content=%q", err, string(data))
	}
	// .mooth-layout 走同步计划的 Deletions（删除报告行可证），迁移函数不碰它
	if !strings.Contains(out, "删除 .mooth-layout") {
		t.Errorf("删除报告应含 .mooth-layout（证明走 Deletions 而非迁移函数）: %q", out)
	}

	// 元数据落新位：overlay 换名+追加、行尾注释与顶部注释保值、baseline 推进
	data, err := os.ReadFile(filepath.Join(market, ".mooth", "market.toml"))
	if err != nil {
		t.Fatal(err)
	}
	metaSrc := string(data)
	if !strings.Contains(metaSrc, `".mooth/index.toml",  # 市场模块目录索引`) {
		t.Errorf("overlay 应换名且行尾注释保值: %q", metaSrc)
	}
	if !strings.Contains(metaSrc, `".mooth/.gitignore"`) {
		t.Errorf("overlay 应追加 .mooth/.gitignore 条目: %q", metaSrc)
	}
	if !strings.Contains(metaSrc, "# 市场仓基线元数据（mooth sync-market 独占维护）") {
		t.Errorf("顶部注释应保值: %q", metaSrc)
	}
	meta, err := LoadMarketMeta(market)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Baseline != sha {
		t.Errorf("baseline 应为 %s: %s", sha, meta.Baseline)
	}
	if !slices.Equal(meta.Overlay, []string{".mooth/index.toml", ".mooth/.gitignore"}) {
		t.Errorf("overlay 应为换名+追加后的清单: %v", meta.Overlay)
	}

	// 索引原样搬入；.mooth/.gitignore 白名单五件精确（模板侧白名单不得覆盖它
	// ——覆盖后市场自留件反被忽略、迁移提交卡死）
	if data, err = os.ReadFile(filepath.Join(market, ".mooth", "index.toml")); err != nil || !strings.Contains(string(data), `name = "rbac"`) {
		t.Errorf("索引应搬入 .mooth/index.toml: err=%v content=%q", err, string(data))
	}
	gitignore, err := os.ReadFile(filepath.Join(market, ".mooth", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "*\n!.gitignore\n!layout\n!index.toml\n!market.toml\n"; string(gitignore) != want {
		t.Errorf(".mooth/.gitignore 应精确五件（市场自有，不被模板版覆盖）: %q", string(gitignore))
	}

	// 市场自留件被跟踪且未被忽略（白名单覆盖缺陷的直接后果即这两件丢失）
	files, listErr := TrackedFiles(market)
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, p := range []string{".mooth/index.toml", ".mooth/market.toml", ".mooth/.gitignore", ".mooth/layout"} {
		if !slices.Contains(files, p) {
			t.Errorf("%s 应入跟踪集: %v", p, files)
		}
		if gitIgnoreExit(t, market, p) == 0 {
			t.Errorf("%s 不得被 git 忽略", p)
		}
	}

	// 迁移收编单提交；树干净；重跑幂等（无重复条目、无新增提交）
	if logCount(t, market) != 2 {
		t.Errorf("应恰一笔新提交: %d", logCount(t, market))
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Fatalf("迁移后树应干净: clean=%v err=%v", clean, err)
	}
	buf.Reset()
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatal(err)
	}
	if logCount(t, market) != 2 {
		t.Errorf("幂等重跑不得新增提交: %d", logCount(t, market))
	}
	if !strings.Contains(buf.String(), "已是该版本") {
		t.Errorf("幂等出口应提示已是该版本: %q", buf.String())
	}
	data, _ = os.ReadFile(filepath.Join(market, ".mooth", "market.toml"))
	if strings.Count(string(data), `".mooth/.gitignore"`) != 1 {
		t.Errorf("幂等重跑不得重复追加条目: %q", string(data))
	}
}

func TestSyncPreservesFileMode(t *testing.T) {
	market, upstream, _, _ := buildFixturePair(t, "internal/registry/registry.go:"+fixtureFeature)
	// 上游第三提交：新增可执行脚本 + 存量文件升可执行位（模式位变更）
	writeTree(t, upstream, map[string]string{"scripts/hook.sh": "#!/bin/sh\necho hi\n"})
	if err := os.Chmod(filepath.Join(upstream, "scripts/hook.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(upstream, "main.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c3")
	if err := Sync(syncOpts(market, &strings.Builder{})); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"scripts/hook.sh", "main.go"} {
		info, err := os.Stat(filepath.Join(market, p))
		if err != nil {
			t.Fatalf("%s 应落位: %v", p, err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Errorf("%s 可执行位应随同步传播: %v", p, info.Mode().Perm())
		}
	}
}

// TestSyncMigrationMovedPathSkipsDeletion 旧索引不在 overlay 清单里的市场仓：
// 迁移把 .mooth-index.toml 搬进 .mooth/ 之后，删除循环对旧落点的 os.Remove
// 必落 NotExist——按已删除处理继续，不得中止整次同步。
func TestSyncMigrationMovedPathSkipsDeletion(t *testing.T) {
	// upstream：模板新布局真形态（.mooth/.gitignore + .mooth/layout），单提交
	upstream := t.TempDir()
	execGit(t, upstream, "init", "-q")
	execGit(t, upstream, "config", "user.email", "t@example.com")
	execGit(t, upstream, "config", "user.name", "t")
	writeTree(t, upstream, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth/layout":                 "TEMPLATE_LAYOUT_V6\n",
		".mooth/.gitignore":             templateMoothGitignore,
	})
	execGit(t, upstream, "add", "-A")
	execGit(t, upstream, "commit", "-q", "-m", "c1")
	sha := strings.TrimSpace(execGit(t, upstream, "rev-parse", "HEAD"))

	// market：旧布局三件在仓根，overlay 未列旧索引（删除候选含已搬运路径）
	market := t.TempDir()
	execGit(t, market, "init", "-q")
	execGit(t, market, "config", "user.email", "t@example.com")
	execGit(t, market, "config", "user.name", "t")
	writeTree(t, market, map[string]string{
		"go.mod":                        "module server-api\n\ngo 1.27\n",
		"main.go":                       "package main\n\nfunc main() {}\n",
		"internal/registry/registry.go": "package registry\n\n" + fixtureFeature + "(f func() {}) {}\n",
		"modules/account/module.go":     "package account\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		"modules/rbac/module.go":        "package rbac\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule\n",
		".mooth-market.toml": "# 市场仓基线元数据（mooth sync-market 独占维护）\n" +
			fmt.Sprintf("upstream = %q\nbaseline = %q\noverlay = [\n    \"modules/rbac\",  # 成品模块树\n]\n", upstream, sha),
		".mooth-index.toml": "# 市场模块目录索引\n[[module]]\nname = \"rbac\"\ndescription = \"合成\"\necode_segment = \"101000-101999\"\nfactory = false\n",
		".mooth-layout":     "TEMPLATE_LAYOUT_V5\n",
	})
	execGit(t, market, "add", "-A")
	execGit(t, market, "commit", "-q", "-m", "m1")

	var buf strings.Builder
	if err := Sync(syncOpts(market, &buf)); err != nil {
		t.Fatalf("迁移搬运的旧落点按已删除处理，同步不得中止: %v\n输出:\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), ".mooth-index.toml 已不存在，跳过") {
		t.Errorf("删除循环应跳过已搬运的旧落点: %q", buf.String())
	}
	if data, err := os.ReadFile(filepath.Join(market, ".mooth", "index.toml")); err != nil || !strings.Contains(string(data), `name = "rbac"`) {
		t.Errorf("索引应已搬入 .mooth/index.toml: err=%v content=%q", err, string(data))
	}
	if logCount(t, market) != 2 {
		t.Errorf("应恰一笔新提交: %d", logCount(t, market))
	}
	if clean, err := IsClean(market); err != nil || !clean {
		t.Errorf("同步后树应干净: clean=%v err=%v", clean, err)
	}
}

// TestSyncCommitPathsDeduped 提交路径清单去重：同一路径只进一次 git add
// （拷贝计划与迁移新落点撞名的形态——如上游跟踪了 .mooth/market.toml——
// 不得让 add 参数出现重复路径）。
func TestSyncCommitPathsDeduped(t *testing.T) {
	if got := uniquePaths([]string{"a.go", ".mooth/market.toml", "a.go", "b.go", ".mooth/market.toml"}); !slices.Equal(got, []string{"a.go", ".mooth/market.toml", "b.go"}) {
		t.Errorf("应保序去重: %v", got)
	}
	if got := uniquePaths(nil); len(got) != 0 {
		t.Errorf("空清单原样: %v", got)
	}
}
