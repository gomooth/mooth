// Package tmplinit mooth init 命令内核：把模板仓克隆成可开发的新项目
// （目标解析与空目录闸、版本锚与克隆、git 仓重立与基线首提、总编排与
// 失败清理）。本文件为目标解析与前置检查面。
package tmplinit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// osJunkNames OS 垃圾精确名集合（镜像模板仓根 .gitignore「OS junk」节）。
var osJunkNames = map[string]bool{
	".DS_Store":       true,
	".DS_Store?":      true,
	".Spotlight-V100": true,
	".Trashes":        true,
	"Thumbs.db":       true,
	"Desktop.ini":     true,
}

// isJunk OS 垃圾判定：精确名集合 + ._* 前缀（macOS 资源叉形态）。
func isJunk(name string) bool {
	return osJunkNames[name] || strings.HasPrefix(name, "._")
}

// ResolveTarget 目标目录解析：arg 为空或「.」→ 当前目录（当前目录形态，
// needCreate=false）；相对名 → ./<arg>（指定目录形态）；绝对路径 → 原样
// 透传。父目录必须已存在（对齐 git clone 语义，不递归建目录）；目标
// 不存在 → needCreate=true。
func ResolveTarget(arg string) (target string, needCreate bool, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false, fmt.Errorf("取当前目录失败: %w", err)
	}
	if arg == "" || arg == "." {
		return cwd, false, nil
	}
	if filepath.IsAbs(arg) {
		target = filepath.Clean(arg)
	} else {
		target = filepath.Join(cwd, arg)
	}
	parent := filepath.Dir(target)
	if _, statErr := os.Stat(parent); os.IsNotExist(statErr) {
		return "", false, fmt.Errorf("目标 %s 的父目录不存在（不递归建目录，请先逐级创建）", target)
	} else if statErr != nil {
		return "", false, fmt.Errorf("检查父目录失败: %w", statErr)
	}
	if _, statErr := os.Stat(target); statErr == nil {
		return target, false, nil
	}
	return target, true, nil
}

// EmptyGate 空目录闸：目标目录必须为空（容忍 OS 垃圾——按定义可弃）。
// 非空 → 报错列明挡路条目（至多 5 个）。防误装覆盖，宁严勿松。
func EmptyGate(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("读目录 %s 失败: %w", dir, err)
	}
	var blockers []string
	for _, e := range entries {
		if isJunk(e.Name()) {
			continue
		}
		blockers = append(blockers, e.Name())
		if len(blockers) >= 5 {
			break
		}
	}
	if len(blockers) > 0 {
		return fmt.Errorf("目录非空，拒绝初始化（挡路条目：%s）——换空目录执行，或 mooth init <新目录名>", strings.Join(blockers, "、"))
	}
	return nil
}

// SweepJunk 清扫被容忍的 OS 垃圾（克隆前清场——git clone 拒绝非空目录，
// 垃圾按定义可弃）。
func SweepJunk(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("读目录 %s 失败: %w", dir, err)
	}
	for _, e := range entries {
		if !isJunk(e.Name()) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("清扫垃圾 %s 失败: %w", e.Name(), err)
		}
	}
	return nil
}

// CheckGitEnv git 可用与提交身份检查（git var 用 git 自身的身份解析口径，
// env 与全局配置都认、且与 commit 的自动探测行为一致）。探针在中性空目录
// 跑——身份可见面与目标新仓一致（新仓 git init 后同样只有全局配置与 env
// 可依）；直接在 cwd 探测会把别仓的本地身份误当可用（目标仓首提才炸）。
// 全新机器正是 init 的受众，身份不可假设；失败零写盘，修复后重跑即净。
func CheckGitEnv() error {
	probe, err := os.MkdirTemp("", "mooth-ident-*")
	if err != nil {
		return fmt.Errorf("建身份探测目录失败: %w", err)
	}
	defer os.RemoveAll(probe)
	out, err := exec.Command("git", "-C", probe, "var", "GIT_COMMITTER_IDENT").CombinedOutput()
	if err != nil {
		return fmt.Errorf("git 不可用或提交身份未配置（user.name / user.email）——请确认 git 已安装，并执行 git config --global user.name <名> 与 git config --global user.email <邮箱> 后重跑 mooth init\n%s", strings.TrimSpace(string(out)))
	}
	return nil
}
