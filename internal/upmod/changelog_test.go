package upmod

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gomooth/mooth/internal/modver"
)

// 各版变更记录文本（合成仓用：二级标题 + 分类小节 + 条目）。
const (
	fxChlogV2 = "## 0.2.0（2026-01-01）\n\n### 变更\n\n- 0.2.0 变更条目\n\n"
	fxChlogV3 = "## 0.3.0（2026-02-01）\n\n### 变更\n\n- 0.3.0 变更条目\n\n"
)

// fxChlogTargetRoot 目标版模块根：仅含一份变更记录文件（releases 的目标版直读位）。
func fxChlogTargetRoot(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	fxWrite(t, dir, modver.ChangelogFile, content)
	return dir
}

// buildChangelogFixture 合成市场仓：模块 rbac 两个 tag（v0.2.0、v0.3.0），
// 各带一份变更记录；返回市场路径。
func buildChangelogFixture(t *testing.T) string {
	t.Helper()
	market := filepath.Join(t.TempDir(), "market")
	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.2.0\"\n")
	fxWrite(t, market, "modules/rbac/"+modver.ChangelogFile, fxChlogV2)
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "v2")
	fxGit(t, market, "tag", "rbac/v0.2.0")
	fxWrite(t, market, "modules/rbac/.mooth-module.toml", "name = \"rbac\"\nversion = \"0.3.0\"\n")
	fxWrite(t, market, "modules/rbac/"+modver.ChangelogFile, fxChlogV3)
	fxCommit(t, market, "v3")
	fxGit(t, market, "tag", "rbac/v0.3.0")
	return market
}

// TestReleasesLocalGit 本地 git 源：via {0.2.0, 0.3.0} → 两版升序，小节与条目原样。
func TestReleasesLocalGit(t *testing.T) {
	market := buildChangelogFixture(t)
	cs := changelogSource{localDir: market}
	rs := cs.releases("rbac", []string{"0.2.0", "0.3.0"}, "0.3.0", fxChlogTargetRoot(t, fxChlogV3))
	if len(rs) != 2 {
		t.Fatalf("应得两版发布节, 实得 %d: %+v", len(rs), rs)
	}
	if rs[0].Version != "0.2.0" || rs[1].Version != "0.3.0" {
		t.Fatalf("应按升序排列: %v, %v", rs[0].Version, rs[1].Version)
	}
	if rs[0].Date != "2026-01-01" || rs[1].Date != "2026-02-01" {
		t.Fatalf("日期应原样保留: %q, %q", rs[0].Date, rs[1].Date)
	}
	if len(rs[0].Sections) != 1 || rs[0].Sections[0].Title != "变更" {
		t.Fatalf("小节应原样保留: %+v", rs[0].Sections)
	}
	if len(rs[0].Sections[0].Items) != 1 || rs[0].Sections[0].Items[0] != "0.2.0 变更条目" {
		t.Fatalf("条目应原样保留: %+v", rs[0].Sections[0].Items)
	}
}

// TestReleasesRemoteFetchesEachTag 远端（本地路径作远端）逐版浅取：结果与本地源
// 相同；克隆缓存目录没有被写入新条目（浅取走临时目录）。
func TestReleasesRemoteFetchesEachTag(t *testing.T) {
	market := buildChangelogFixture(t)
	cs := changelogSource{remote: market}
	rs := cs.releases("rbac", []string{"0.2.0", "0.3.0"}, "0.3.0", fxChlogTargetRoot(t, fxChlogV3))
	if len(rs) != 2 || rs[0].Version != "0.2.0" || rs[1].Version != "0.3.0" {
		t.Fatalf("远端逐版浅取应得相同结果: %+v", rs)
	}
}

// TestReleasesSkipsBrokenChangelog 0.2.0 tag 处无变更记录、0.3.0 处内容非法：
// 两版都不入列，返回空切片，不报错。
func TestReleasesSkipsBrokenChangelog(t *testing.T) {
	market := filepath.Join(t.TempDir(), "market")
	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "v2")
	fxGit(t, market, "tag", "rbac/v0.2.0")
	fxWrite(t, market, "modules/rbac/"+modver.ChangelogFile, "## 0.3")
	fxCommit(t, market, "v3")
	fxGit(t, market, "tag", "rbac/v0.3.0")

	cs := changelogSource{localDir: market}
	rs := cs.releases("rbac", []string{"0.2.0", "0.3.0"}, "0.3.0", fxChlogTargetRoot(t, "## 0.3"))
	if len(rs) != 0 {
		t.Fatalf("读不到或解析不了的版本不应入列: %+v", rs)
	}
}

// TestReleasesCapsAtThreshold via 12 个版本 → 只取最近 10 个（目标版必在列）。
func TestReleasesCapsAtThreshold(t *testing.T) {
	market := filepath.Join(t.TempDir(), "market")
	fxWrite(t, market, "modules/rbac/module.go", fxModuleGo)
	fxGit(t, market, "init", "-q")
	fxCommit(t, market, "init")
	var via []string
	last := ""
	for i := 1; i <= 12; i++ {
		v := "0." + strconv.Itoa(i) + ".0"
		fxWrite(t, market, "modules/rbac/"+modver.ChangelogFile, "## "+v+"（2026-01-01）\n\n### 变更\n\n- 条目 "+v+"\n\n")
		fxCommit(t, market, v)
		fxGit(t, market, "tag", "rbac/v"+v)
		via = append(via, v)
		last = v
	}
	target := fxChlogTargetRoot(t, "## "+last+"（2026-01-01）\n\n### 变更\n\n- 条目 "+last+"\n\n")
	cs := changelogSource{localDir: market}
	rs := cs.releases("rbac", via, last, target)
	if len(rs) != maxChangelogReleases {
		t.Fatalf("应截断到 %d 版, 实得 %d", maxChangelogReleases, len(rs))
	}
	if rs[0].Version != "0.3.0" {
		t.Fatalf("应取最近的一批（首版 0.3.0）, 实得 %s", rs[0].Version)
	}
	if rs[len(rs)-1].Version != last {
		t.Fatalf("目标版必在列（末版 %s）, 实得 %s", last, rs[len(rs)-1].Version)
	}
}
