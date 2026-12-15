// Package tmplup 模板使用者升级通道：三方八象限合并把模板演化送达
// 使用者仓（使用者改动受判脏闸保护）。本文件为装自版本记录——
// 三方合并的 base 锚。
package tmplup

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// OriginFile 装自版本记录（.mooth/origin，仓根相对路径，单值标记无后缀
// ——家族命名规则）。mooth 独占读写：升级成功推进；缺失 = 自举模式信号
// （非错误）。
const OriginFile = moothpaths.OriginFile

// LegacyOriginFile 装自版本记录的旧落点（仓根 .mooth-origin）：读侧双读
// 兜底用，写侧只在成功收尾时清理它。
const LegacyOriginFile = moothpaths.LegacyOriginFile

// Origin 装自版本：SHA 权威（tag 可重打、branch 指针漂移），Ref 为可读
// 标注（tag 名或 branch=<名> 形态）。SHA 记提交——注释 tag 取它指向的提交，
// 不取 tag 对象（tag 对象随 tag 重建而变，提交不变）。
type Origin struct {
	SHA string
	Ref string
}

// ReadOrigin 读装自记录。双读：新落点 .mooth/origin 优先，旧落点
// .mooth-origin 兜底（尚未迁移的既有仓照常可读）。三态：缺失
// (zero,false,nil)——首次使用，调用方走自举；损坏 error（多行/缺前缀/
// 段数不足/sha 非十六进制）——损坏≠缺失，语义分开（对齐 .mooth/layout
// 先例）；合法 (origin,true,nil)。
func ReadOrigin(repoRoot string) (Origin, bool, error) {
	rel, found := moothpaths.Resolve(repoRoot, moothpaths.OriginFile, moothpaths.LegacyOriginFile)
	if !found {
		return Origin{}, false, nil
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if err != nil {
		return Origin{}, true, fmt.Errorf("读 %s 失败: %w", rel, err)
	}
	v := strings.TrimSpace(string(data))
	o, err := parseOrigin(v)
	if err != nil {
		return Origin{}, true, err
	}
	return o, true, nil
}

// parseOrigin 解析并校验单行记录：TEMPLATE_REF <40 位十六进制 sha> <ref>。
func parseOrigin(v string) (Origin, error) {
	bad := func(reason string) (Origin, error) {
		return Origin{}, fmt.Errorf("%s 损坏（%s；应为单行 TEMPLATE_REF <sha> <tag|branch>）", OriginFile, reason)
	}
	if v == "" {
		return bad("空文件")
	}
	if strings.ContainsAny(v, "\r\n") {
		return bad("多行")
	}
	fields := strings.Fields(v)
	if len(fields) != 3 {
		return bad("段数不足")
	}
	if fields[0] != "TEMPLATE_REF" {
		return bad("缺 TEMPLATE_REF 前缀")
	}
	sha := fields[1]
	if len(sha) != 40 || !isHex(sha) {
		return bad("sha 非四十位十六进制")
	}
	ref := fields[2]
	if ref == "" {
		return bad("ref 为空")
	}
	return Origin{SHA: sha, Ref: ref}, nil
}

// isHex 全十六进制字符判定。
func isHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// WriteOrigin 写装自记录（升级成功推进 base）。写新落点 .mooth/origin，
// 成功后清理旧落点 .mooth-origin（写者收尾删旧——该仓的双读兜底随之退役）。
// 零 commit 写入：文件可 gitignore 也可跟踪（内容是仓级状态，推进时机在
// 升级链收尾）。
func WriteOrigin(repoRoot string, o Origin) error {
	if err := os.MkdirAll(filepath.Join(repoRoot, moothpaths.Dir), 0o755); err != nil {
		return err
	}
	line := fmt.Sprintf("TEMPLATE_REF %s %s", o.SHA, o.Ref)
	if err := os.WriteFile(filepath.Join(repoRoot, moothpaths.OriginFile), []byte(line), 0o644); err != nil {
		return err
	}
	return moothpaths.RemoveLegacy(repoRoot, moothpaths.LegacyOriginFile)
}

// LoadTree git 跟踪面逐文件 sha256（斜杠相对路径 → 十六进制）。
// 以 git 索引为准而非磁盘遍历：未跟踪杂物不入对拍（与工作树干净闸咬合
// ——闸保证进入升级时全部改动已提交，跟踪面即完整对拍面）。
func LoadTree(repoRoot string) (map[string]string, error) {
	out, err := runGit(repoRoot, "ls-files")
	if err != nil {
		return nil, fmt.Errorf("读跟踪文件清单失败: %w\n%s", err, out)
	}
	tree := map[string]string{}
	for _, rel := range strings.Split(strings.TrimSpace(out), "\n") {
		if rel == "" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("读跟踪文件 %s 失败: %w", rel, err)
		}
		sum := sha256.Sum256(data)
		tree[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
	}
	return tree, nil
}

// runGit 在 dir 跑 git 子命令，返回合并输出。
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}
