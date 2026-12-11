package modver

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// Canonical 返回去掉 v 前缀的版本号（输入应为合法三段版本）。
func Canonical(version string) string {
	if len(version) > 0 && version[0] == 'v' {
		return version[1:]
	}
	return version
}

// IsValid 判断是否为合法版本号：自带正则过形态，再以 semver.IsValid 复核语义。
func IsValid(version string) bool {
	if !versionRe.MatchString(version) {
		return false
	}
	return semver.IsValid("v" + version)
}

// Compare 以语义化版本序比较两个版本号（非字典序）：a<b 为 -1，相等为 0，a>b 为 1。
func Compare(a, b string) int {
	return semver.Compare("v"+a, "v"+b)
}

// IsPrerelease 判断版本号是否为预发布版（含 - 预发布段）。
func IsPrerelease(version string) bool {
	return semver.Prerelease("v"+version) != ""
}

// Major 返回版本号的主版本号数字；非法版本返回 -1。
func Major(version string) int {
	if !IsValid(version) {
		return -1
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(semver.Major("v"+version), "v"))
	return n
}

// Latest 返回版本列表中最新的正式版（排除预发布），无则返回空串。
func Latest(versions []string) string {
	best := ""
	for _, v := range versions {
		if !IsValid(v) || IsPrerelease(v) {
			continue
		}
		if best == "" || Compare(v, best) > 0 {
			best = v
		}
	}
	return best
}

// LatestAll 返回版本列表中的最大值（含预发布——预发布版也是已发布事实），
// 无合法版本返回空串。
func LatestAll(versions []string) string {
	best := ""
	for _, v := range versions {
		if !IsValid(v) {
			continue
		}
		if best == "" || Compare(v, best) > 0 {
			best = v
		}
	}
	return best
}

// Since 返回版本列表中严格晚于 version 的正式版，按升序排列。
func Since(versions []string, version string) []string {
	var stable []string
	for _, v := range versions {
		if IsValid(v) && !IsPrerelease(v) && Compare(v, version) > 0 {
			stable = append(stable, v)
		}
	}
	// 升序输出（插入排序，版本列表规模小）
	for i := 1; i < len(stable); i++ {
		for j := i; j > 0 && Compare(stable[j], stable[j-1]) < 0; j-- {
			stable[j], stable[j-1] = stable[j-1], stable[j]
		}
	}
	return stable
}

// BumpKind 判定从 prev 到 next 的变更分级：major / minor / patch。
func BumpKind(prev, next string) string {
	pm := Major(prev)
	nm := Major(next)
	if nm != pm {
		return "major"
	}
	if compareMinor(next) != compareMinor(prev) {
		return "minor"
	}
	return "patch"
}

// compareMinor 返回主版本号放大 1000 倍加次版本号的整数，用于 minor 级比较。
func compareMinor(version string) int {
	minor := strings.SplitN(strings.TrimPrefix(semver.MajorMinor("v"+version), "v"), ".", 2)[1]
	m, _ := strconv.Atoi(minor)
	return Major(version)*1000 + m
}

// Next 按变更分级（bump ∈ patch|minor|major）从 prev 推出下一版本号。
func Next(prev, bump string) (string, error) {
	if !IsValid(prev) {
		return "", fmt.Errorf("非法当前版本 %q", prev)
	}
	switch bump {
	case "patch":
		return bumpPatch(prev, 1), nil
	case "minor":
		return bumpMinor(prev, 1), nil
	case "major":
		return strconv.Itoa(Major(prev)+1) + ".0.0", nil
	default:
		return "", fmt.Errorf("非法变更分级 %q：期望 patch / minor / major", bump)
	}
}

// bumpPatch 返回 patch 段加 delta 的版本号。
func bumpPatch(version string, delta int) string {
	parts := splitVersion(version)
	return parts[0] + "." + parts[1] + "." + strconv.Itoa(atoi(parts[2])+delta)
}

// bumpMinor 返回 minor 段加 delta、patch 段归零的版本号。
func bumpMinor(version string, delta int) string {
	parts := splitVersion(version)
	return parts[0] + "." + strconv.Itoa(atoi(parts[1])+delta) + ".0"
}

// splitVersion 按点切分版本号三段（主.次.补丁）。
func splitVersion(version string) []string {
	return strings.SplitN(Canonical(version), ".", 3)
}

// atoi 宽松转整数（仅用于已过形态校验的版本段）。
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// CheckBump 校验从 prevStable 发布 target 是否合规：target 必须是合法版本且
// 严格大于 prevStable；breaking 变更在 1.x 及以后必须升 major（0.x 阶段允许 minor 破坏）。
func CheckBump(prevStable, target string, breaking bool) error {
	if !IsValid(prevStable) {
		return fmt.Errorf("非法当前稳定版本 %q", prevStable)
	}
	if !IsValid(target) {
		return fmt.Errorf("非法目标版本 %q", target)
	}
	if Compare(target, prevStable) <= 0 {
		return fmt.Errorf("目标版本 %q 必须大于当前版本 %q", target, prevStable)
	}
	if !breaking {
		return nil
	}
	switch BumpKind(prevStable, target) {
	case "major":
		return nil
	case "minor":
		if Major(prevStable) == 0 {
			return nil
		}
		return errors.New("破坏性变更必须升 major 版本")
	default:
		return errors.New("破坏性变更不允许仅升 patch 版本")
	}
}
