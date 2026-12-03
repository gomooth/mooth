package marketmod

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// execGit 测试内 fixture 直调 git（实现层 runGit 尚不存在时建仓用）。
func execGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// buildOrigin 建两提交 origin 仓：commit1（a.txt=v1、b/keep.txt）、
// commit2（a.txt=v2）。返回 (仓根, sha1, sha2)。
func buildOrigin(t *testing.T) (string, string, string) {
	t.Helper()
	origin := t.TempDir()
	execGit(t, origin, "init", "-q")
	execGit(t, origin, "config", "user.email", "t@example.com")
	execGit(t, origin, "config", "user.name", "t")

	write := func(rel, content string) {
		p := filepath.Join(origin, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "v1")
	write("b/keep.txt", "k")
	execGit(t, origin, "add", "-A")
	execGit(t, origin, "commit", "-q", "-m", "c1")
	sha1 := strings.TrimSpace(execGit(t, origin, "rev-parse", "HEAD"))

	write("a.txt", "v2")
	execGit(t, origin, "add", "-A")
	execGit(t, origin, "commit", "-q", "-m", "c2")
	sha2 := strings.TrimSpace(execGit(t, origin, "rev-parse", "HEAD"))
	return origin, sha1, sha2
}

func cloneOf(t *testing.T, origin string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "clone")
	if err := CloneUpstream(origin, "", dst); err != nil {
		t.Fatal(err)
	}
	// clone 不继承 origin 的本地身份配置——补齐，测试不依赖机器 global
	// user.name/email（与 buildOrigin 同值同式）
	execGit(t, dst, "config", "user.email", "t@example.com")
	execGit(t, dst, "config", "user.name", "t")
	return dst
}

func TestGitOpsRoundtrip(t *testing.T) {
	origin, sha1, sha2 := buildOrigin(t)
	dst := cloneOf(t, origin)

	// 克隆 HEAD=sha2，跟踪集含两提交全部文件
	files, err := TrackedFiles(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files, []string{"a.txt", "b/keep.txt"}) {
		t.Errorf("跟踪集错: %v", files)
	}
	if clean, err := IsClean(dst); err != nil || !clean {
		t.Errorf("刚克隆应干净: clean=%v err=%v", clean, err)
	}
	sha, err := HeadSHA(dst)
	if err != nil {
		t.Fatal(err)
	}
	if sha != sha2 {
		t.Errorf("克隆 HEAD 应=sha2: %s", sha)
	}

	// 落后计数与变更清单
	n, err := CountBehind(dst, sha1, sha2)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("落后数应=1: %d", n)
	}
	changed, err := ChangedFiles(dst, sha1, sha2)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(changed, []string{"a.txt"}) {
		t.Errorf("变更清单应恰含 a.txt: %v", changed)
	}

	// 检出旧版：内容回到 v1
	if err := Checkout(dst, sha1); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dst, "a.txt"))
	if string(data) != "v1" {
		t.Errorf("检出 sha1 后 a.txt 应回 v1: %q", string(data))
	}
}

func TestCommitPaths(t *testing.T) {
	origin, _, _ := buildOrigin(t)
	dst := cloneOf(t, origin)

	// 修改跟踪文件 + 新建文件，一次提交收齐
	if err := os.WriteFile(filepath.Join(dst, "a.txt"), []byte("v3"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "newfile"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	committed, err := CommitPaths(dst, "test: msg", []string{"newfile"})
	if err != nil {
		t.Fatal(err)
	}
	if !committed {
		t.Fatal("有变更应返回 true")
	}
	if clean, err := IsClean(dst); err != nil || !clean {
		t.Errorf("提交后应干净: clean=%v err=%v", clean, err)
	}
	if subject := strings.TrimSpace(execGit(t, dst, "log", "-1", "--format=%s")); subject != "test: msg" {
		t.Errorf("提交主题错: %q", subject)
	}
	files, _ := TrackedFiles(dst)
	if !slices.Contains(files, "newfile") {
		t.Errorf("新文件应入跟踪集: %v", files)
	}

	// 无变更再跑：false 且不产生新提交
	before := strings.TrimSpace(execGit(t, dst, "rev-list", "--count", "HEAD"))
	committed, err = CommitPaths(dst, "test: msg2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if committed {
		t.Fatal("无变更应返回 false")
	}
	after := strings.TrimSpace(execGit(t, dst, "rev-list", "--count", "HEAD"))
	if before != after {
		t.Errorf("空跑不应产生提交: %s → %s", before, after)
	}
}

func TestIsCleanDirty(t *testing.T) {
	origin, _, _ := buildOrigin(t)
	dst := cloneOf(t, origin)
	if err := os.WriteFile(filepath.Join(dst, "a.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}
	clean, err := IsClean(dst)
	if err != nil {
		t.Fatal(err)
	}
	if clean {
		t.Fatal("未提交修改应判脏")
	}
}

func TestGitOpsErrorPaths(t *testing.T) {
	// 非仓目录上的 git 操作报 error 且消息可判读
	if _, err := HeadSHA(t.TempDir()); err == nil {
		t.Fatal("非仓目录 HeadSHA 应报错")
	} else if !strings.Contains(err.Error(), "git") {
		t.Errorf("错误消息应含命令摘要: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "clone")
	if err := CloneUpstream("/nonexistent/repo/path", "", dst); err == nil {
		t.Fatal("不存在的远端应报错")
	}
}

func TestCloneUpstreamWithRef(t *testing.T) {
	origin, _, sha2 := buildOrigin(t)
	execGit(t, origin, "tag", "stable", sha2)
	dst := filepath.Join(t.TempDir(), "clone")
	if err := CloneUpstream(origin, "stable", dst); err != nil {
		t.Fatal(err)
	}
	if sha, err := HeadSHA(dst); err != nil || sha != sha2 {
		t.Errorf("--branch 形态应检出 tag 指向提交: sha=%s err=%v", sha, err)
	}
	n, _ := CountBehind(dst, sha2, sha2)
	if n != 0 {
		t.Errorf("自比较落后数应=0: %d", n)
	}
}
