package marketmod

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const fixtureFeature = "func RegisterAdminRoleCheck"

// buildFixturePair 双仓 fixture：upstream 两提交（c1 基线四文件；c2 新增
// docs/x.md + 改 main.go），market 镜像 c1 + 市场自有三件（.mooth-market /
// modules/rbac / .mooth-module 锚声明）。requires 传空串则不带锚声明。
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
		files["modules/rbac/.mooth-module"] = fmt.Sprintf("name = \"rbac\"\nrequires = [\n    %q,\n]\n", requires)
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

	// 无 .mooth-module 的模块（account）跳过不报错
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
