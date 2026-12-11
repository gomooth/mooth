package marketmod

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// runGit 统一 git 执行（CombinedOutput + 带命令摘要的错误包装——
// 沿 addmod.fetch 报错形态）。
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s 失败（%s）: %w\n%s", strings.Join(args, " "), dir, err, out)
	}
	return string(out), nil
}

// TrackedFiles git 跟踪文件清单（正斜杠相对路径）。
func TrackedFiles(repoRoot string) ([]string, error) {
	out, err := runGit(repoRoot, "ls-files")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

// IsClean 工作树是否干净（status --porcelain 输出为空）。
func IsClean(repoRoot string) (bool, error) {
	out, err := runGit(repoRoot, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "", nil
}

// CloneUpstream 克隆上游仓（ref 空=默认分支；非空加 --branch——分支/tag）。
// 全量克隆（不浅）：基线同步需按任意 pin sha 取版，浅克隆在零 tag 形态下
// 不可靠；同步为低频维护操作、无缓存。
func CloneUpstream(remote, ref, dstDir string) error {
	args := []string{"clone", "--quiet"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, remote, dstDir)
	_, err := runGit("", args...)
	return err
}

// HeadSHA 当前 HEAD 完整 sha。
func HeadSHA(repoRoot string) (string, error) {
	out, err := runGit(repoRoot, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Checkout 检出指定提交（detach 形态——对拍 pin 用）。
func Checkout(cloneDir, sha string) error {
	_, err := runGit(cloneDir, "checkout", "--detach", "--quiet", sha)
	return err
}

// CountBehind fromSHA..toSHA 的提交数（新鲜度巡检用）。
func CountBehind(cloneDir, fromSHA, toSHA string) (int, error) {
	out, err := runGit(cloneDir, "rev-list", "--count", fromSHA+".."+toSHA)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("落后数解析失败 %q: %w", out, err)
	}
	return n, nil
}

// ChangedFiles fromSHA..toSHA 变更文件清单（正斜杠相对路径）。
func ChangedFiles(cloneDir, fromSHA, toSHA string) ([]string, error) {
	out, err := runGit(cloneDir, "diff", "--name-only", fromSHA+".."+toSHA)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

// TagAnnotated 在 repoRoot 打附注 tag（git tag -a -m）。
func TagAnnotated(repoRoot, tag, msg string) error {
	_, err := runGit(repoRoot, "tag", "-a", tag, "-m", msg)
	return err
}

// PathChanged 子树 path 自 ref 到 HEAD 是否有变更。
// git diff --quiet 的退出码语义：0=无差异、1=有差异、其它=出错
// （如 ref 不可达）——runGit 把一切非零当错误，无法区分 1，故此处
// 自行执行并按三分支判别（同 modver.Unreleased 先例）。
func PathChanged(repoRoot, ref, path string) (bool, error) {
	err := exec.Command("git", "-C", repoRoot, "diff", "--quiet", ref, "HEAD", "--", path).Run()
	if err == nil {
		return false, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return true, nil
	}
	return false, fmt.Errorf("比较子树差异失败 %s -- %s: %w", ref, path, err)
}

// CountCommits 子树 path 自 ref 到 HEAD 的提交数
// （git rev-list --count <ref>..HEAD -- <path>，只改别处的提交不计入）。
func CountCommits(repoRoot, ref, path string) (int, error) {
	out, err := runGit(repoRoot, "rev-list", "--count", ref+"..HEAD", "--", path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("提交数解析失败 %q: %w", out, err)
	}
	return n, nil
}

// CommitPaths 提交显式路径的新文件 + 全部跟踪变更：git add <newPaths…>
// → git add -u → 无变更返回 (false, nil)（空提交跳过）；有变更则提交返回
// (true, nil)。永不 git add -A——未跟踪散落物（构建产物/本地配置）不入库。
func CommitPaths(repoRoot, msg string, newPaths []string) (bool, error) {
	if len(newPaths) > 0 {
		if _, err := runGit(repoRoot, append([]string{"add", "--"}, newPaths...)...); err != nil {
			return false, err
		}
	}
	if _, err := runGit(repoRoot, "add", "-u"); err != nil {
		return false, err
	}
	out, err := runGit(repoRoot, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(out) == "" {
		return false, nil
	}
	if _, err := runGit(repoRoot, "commit", "-q", "-m", msg); err != nil {
		return false, err
	}
	return true, nil
}
