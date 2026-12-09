package tmplup

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// ResolveUpstream 解析上游源为可读树目录。source 为本地路径时：ref 为空
// 直接使用（cleanup 空操作——本地源是调用方资产，不删）；ref 非空克隆到
// 临时目录再检出（不动源仓 HEAD）。source 为 URL 时浅克隆（tag 走
// --branch；sha 全量克隆后检出；空 ref 默认分支）。
func ResolveUpstream(source, ref string) (dir string, cleanup func(), err error) {
	if info, statErr := os.Stat(source); statErr == nil && info.IsDir() {
		if ref == "" {
			return source, func() {}, nil
		}
		return checkoutToTemp(source, ref)
	}
	return cloneToTemp(source, ref)
}

// checkoutToTemp 整仓克隆上游后检出指定 ref（不动源仓 HEAD）。本地路径与
// 远端 URL 同一形态，克隆带完整历史——按 tag 的浅克隆没有历史，比较提交
// 先后时用不了。
func checkoutToTemp(source, ref string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mooth-upstream-*")
	if err != nil {
		return "", nil, err
	}
	if out, err := runGitNoC("clone", "-q", source, dir); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("克隆上游失败: %w\n%s", err, out)
	}
	if out, err := runGit(dir, "checkout", "-q", ref); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("检出 %s 失败（上游不含该提交）: %w\n%s", ref, err, out)
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

// cloneToTemp 从远端克隆。tag 走 --depth 1 --branch 浅克隆；sha 全量克隆
// 后检出；空 ref 克隆默认分支。
func cloneToTemp(url, ref string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mooth-upstream-*")
	if err != nil {
		return "", nil, err
	}
	args := []string{"clone", "-q"}
	if isTagRef(ref) {
		args = append(args, "--depth", "1", "--branch", ref)
	}
	args = append(args, url, dir)
	if out, err := runGitNoC(args...); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("克隆上游失败（可用 --source 指定本地路径离线升级）: %w\n%s", err, out)
	}
	if ref != "" && !isTagRef(ref) {
		if out, err := runGit(dir, "checkout", "-q", ref); err != nil {
			os.RemoveAll(dir)
			return "", nil, fmt.Errorf("检出 %s 失败（远端已无此提交——上游历史被改写后旧 sha 即不可达，可用 --source 指向仍含该提交的本地仓）: %w\n%s", ref, err, out)
		}
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}

// runGitNoC 无 -C 形态（clone 目标目录尚不存在时使用）。
func runGitNoC(args ...string) (string, error) {
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}

// isTagRef ref 形似发版 tag（v 开头纯数值点分段）走 --branch 浅克隆。
func isTagRef(ref string) bool {
	if !strings.HasPrefix(ref, "v") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(ref, "v"), ".")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if _, err := strconv.Atoi(p); err != nil {
			return false
		}
	}
	return true
}

// remoteTag ls-remote --tags 里一个 tag 的行。
type remoteTag struct {
	sha    string // refs/tags/<tag> 行：轻量 tag 即提交 sha，注释 tag 是 tag 对象自身的 sha
	peeled string // refs/tags/<tag>^{} 行：注释 tag 指向的提交 sha（轻量 tag 没有这一行）
}

// commit tag 指向的提交 sha。
func (t remoteTag) commit() string {
	if t.peeled != "" {
		return t.peeled
	}
	return t.sha
}

// remoteTags 上游全部 tag（ls-remote --tags）。注释 tag 占两行：tag 对象自身
// 的 sha 与解引用后的提交 sha（带 ^{} 后缀）；轻量 tag 只有提交 sha 一行。
func remoteTags(source string) (map[string]remoteTag, error) {
	out, err := runGitNoC("ls-remote", "--tags", source)
	if err != nil {
		return nil, fmt.Errorf("查上游 tag 失败: %w\n%s（可用 --source 指定本地路径离线升级）", err, out)
	}
	tags := map[string]remoteTag{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 2 || !strings.HasPrefix(fields[1], "refs/tags/") {
			continue
		}
		ref := strings.TrimPrefix(fields[1], "refs/tags/")
		if name, ok := strings.CutSuffix(ref, "^{}"); ok {
			t := tags[name]
			t.peeled = fields[0]
			tags[name] = t
			continue
		}
		t := tags[ref]
		t.sha = fields[0]
		tags[ref] = t
	}
	return tags, nil
}

// LatestTag 上游最新 tag（语义版本序取最大，非字典序——v0.10.0 > v0.9.0）
// 及其 commit sha（注释 tag 取它指向的提交，不取 tag 对象）。零 tag 报错并
// 指路（模板 tag 纪律是升级通道的地基）。
func LatestTag(source string) (tag, sha string, err error) {
	tags, err := remoteTags(source)
	if err != nil {
		return "", "", err
	}
	best, bestSha := "", ""
	for name, t := range tags {
		if !isTagRef(name) {
			continue
		}
		if best == "" || semverGreater(name, best) {
			best, bestSha = name, t.commit()
		}
	}
	if best == "" {
		return "", "", fmt.Errorf("上游无 tag（升级通道以 tag 为 target——模板仓需建立发版打 tag 纪律）")
	}
	return best, bestSha, nil
}

// semverGreater 语义版本比较 a > b（v 前缀、点分数值段）。
func semverGreater(a, b string) bool {
	pa, pb := semverParts(a), semverParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		xa, xb := 0, 0
		if i < len(pa) {
			xa = pa[i]
		}
		if i < len(pb) {
			xb = pb[i]
		}
		if xa != xb {
			return xa > xb
		}
	}
	return false
}

// semverParts 拆数值段（非数值段按 0——排序稳定即可）。
func semverParts(v string) []int {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// LatestHead 上游默认分支 HEAD sha（自举 target）。
func LatestHead(source string) (string, error) {
	out, err := runGitNoC("ls-remote", source, "HEAD")
	if err != nil {
		return "", fmt.Errorf("查上游 HEAD 失败: %w\n%s（可用 --source 指定本地路径离线升级）", err, out)
	}
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) < 1 || len(fields[0]) != 40 {
		return "", fmt.Errorf("上游 HEAD 解析失败: %q", out)
	}
	return fields[0], nil
}

// branchHead 解析远端分支 HEAD sha（refs/heads/<branch>）。
func branchHead(source, branch string) (string, error) {
	out, err := runGitNoC("ls-remote", source, "refs/heads/"+branch)
	if err != nil {
		return "", fmt.Errorf("查上游分支 %s 失败: %w\n%s（可用 --source 指定本地路径离线升级）", branch, err, out)
	}
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) < 1 || len(fields[0]) != 40 {
		return "", fmt.Errorf("上游无分支 %s", branch)
	}
	return fields[0], nil
}

// cloneBranch 按分支克隆检出（远端源）。
func cloneBranch(source, branch string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mooth-upstream-*")
	if err != nil {
		return "", nil, err
	}
	if out, err := runGitNoC("clone", "-q", "--depth", "1", "--branch", branch, source, dir); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("克隆上游分支 %s 失败: %w\n%s", branch, err, out)
	}
	return dir, func() { os.RemoveAll(dir) }, nil
}
