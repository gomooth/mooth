package relmod

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/marketmod"
	"github.com/gomooth/mooth/internal/modver"
)

// writeRelease 写盘发布，次序固定：读两文件原文留底 → 写声明（version 行
// 推进）→ Archive 归档变更记录 → 单提交 → 附注 tag。
//
// 失败恢复分界：
//   - 声明或变更记录写失败、提交失败：两文件按原文写回（并 reset 出暂存区），
//     报「未发布，已恢复原状」；
//   - 提交成功而打 tag 失败：不自动回退，报错给出新提交短 sha 与两条命令
//     （补打 tag / 撤回提交），由人裁决。
func writeRelease(opts Options, plan *Plan) error {
	root := opts.MarketRoot
	relDecl := "modules/" + opts.Name + "/" + addmod.ModuleMarkFile
	relChangelog := "modules/" + opts.Name + "/" + modver.ChangelogFile
	declPath := filepath.Join(root, filepath.FromSlash(relDecl))
	clPath := filepath.Join(root, filepath.FromSlash(relChangelog))

	declOrig, err := os.ReadFile(declPath)
	if err != nil {
		return fmt.Errorf("读模块声明失败: %w", err)
	}
	clOrig, err := os.ReadFile(clPath)
	if err != nil {
		return fmt.Errorf("读变更记录失败: %w", err)
	}
	restore := func(cause error) error {
		if rerr := restoreFiles(declPath, declOrig, clPath, clOrig); rerr != nil {
			return fmt.Errorf("未发布，恢复原状也失败（%s）: %w（恢复失败: %v）", root, cause, rerr)
		}
		return fmt.Errorf("未发布，已恢复原状: %w", cause)
	}

	// 1 写声明：version 行推进（注释原样保留）
	declNew, err := bumpDeclarationVersion(declOrig, plan.Version)
	if err != nil {
		return restore(err)
	}
	if err := os.WriteFile(declPath, declNew, 0o644); err != nil {
		return restore(err)
	}

	// 2 归档变更记录：「未发布」→「版本（日期）」，上方重建空「未发布」节
	clNew, err := modver.Archive(clOrig, plan.Version, opts.today())
	if err != nil {
		return restore(err)
	}
	if err := os.WriteFile(clPath, clNew, 0o644); err != nil {
		return restore(err)
	}

	// 3 单提交：新文件显式列出（CHANGELOG 可能尚未被跟踪）；已跟踪修改由
	// add -u 捕获——两路径重复 add 无害。
	committed, err := marketmod.CommitPaths(root, CommitMessage(opts.Name, plan.Version),
		[]string{relChangelog, relDecl})
	if err != nil || !committed {
		if err == nil {
			err = fmt.Errorf("没有可提交的变更（异常形态——发布前置检查已确认子树有变更）")
		}
		return restore(err)
	}

	// 4 附注 tag：失败不回退，给出补救指引
	tag := modver.Tag(opts.Name, plan.Version)
	msg := TagMessage(opts.Name, plan.Version, plan.Baseline)
	if err := marketmod.TagAnnotated(root, tag, msg); err != nil {
		return tagFailure(root, tag, opts.Name, plan.Version, err)
	}
	return nil
}

// tagFailure 打 tag 失败的补救指引：提交保留，给出短 sha 与两条命令
// （message 不照抄原文——含换行的多行文案不进命令行，指向 TagMessage 输出）。
func tagFailure(root, tag, name, version string, cause error) error {
	sha, err := marketmod.HeadSHA(root)
	if err != nil {
		return fmt.Errorf("打 tag 失败且取新提交 sha 也失败: %w（原因: %v）", err, cause)
	}
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	return fmt.Errorf("提交 %s 已完成但打 tag %s 失败（未回退，可二选一）:\n"+
		"  补打 tag: git tag -a %s %s（附注 message 以 TagMessage(%q, %q, <基线 sha>) 的输出为准）\n"+
		"  撤回提交: git reset --hard HEAD~1\n"+
		"原因: %w", short, tag, tag, short, name, version, cause)
}

// restoreFiles 两文件按原文写回并把暂存区退回（unstage，不动工作树内容）。
func restoreFiles(declPath string, declOrig []byte, clPath string, clOrig []byte) error {
	if err := os.WriteFile(declPath, declOrig, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(clPath, clOrig, 0o644); err != nil {
		return err
	}
	return exec.Command("git", "-C", filepath.Dir(declPath), "reset", "--quiet").Run()
}

// bumpDeclarationVersion 声明 version 行推进：已有 version 键整行替换
// （行尾注释保值），否则插到 name 行之后；注释与其它行原样保留。
func bumpDeclarationVersion(decl []byte, version string) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(string(decl), "\r\n", "\n"), "\n")
	newLine := fmt.Sprintf("version = %q", version)
	replaced, nameIdx := false, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "version") && strings.Contains(trimmed, "=") && !replaced:
			if !isBareKey(trimmed, "version") {
				continue // version_info 等同前缀键不受影响
			}
			if comment, ok := trailingComment(trimmed); ok {
				lines[i] = newLine + " " + comment // 行尾注释保值
			} else {
				lines[i] = newLine
			}
			replaced = true
		case isBareKey(trimmed, "name") && nameIdx < 0:
			nameIdx = i
		}
	}
	if replaced {
		return []byte(strings.Join(lines, "\n")), nil
	}
	if nameIdx < 0 {
		return nil, fmt.Errorf("模块声明缺 name 键，无法插入 version 行")
	}
	out := append([]string{}, lines[:nameIdx+1]...)
	out = append(out, newLine)
	out = append(out, lines[nameIdx+1:]...)
	return []byte(strings.Join(out, "\n")), nil
}

// isBareKey 行是否为指定裸键赋值（排除 message/versioned 这类同前缀键）。
func isBareKey(line, key string) bool {
	rest := strings.TrimPrefix(line, key)
	return len(rest) > 0 && (rest[0] == '=' || rest[0] == ' ')
}

// trailingComment 取赋值行的行尾注释（含 # 起始，原样返回）；无注释返回假。
// 简单形态约定：值不用引号内 #（版本号/日期不含 #，此约定安全）。
func trailingComment(line string) (string, bool) {
	// 跳过引号内的 #：先剥掉成对引号段再找 #
	inQuote := false
	for i, r := range line {
		switch {
		case r == '"':
			inQuote = !inQuote
		case r == '#' && !inQuote:
			return line[i:], true
		}
	}
	return "", false
}
