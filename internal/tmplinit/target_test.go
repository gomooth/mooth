package tmplinit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setGitIdent 测试内注入 git 提交身份（实现不注入——真实用户环境语义）。
func setGitIdent(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@e.c")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@e.c")
}

// TestResolveTarget 两形态目标解析：空参/「.」→ 当前目录；相对名 → 父目录须在。
func TestResolveTarget(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	// 缺参与「.」都指当前目录（当前目录形态）
	absWork, err := filepath.Abs(work)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"", "."} {
		target, needCreate, err := ResolveTarget(arg)
		if err != nil {
			t.Fatalf("arg %q: %v", arg, err)
		}
		if target != absWork || needCreate {
			t.Fatalf("arg %q → (%q, %v)，期望 (%q, false)", arg, target, needCreate, absWork)
		}
	}

	// 指定目录形态：目标不存在 → 待创建
	target, needCreate, err := ResolveTarget("app")
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join(work, "app") || !needCreate {
		t.Fatalf("app → (%q, %v)，期望 (%q, true)", target, needCreate, filepath.Join(work, "app"))
	}

	// 目标已存在 → 不创建（走空目录闸）
	if err := os.Mkdir(filepath.Join(work, "exists"), 0o755); err != nil {
		t.Fatal(err)
	}
	target, needCreate, err = ResolveTarget("exists")
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join(work, "exists") || needCreate {
		t.Fatalf("exists → (%q, %v)，期望 (%q, false)", target, needCreate, filepath.Join(work, "exists"))
	}

	// 绝对路径形态：原样透传（父目录须在的语义不变）
	abs := filepath.Join(work, "absapp")
	target, needCreate, err = ResolveTarget(abs)
	if err != nil {
		t.Fatal(err)
	}
	if target != abs || !needCreate {
		t.Fatalf("绝对路径 → (%q, %v)，期望 (%q, true)", target, needCreate, abs)
	}

	// 父目录不存在 → 报错（对齐 git clone：不递归建目录）
	if _, _, err := ResolveTarget("a/b"); err == nil || !strings.Contains(err.Error(), "父目录") {
		t.Fatalf("a/b 应报父目录错误，got %v", err)
	}
}

// TestEmptyGate 空目录闸：空目录与纯 OS 垃圾放行，任何真实条目拒绝并列名。
func TestEmptyGate(t *testing.T) {
	empty := t.TempDir()
	if err := EmptyGate(empty); err != nil {
		t.Fatalf("空目录应放行: %v", err)
	}

	junk := t.TempDir()
	for _, name := range []string{".DS_Store", "Thumbs.db", "._x"} {
		if err := os.WriteFile(filepath.Join(junk, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := EmptyGate(junk); err != nil {
		t.Fatalf("纯 OS 垃圾应放行: %v", err)
	}

	withFile := t.TempDir()
	if err := os.WriteFile(filepath.Join(withFile, "app.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := EmptyGate(withFile)
	if err == nil || !strings.Contains(err.Error(), "挡路条目") || !strings.Contains(err.Error(), "app.txt") {
		t.Fatalf("普通文件应拒绝并点名，got %v", err)
	}

	withSub := t.TempDir()
	if err := os.Mkdir(filepath.Join(withSub, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EmptyGate(withSub); err == nil {
		t.Fatal("子目录应拒绝")
	}

	withGit := t.TempDir()
	if err := os.Mkdir(filepath.Join(withGit, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = EmptyGate(withGit)
	if err == nil || !strings.Contains(err.Error(), ".git") {
		t.Fatalf(".git 应拒绝并点名，got %v", err)
	}
}

// TestSweepJunk 清扫：垃圾（含目录形态）消失、普通文件保留。
func TestSweepJunk(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".DS_Store", "._keep", "Thumbs.db", "app.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, ".Trashes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SweepJunk(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "app.txt")); err != nil {
		t.Fatalf("普通文件应保留: %v", err)
	}
	for _, gone := range []string{".DS_Store", "._keep", "Thumbs.db", ".Trashes"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("垃圾 %s 应被清扫", gone)
		}
	}
}

// TestCheckGitEnv 身份可用 → 放行。
func TestCheckGitEnv(t *testing.T) {
	setGitIdent(t)
	if err := CheckGitEnv(); err != nil {
		t.Fatalf("身份已注入应放行: %v", err)
	}
}

// TestCheckGitEnvMissing 身份缺位（useConfigOnly 禁自动探测——缺位形态
// 的确定性钉法：空全局配置在可自动探测的机器上照样放行）→ 报错并给
// git config 指引。
func TestCheckGitEnvMissing(t *testing.T) {
	if os.Getenv("GIT_COMMITTER_NAME") != "" {
		t.Skip("宿主环境已带提交身份（防干扰跳过）")
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tuseConfigOnly = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	err := CheckGitEnv()
	if err == nil || !strings.Contains(err.Error(), "git config --global user.name") {
		t.Fatalf("身份缺位应报指引，got %v", err)
	}
}
