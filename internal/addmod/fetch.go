package addmod

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultRemote 市场仓远端默认地址。
const DefaultRemote = "https://github.com/gomooth/modules"

// remoteKeyOf 远端缓存键（指纹 8 hex）：缓存目录按远端+取版双键隔离——
// --remote 换源后同名 tag 不命中旧源缓存。
func remoteKeyOf(remote string) string {
	sum := sha256.Sum256([]byte(remote))
	return hex.EncodeToString(sum[:4])
}

// ResolveSource 解析安装源：--source 本地路径直通；否则远端浅克隆到
// 缓存目录——tag 形态（--version）缓存复用（tag 不可变）；main 形态
// （无 --version）每次重拉（HEAD 移动）。
func ResolveSource(opts Options) (string, error) {
	if opts.Source != "" {
		return opts.Source, nil
	}

	remote := opts.Remote
	if remote == "" {
		remote = DefaultRemote
	}
	cache := opts.CacheDir
	if cache == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("定位缓存目录失败: %w", err)
		}
		cache = filepath.Join(home, ".mooth", "market")
	}

	// 缓存子目录：远端+取版双键（换源同名 tag 不静默命中旧源缓存——
	// 指纹 8 hex，缓存目录可读性让位于隔离正确性）；tag 形态按 tag 名
	// 隔离；main 形态固定 main（重拉）
	sub := "main"
	tagged := false
	if opts.Version != "" {
		sub = strings.TrimPrefix(opts.Version, "v")
		sub = strings.ReplaceAll(sub, "/", "_")
		tagged = true
	}
	dst := filepath.Join(cache, remoteKeyOf(remote), sub)

	if tagged {
		if _, err := os.Stat(dst); err == nil {
			return dst, nil // tag 缓存命中（tag 不可变——零克隆）
		}
	}

	// 浅克隆（tag 分支或默认分支 HEAD）
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	args := []string{"clone", "--depth", "1", "--quiet"}
	if tagged {
		args = append(args, "--branch", opts.Version)
	}
	args = append(args, remote, dst)
	cmd := exec.Command("git", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		hint := "检查网络/代理（github 直连不稳时先配代理）——或用 --source 指本地市场仓 clone 路径"
		if runtime.GOOS == "windows" {
			hint = strings.ReplaceAll(hint, "本地市场仓 clone 路径", "本地市场仓 clone 路径")
		}
		return "", fmt.Errorf("远端拉取失败（%s）: %w\n%s", remote, err, hint+"\n"+string(out))
	}
	return dst, nil
}
