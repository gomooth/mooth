package modver

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// gitEnv 追加禁用 git 终端提示的环境变量：远端需要鉴权而本机没有凭据时，git 会
// 停下等人输入，命令就此挂住；禁用后取不到凭据直接失败（环境变量同名时以最后一个
// 为准，与 addmod/upmod 的处理同款）。
func gitEnv() []string {
	return append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
}

// isLocalDir source 是存在的本地目录时返回 true（版本发现走本地 git 命令分支）。
func isLocalDir(source string) bool {
	fi, err := os.Stat(source)
	return err == nil && fi.IsDir()
}

// Tags 从市场源发现模块已发布的版本列表：去 v 前缀、升序、含预发布版。
// source 是存在的目录时执行 `git -C <目录> tag -l <name>/v*`；否则视为远端
// （URL 或路径引用），执行 `git ls-remote --tags --refs <source> refs/tags/<name>/v*`
// （--refs 排除 peeled `^{}` 行）。
func Tags(source, name string) ([]string, error) {
	var out []byte
	var err error
	if isLocalDir(source) {
		out, err = gitOutput(exec.Command("git", "-C", source, "tag", "-l", name+"/v*"), source)
	} else {
		pattern := "refs/tags/" + name + "/v*"
		out, err = gitOutput(exec.Command("git", "ls-remote", "--tags", "--refs", source, pattern), source)
	}
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, line := range strings.Split(string(out), "\n") {
		// 本地 tag -l 输出 tag 名本身；ls-remote 输出「SHA\tref」两列，取 ref 段
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		ref := fields[len(fields)-1]
		// ls-remote 输出完整 ref 名（refs/tags/<tag>），剥前缀得 tag 名
		ref = strings.TrimPrefix(ref, "refs/tags/")
		if v, ok := ParseTag(name, ref); ok {
			versions = append(versions, v)
		}
		// 非法 ref（非 <name>/v<版本> 形态）静默忽略
	}
	sortVersions(versions)
	return versions, nil
}

// HeadSHA 取市场源当前 HEAD 提交：目录 → rev-parse HEAD；否则
// `git ls-remote <source> HEAD` 取首列。
func HeadSHA(source string) (string, error) {
	if isLocalDir(source) {
		out, err := gitOutput(exec.Command("git", "-C", source, "rev-parse", "HEAD"), source)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	out, err := gitOutput(exec.Command("git", "ls-remote", source, "HEAD"), source)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "", fmt.Errorf("市场源 %s 未返回 HEAD 提交", source)
	}
	return fields[0], nil
}

// Unreleased 判断本地 git 仓 repoRoot 里模块子树 modules/<name> 相对最新正式版
// tag 是否有差异（git diff --quiet <tag> HEAD -- modules/<name>，退出码 1 即有
// 差异）。latest 为空且子树有跟踪文件时视为未发版（true）。
func Unreleased(repoRoot, name, latest string) (bool, error) {
	if latest == "" {
		out, err := gitOutput(exec.Command("git", "-C", repoRoot, "ls-files", "--", "modules/"+name), repoRoot)
		if err != nil {
			return false, err
		}
		return strings.TrimSpace(string(out)) != "", nil
	}
	err := exec.Command("git", "-C", repoRoot, "diff", "--quiet", Tag(name, latest), "HEAD", "--", "modules/"+name).Run()
	if err == nil {
		return false, nil
	}
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return true, nil
	}
	return false, fmt.Errorf("比较模块子树差异失败: %w", err)
}

// gitOutput 运行 git 命令并返回标准输出；失败时报出源与 stderr 摘要。
func gitOutput(cmd *exec.Cmd, source string) ([]byte, error) {
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if ee, ok := err.(*exec.ExitError); ok && strings.TrimSpace(string(ee.Stderr)) != "" {
			detail = strings.TrimSpace(string(ee.Stderr))
		}
		if detail != "" {
			return nil, fmt.Errorf("读取市场源 %s 失败: %w（%s）", source, err, firstLine(detail))
		}
		return nil, fmt.Errorf("读取市场源 %s 失败: %w", source, err)
	}
	return out, nil
}

// firstLine 取文本首行。
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line)
}

// sortVersions 版本升序（含预发布，按语义化版本序）。
func sortVersions(versions []string) {
	sort.Slice(versions, func(i, j int) bool {
		return Compare(versions[i], versions[j]) < 0
	})
}
