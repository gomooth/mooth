package tmplinit

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/gomooth/mooth/internal/tmplup"
)

// ResolveRef 版本锚解析：tag 与 branch 二选一（同给报错）；双空取上游
// 最新 tag（语义版本序，复用 tmplup.LatestTag）。refLabel 是装自记录的
// 可读标注：tag 原样；分支走 branch=<名> 形态（对齐 .mooth-origin 契约）。
func ResolveRef(source, tag, branch string) (ref string, refLabel string, err error) {
	if tag != "" && branch != "" {
		return "", "", fmt.Errorf("--tag 与 --branch 互斥，二选一")
	}
	switch {
	case tag != "":
		return tag, tag, nil
	case branch != "":
		return branch, "branch=" + branch, nil
	}
	latest, _, err := tmplup.LatestTag(source)
	if err != nil {
		return "", "", err
	}
	return latest, latest, nil
}

// Clone 克隆模板到目标目录：本地源（目录形态）整仓克隆后检出 ref
// （--depth 对本地路径克隆无效且会告警）；URL 源走 --depth 1 --branch <ref>
// 浅克隆。克隆失败统一指路 --source 本地离线重试。
func Clone(target, source, ref string) error {
	if info, statErr := os.Stat(source); statErr == nil && info.IsDir() {
		if out, err := runGitNoC("clone", "-q", source, target); err != nil {
			return fmt.Errorf("克隆模板失败（可用 --source 指向本地模板仓克隆离线重试）: %w\n%s", err, out)
		}
		if out, err := runGit(target, "checkout", "-q", ref); err != nil {
			return fmt.Errorf("克隆模板失败（检出 %s 失败——上游不含该版本）: %w\n%s", ref, err, out)
		}
		return nil
	}
	if out, err := runGitNoC("clone", "-q", "--depth", "1", "--branch", ref, source, target); err != nil {
		return fmt.Errorf("克隆模板失败（可用 --source 指向本地模板仓克隆离线重试）: %w\n%s", err, out)
	}
	return nil
}

// runGitNoC 无 -C 形态（clone 目标目录尚不存在时使用）。
func runGitNoC(args ...string) (string, error) {
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}

// runGit 在 dir 跑 git 子命令，返回合并输出（tmplinit 自持小助手，
// 形态同 tmplup 先例、不跨包导出）。
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}
