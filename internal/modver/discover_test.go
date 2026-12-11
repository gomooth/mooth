package modver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitIn 在临时 git 仓里执行 git 命令，失败直接终止测试。
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// fxGitRepo 构造市场源夹具仓：rbac 两个版本（含一个预发布）、notify 一个版本、
// 外加一个整仓 tag v9.9.9（应被版本发现忽略）。返回仓库目录。
func fxGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "user.name", "test")

	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) {
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "--quiet", "-m", msg)
	}

	write("README.md", "# market\n")
	write("modules/rbac/facade.go", "package rbac v1\n")
	commit("rbac 0.1.0")
	gitIn(t, dir, "tag", "rbac/v0.1.0")

	write("modules/rbac/facade.go", "package rbac v2\n")
	commit("rbac 0.2.0")
	gitIn(t, dir, "tag", "rbac/v0.2.0")
	gitIn(t, dir, "tag", "rbac/v1.0.0-beta.1")

	write("modules/notify/facade.go", "package notify v1\n")
	commit("notify 0.5.0")
	gitIn(t, dir, "tag", "notify/v0.5.0")

	gitIn(t, dir, "tag", "v9.9.9")
	return dir
}

func TestTagsLocalRepo(t *testing.T) {
	dir := fxGitRepo(t)
	got, err := Tags(dir, "rbac")
	if err != nil {
		t.Fatalf("Tags(rbac): %v", err)
	}
	want := []string{"0.1.0", "0.2.0", "1.0.0-beta.1"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Tags(rbac) = %v, 期望 %v", got, want)
	}
	got, err = Tags(dir, "notify")
	if err != nil {
		t.Fatalf("Tags(notify): %v", err)
	}
	if len(got) != 1 || got[0] != "0.5.0" {
		t.Fatalf("Tags(notify) = %v, 期望 [0.5.0]", got)
	}
	got, err = Tags(dir, "pay")
	if err != nil {
		t.Fatalf("Tags(pay): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Tags(pay) = %v, 期望空", got)
	}
}

func TestTagsFileURL(t *testing.T) {
	dir := fxGitRepo(t)
	got, err := Tags("file://"+dir, "rbac")
	if err != nil {
		t.Fatalf("Tags(file://rbac): %v", err)
	}
	want := []string{"0.1.0", "0.2.0", "1.0.0-beta.1"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Tags(file://rbac) = %v, 期望 %v", got, want)
	}
}

func TestTagsUnreachable(t *testing.T) {
	if _, err := Tags(filepath.Join(t.TempDir(), "no-such-dir"), "rbac"); err == nil {
		t.Fatal("不可达源应返回错误")
	}
}

func TestUnreleased(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "user.name", "test")
	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# market\n")
	write("modules/rbac/facade.go", "package rbac v1\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "rbac 0.2.0")
	gitIn(t, dir, "tag", "rbac/v0.2.0")

	// HEAD 即最新 tag：子树无差异
	got, err := Unreleased(dir, "rbac", "0.2.0")
	if err != nil {
		t.Fatalf("Unreleased: %v", err)
	}
	if got {
		t.Fatal("HEAD 即最新 tag，应为 false")
	}

	// 改 modules/rbac：子树相对最新 tag 有差异
	write("modules/rbac/facade.go", "package rbac v2\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "未发版改动")
	got, err = Unreleased(dir, "rbac", "0.2.0")
	if err != nil {
		t.Fatalf("Unreleased: %v", err)
	}
	if !got {
		t.Fatal("子树有未发版改动，应为 true")
	}

	// 只改 README.md：不改变子树差异结论（仍为 true，相对最新 tag 的判定）
	write("README.md", "# market v2\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "只改 README")
	got, err = Unreleased(dir, "rbac", "0.2.0")
	if err != nil {
		t.Fatalf("Unreleased: %v", err)
	}
	if !got {
		t.Fatal("只改仓根文件不应翻转子树差异结论")
	}
}

func TestUnreleasedRootOnlyChange(t *testing.T) {
	// 子树自打 tag 后从未动过、只改了仓根文件：相对最新 tag 的子树无差异
	dir := t.TempDir()
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "user.name", "test")
	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# market\n")
	write("modules/rbac/facade.go", "package rbac v1\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "rbac 0.2.0")
	gitIn(t, dir, "tag", "rbac/v0.2.0")

	write("README.md", "# market v2\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "只改 README")

	got, err := Unreleased(dir, "rbac", "0.2.0")
	if err != nil {
		t.Fatalf("Unreleased: %v", err)
	}
	if got {
		t.Fatal("只改仓根文件，子树应无差异")
	}
}

func TestUnreleasedNoTag(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "user.name", "test")
	if err := os.MkdirAll(filepath.Join(dir, "modules", "rbac"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "modules", "rbac", "facade.go"), []byte("package rbac\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "init")

	// 无任何 tag 但子树有跟踪文件：视为未发版
	got, err := Unreleased(dir, "rbac", "")
	if err != nil {
		t.Fatalf("Unreleased: %v", err)
	}
	if !got {
		t.Fatal("无 tag 且子树有跟踪文件，应为 true")
	}
}

func TestHeadSHALocal(t *testing.T) {
	dir := fxGitRepo(t)
	want := gitIn(t, dir, "rev-parse", "HEAD")
	got, err := HeadSHA(dir)
	if err != nil {
		t.Fatalf("HeadSHA: %v", err)
	}
	if got != want {
		t.Fatalf("HeadSHA = %q, 期望 %q", got, want)
	}
}
