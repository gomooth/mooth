package addmod

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// RemoteOfCache 读取市场克隆缓存的远端地址（remote.origin.url）；
// 非 git 仓、未配 origin 或 git 不可用返回空串。
func RemoteOfCache(dir string) string {
	out, err := exec.Command("git", "-C", dir, "config", "--get", "remote.origin.url").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// NormalizeSource 来源归一：把「市场克隆缓存根下的路径」还原为远端地址——
// 克隆还在时读其 origin；已删则按缓存键指纹兜底（等于 DefaultRemote 的指纹
// 时归 DefaultRemote，否则归不出为空串）。不在缓存根下的普通本地路径与
// URL 原样返回。
func NormalizeSource(source string) string {
	cache, err := cacheRoot("")
	if err != nil {
		return source
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return source
	}
	rel, err := filepath.Rel(cache, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == "." {
		return source // 不在缓存根下：原样
	}
	if origin := RemoteOfCache(abs); origin != "" {
		return origin
	}
	// 克隆已删：取缓存键段（路径第一段）比对 DefaultRemote 指纹
	parts := strings.SplitN(rel, string(filepath.Separator), 2)
	if parts[0] == remoteKeyOf(DefaultRemote) {
		return DefaultRemote
	}
	return ""
}
