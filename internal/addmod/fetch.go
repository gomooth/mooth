package addmod

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultRemote 市场仓远端默认地址。
const DefaultRemote = "https://github.com/gomooth/modules"

// remoteKeyOf 远端缓存键（指纹 8 hex）：缓存目录按远端+取版双键隔离——
// --remote 换源后同名版本不命中旧源缓存。
func remoteKeyOf(remote string) string {
	sum := sha256.Sum256([]byte(remote))
	return hex.EncodeToString(sum[:4])
}

// CachedSource 远端取版的缓存命中：该版本的克隆还在缓存里时返回它的目录，否则
// 返回空串（不联网、不克隆）。缓存键与 Resolve（cloneToCache）相同。
func CachedSource(name, remote, version, cacheDir string) string {
	if version == "" {
		return "" // 主干形态每次重拉，没有可复用的缓存
	}
	if remote == "" {
		remote = DefaultRemote
	}
	cache, err := cacheRoot(cacheDir)
	if err != nil {
		return ""
	}
	dst := cacheDirOf(cache, remote, name, version)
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

// cacheDirOf 远端取版的缓存目录：远端+取版双键（换源同名版本不静默命中旧源
// 缓存——指纹 8 hex，缓存目录可读性让位于隔离正确性）；模块 tag 形态按
// 「模块名_版本」隔离（版本扁平化，斜杠换下划线，如 rbac_0.2.0）；主干
// 形态固定 <模块名>_head（重拉）；目录索引形态（无模块名）固定 index。
func cacheDirOf(cache, remote, name, version string) string {
	sub := "index"
	switch {
	case name != "" && version != "":
		sub = name + "_" + strings.ReplaceAll(strings.TrimPrefix(version, "v"), "/", "_")
	case name != "":
		sub = name + "_head"
	case version != "":
		sub = strings.ReplaceAll(strings.TrimPrefix(version, "v"), "/", "_")
	}
	return filepath.Join(cache, remoteKeyOf(remote), sub)
}
