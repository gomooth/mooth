package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildCheckFixture 轻量双仓：upstream 两提交（main.go v1→v2），market 镜像
// v1 + .mooth-market（upstream 指本地仓、baseline=sha1、overlay 空）。
func buildCheckFixture(t *testing.T) string {
	t.Helper()
	gitRun := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s 失败: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	write := func(root, rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	initRepo := func() string {
		dir := t.TempDir()
		gitRun(dir, "init", "-q")
		gitRun(dir, "config", "user.email", "t@example.com")
		gitRun(dir, "config", "user.name", "t")
		return dir
	}

	upstream := initRepo()
	write(upstream, "go.mod", "module server-api\n\ngo 1.27\n")
	write(upstream, "main.go", "package main\n\nfunc main() {}\n")
	gitRun(upstream, "add", "-A")
	gitRun(upstream, "commit", "-q", "-m", "c1")
	out, _ := exec.Command("git", "-C", upstream, "rev-parse", "HEAD").Output()
	sha1 := strings.TrimSpace(string(out))
	write(upstream, "main.go", "package main\n\nfunc main() { println() }\n")
	gitRun(upstream, "add", "-A")
	gitRun(upstream, "commit", "-q", "-m", "c2")

	market := initRepo()
	write(market, "go.mod", "module server-api\n\ngo 1.27\n")
	write(market, "main.go", "package main\n\nfunc main() {}\n")
	write(market, ".mooth-market.toml", fmt.Sprintf("upstream = %q\nbaseline = %q\noverlay = []\n", upstream, sha1))
	gitRun(market, "add", "-A")
	gitRun(market, "commit", "-q", "-m", "m1")
	return market
}

func TestRunSyncMarketCheckExitSemantics(t *testing.T) {
	market := buildCheckFixture(t)
	old, _ := os.Getwd()
	if err := os.Chdir(market); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	// 落后（非分叉）→ nil、输出含「落后」（报告不红语义）
	var buf strings.Builder
	if err := runSyncMarket(true, "", "", false, &buf); err != nil {
		t.Fatalf("落后形态应返回 nil: %v", err)
	}
	if !strings.Contains(buf.String(), "落后") {
		t.Errorf("输出应含落后: %q", buf.String())
	}

	// 手滑改基线 → 纪律分叉 → error（退出码语义的地基）
	if err := os.WriteFile(filepath.Join(market, "main.go"), []byte("hand edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if err := runSyncMarket(true, "", "", false, &buf); err == nil {
		t.Fatal("分叉形态应返回错误")
	}
}

func TestSyncMarketFlags(t *testing.T) {
	for name, want := range map[string]string{
		"remote": "", "ref": "", "dry-run": "false", "check": "false",
	} {
		f := syncMarketCmd.Flags().Lookup(name)
		if f == nil {
			t.Fatalf("flag %s 未注册", name)
		}
		if f.DefValue != want {
			t.Errorf("flag %s 缺省值 %q ≠ %q", name, f.DefValue, want)
		}
	}
}
