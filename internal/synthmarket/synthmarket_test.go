package synthmarket

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/modver"
)

// gitOut 仓内 git 命令标准输出（夹具不变量断言用）。
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// declarationAt 取 tag（或 HEAD）处模块声明文件内容。
func declarationAt(t *testing.T, dir, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "show", ref+":modules/rbac/.mooth-module.toml").CombinedOutput()
	if err != nil {
		t.Fatalf("读 %s 处声明失败: %v\n%s", ref, err, out)
	}
	return string(out)
}

// TestBuildInvariants 合成市场仓的结构不变量：模块 tag 集合、每个 tag
// 提交处声明 version 与 tag 版本一致、HEAD 声明为最新版、索引无 version
// 键、CHANGELOG 可解析出全部版本节。
func TestBuildInvariants(t *testing.T) {
	dir, err := Build(t.TempDir())
	if err != nil {
		t.Fatalf("构建失败: %v", err)
	}

	// tag 恰为三枚模块 tag
	tags := strings.Fields(strings.TrimSpace(gitOut(t, dir, "tag", "-l")))
	wantTags := []string{"rbac/v0.1.0", "rbac/v0.2.0", "notify/v0.1.0"}
	if len(tags) != len(wantTags) {
		t.Fatalf("tag 应恰为 %v，实得 %v", wantTags, tags)
	}
	seen := map[string]bool{}
	for _, tag := range tags {
		seen[tag] = true
	}
	for _, want := range wantTags {
		if !seen[want] {
			t.Errorf("缺模块 tag %s，实得 %v", want, tags)
		}
	}

	// 每个 tag 提交处声明 version 等于 tag 版本
	for _, tc := range []struct{ ref, version string }{
		{"rbac/v0.1.0", "0.1.0"},
		{"rbac/v0.2.0", "0.2.0"},
	} {
		decl := declarationAt(t, dir, tc.ref)
		if !strings.Contains(decl, "version = \""+tc.version+"\"") {
			t.Errorf("%s 处声明 version 应为 %s:\n%s", tc.ref, tc.version, decl)
		}
	}

	// HEAD 处 rbac 声明为 0.2.0
	if decl := declarationAt(t, dir, "HEAD"); !strings.Contains(decl, "version = \"0.2.0\"") {
		t.Errorf("HEAD 处声明 version 应为 0.2.0:\n%s", decl)
	}

	// 索引无 version 键
	idx, err := os.ReadFile(dir + "/.mooth/index.toml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(idx), "version") {
		t.Errorf("索引不应含 version 键:\n%s", idx)
	}

	// .mooth/ 自留四件（新布局形态）：白名单内容精确、元数据 overlay
	// 登记索引与白名单自身
	for _, f := range []string{"layout", "index.toml", "market.toml", ".gitignore"} {
		if _, err := os.Stat(dir + "/.mooth/" + f); err != nil {
			t.Errorf(".mooth/%s 应在盘: %v", f, err)
		}
	}
	gitignore, err := os.ReadFile(dir + "/.mooth/.gitignore")
	if err != nil {
		t.Fatal(err)
	}
	if want := "*\n!.gitignore\n!layout\n!index.toml\n!market.toml\n"; string(gitignore) != want {
		t.Errorf(".mooth/.gitignore 应精确五件: %q", string(gitignore))
	}
	meta, err := os.ReadFile(dir + "/.mooth/market.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`".mooth/index.toml"`, `".mooth/.gitignore"`} {
		if !strings.Contains(string(meta), want) {
			t.Errorf("元数据 overlay 应含 %s:\n%s", want, meta)
		}
	}

	// rbac CHANGELOG 解析出两个版本节
	cl, err := os.ReadFile(dir + "/modules/rbac/CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	rs, err := modver.ParseChangelog(cl)
	if err != nil {
		t.Fatalf("CHANGELOG 应可解析: %v\n%s", err, cl)
	}
	var versions []string
	for _, r := range rs {
		if r.Version != modver.UnreleasedTitle {
			versions = append(versions, r.Version)
		}
	}
	if len(versions) != 2 || versions[0] != "0.2.0" || versions[1] != "0.1.0" {
		t.Fatalf("CHANGELOG 应解析出 0.2.0 与 0.1.0 两个版本节，实得 %v", versions)
	}
}
