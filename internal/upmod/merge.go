package upmod

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
)

// checkMergePrereq merge 前提校验：仓有提交历史且模块树已被 git 跟踪
// ——stash 三方合并的基线才干净；从未 commit 的形态降级为指引
// （先 commit 再来），不透传 git 原始报错。
func checkMergePrereq(repoRoot, modulePath string) error {
	if err := exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		return fmt.Errorf("merge 桥接需要 git 提交历史（当前仓尚无任何提交）——先 git add -A && git commit 再 --merge，或改用 --force / 手动重放")
	}
	out, err := exec.Command("git", "-C", repoRoot, "ls-files", "--", modulePath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("检查模块提交状态失败: %w", err)
	}
	if strings.TrimSpace(string(out)) == "" {
		return fmt.Errorf("模块 %s 尚未 commit（装完先 commit，stash 三方合并的基线才干净）——先 git add -A && git commit 再 --merge，或改用 --force / 手动重放", modulePath)
	}
	return nil
}

// StashPush merge 桥接暂存：git stash push 限定模块子树 pathspec（-u 含
// 未跟踪新文件）、排除基线文件（防 pop 覆写新基线）。工作树随之回到
// 基线形态（git 原生语义）；合并语义始终归使用者 git。
func StashPush(repoRoot, modulePath string) error {
	exclude := ":(exclude)" + filepath.ToSlash(filepath.Join(modulePath, addmod.BaselineFile))
	cmd := exec.Command("git", "-C", repoRoot, "stash", "push", "-u",
		"-m", "mooth-upgrade", "--", filepath.ToSlash(modulePath), exclude)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git stash 失败: %w\n%s", err, out)
	}
	return nil
}

// StashPop merge 桥接归还：弹出 stash 栈顶（本桥接自推自弹，栈深 1）。
// 退出码非零且输出含 CONFLICT → (true, nil)——冲突是 git 正常态、
// 标记留在工作区由使用者 git 解决，非错误；其他非零 → 真错误。
func StashPop(repoRoot, modulePath string) (conflict bool, err error) {
	out, err := exec.Command("git", "-C", repoRoot, "stash", "pop").CombinedOutput()
	if err == nil {
		return false, nil
	}
	if strings.Contains(string(out), "CONFLICT") {
		return true, nil
	}
	return false, fmt.Errorf("git stash pop 失败（%s 的修改仍在 stash 栈，手动 git stash pop）: %w\n%s", modulePath, err, out)
}

// stageUpgrade 把升级产物入 index（不产生 commit）。git stash pop 的覆写
// 检查以 index 为基准——升级整树替换后 worktree≠index 会被拒；对齐后
// pop 走真三方合并，冲突标记落工作区。撤销即 git restore --staged。
// 只暂存模块子树与清单（stash 路径域）；配置文件不暂存——模板仓约定
// gitignore 本地配置，显式 add 会报错且 pop 不触及它。
func stageUpgrade(repoRoot, name string) error {
	args := []string{"-C", repoRoot, "add", "-A",
		filepath.ToSlash(filepath.Join("modules", name)),
		filepath.ToSlash(filepath.Join("modules", "modules.go"))}
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("git add 失败: %w\n%s", err, out)
	}
	return nil
}
