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
	cache, err := cacheRoot(opts.CacheDir)
	if err != nil {
		return "", err
	}

	// 缓存子目录（远端+取版双键）见 cacheDirOf
	dst := cacheDirOf(cache, remote, opts.Version)
	tagged := opts.Version != ""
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
	// 远端需要鉴权而本机没有凭据时，git 会停下等人输入，命令就此挂住；
	// 禁用后取不到凭据直接失败（环境变量同名时以最后一个为准，与 upmod
	// 市场源补取的处理同款）。
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		hint := "检查网络/代理（github 直连不稳时先配代理）——或用 --source 指本地市场仓 clone 路径"
		if runtime.GOOS == "windows" {
			hint = strings.ReplaceAll(hint, "本地市场仓 clone 路径", "本地市场仓 clone 路径")
		}
		return "", fmt.Errorf("远端拉取失败（%s）: %w\n%s", remote, err, hint+"\n"+string(out))
	}
	return dst, nil
}

// CachedSource 远端取版的缓存命中：该版本的克隆还在缓存里时返回它的目录，否则
// 返回空串（不联网、不克隆）。缓存键与 ResolveSource 相同。
func CachedSource(remote, version, cacheDir string) string {
	if version == "" {
		return "" // 默认分支形态每次重拉，没有可复用的缓存
	}
	if remote == "" {
		remote = DefaultRemote
	}
	cache, err := cacheRoot(cacheDir)
	if err != nil {
		return ""
	}
	dst := cacheDirOf(cache, remote, version)
	if info, err := os.Stat(dst); err != nil || !info.IsDir() {
		return ""
	}
	return dst
}

// cacheRoot 克隆缓存根目录（空=用户目录下的 .mooth/market）。
func cacheRoot(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("定位缓存目录失败: %w", err)
	}
	return filepath.Join(home, ".mooth", "market"), nil
}

// cacheDirOf 远端取版的缓存目录：远端+取版双键（换源同名 tag 不静默命中旧源
// 缓存——指纹 8 hex，缓存目录可读性让位于隔离正确性）；tag 形态按 tag 名隔离
// （去掉 v 前缀、斜杠换成下划线）；main 形态固定 main（重拉）。
func cacheDirOf(cache, remote, version string) string {
	sub := "main"
	if version != "" {
		sub = strings.ReplaceAll(strings.TrimPrefix(version, "v"), "/", "_")
	}
	return filepath.Join(cache, remoteKeyOf(remote), sub)
}
