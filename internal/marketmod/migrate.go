// migrate.go 旧布局迁移：市场仓元数据与索引从仓根搬入 .mooth/
// （sync-market 的迁移步骤；Check 只读，不迁移）。
package marketmod

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// gitignoreFile .mooth/ 目录白名单文件落点。
const gitignoreFile = moothpaths.Dir + "/.gitignore"

// gitignoreContent .mooth/ 目录 git 白名单：忽略目录内全部散落物（升级
// 备份等过程产物），仅放行 mooth 自留四件。与 synthmarket 合成夹具同文
// ——两处测试各自钉内容，改一处必红另一处。
const gitignoreContent = "*\n!.gitignore\n!layout\n!index.toml\n!market.toml\n"

// migrateLegacyLayout 旧布局迁移（Sync 在分类通过后、拷贝循环前调用；
// dry-run 不调用。幂等，无旧文件时只做确保）：
//  1. 根 .mooth-market.toml / .mooth-index.toml 搬入 .mooth/（新位已在时
//     只删旧——读侧恒新位优先）；搬运由 Sync 既有的单提交收编
//     （migrationNewPaths 把新落点列入显式 add 清单）
//  2. 元数据 overlay 清单行级改写：.mooth-index.toml 条目换
//     .mooth/index.toml（行尾注释保值），缺 .mooth/.gitignore 条目则在
//     数组收口前补一条；in-memory meta.Overlay 同步更新
//  3. .mooth/.gitignore 缺省时写入白名单五件
//
// .mooth-layout 不归本函数：模板送达 .mooth/layout 走 Copies、仓根旧
// 标记走 Deletions，同一同步内自然换位。
func migrateLegacyLayout(root string, meta *MarketMeta) error {
	if err := moothpaths.MigrateLegacy(root, moothpaths.MetaFile, moothpaths.LegacyMetaFile); err != nil {
		return fmt.Errorf("搬运 %s 失败: %w", moothpaths.LegacyMetaFile, err)
	}
	if err := moothpaths.MigrateLegacy(root, moothpaths.IndexFile, moothpaths.LegacyIndexFile); err != nil {
		return fmt.Errorf("搬运 %s 失败: %w", moothpaths.LegacyIndexFile, err)
	}
	if err := ensureMoothGitignore(root); err != nil {
		return fmt.Errorf("确保 %s 失败: %w", gitignoreFile, err)
	}
	if meta == nil {
		return nil
	}
	_, err := rewriteOverlay(root, meta)
	return err
}

// migrationNewPaths 迁移产生的新落点中、市场仓原未跟踪而今在场者——
// CommitPaths 的 git add -u 捕不到未跟踪新文件，新落点须显式列入 add
// 清单才能收编进同一提交。
func migrationNewPaths(root string, marketSet map[string]bool) []string {
	var out []string
	for _, p := range []string{moothpaths.MetaFile, moothpaths.IndexFile, gitignoreFile} {
		if marketSet[p] {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// rewriteOverlay 元数据 overlay 清单的迁移改写（行级、注释保值——与
// writeMeta 的 baseline 手术同一路数）：引号串整体替换 .mooth-index.toml
// 条目为 .mooth/index.toml；.mooth/.gitignore 条目缺席时在数组收口前
// 插入（带短注释）。内容无变化不落盘。meta.Overlay 随之更新（分类已跑
// 完——本次同步不受影响，下次同步以更新后的清单对拍）。
func rewriteOverlay(root string, meta *MarketMeta) (bool, error) {
	rel, _ := moothpaths.Resolve(root, moothpaths.MetaFile, moothpaths.LegacyMetaFile)
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	src := string(data)

	legacyEntry := strconv.Quote(moothpaths.LegacyIndexFile)
	changed := false
	if strings.Contains(src, legacyEntry) {
		src = strings.ReplaceAll(src, legacyEntry, strconv.Quote(moothpaths.IndexFile))
		changed = true
	}
	gitEntry := strconv.Quote(gitignoreFile)
	if !strings.Contains(src, gitEntry) && !slices.Contains(meta.Overlay, gitignoreFile) {
		var err error
		src, err = appendOverlayEntry(src, gitignoreFile, "# .mooth/ 自留件白名单")
		if err != nil {
			return false, err
		}
		changed = true
	}
	for i, v := range meta.Overlay {
		if v == moothpaths.LegacyIndexFile {
			meta.Overlay[i] = moothpaths.IndexFile
		}
	}
	if !slices.Contains(meta.Overlay, gitignoreFile) {
		meta.Overlay = append(meta.Overlay, gitignoreFile)
	}
	if !changed {
		return false, nil
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte(src), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// appendOverlayEntry 在 overlay 数组收口前插入一条（行级插入，注释跟行；
// 单行数组与多行数组两种排版都处理）。定位失败（缺 overlay = [ 行或数组
// 不闭合）报错中止——改写一律 fail-loud，绝不静默乱插。
func appendOverlayEntry(src, entry, comment string) (string, error) {
	lines := strings.Split(src, "\n")
	open := -1
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "overlay") && strings.Contains(trimmed, "[") {
			open = i
			break
		}
	}
	if open < 0 {
		return "", errors.New("overlay 清单定位失败（缺 overlay = [ 行）——元数据文件异常，中止不改写")
	}
	if close := strings.LastIndex(lines[open], "]"); close >= 0 {
		// 单行数组（含空数组 overlay = []）：拆成多行插入
		head := strings.TrimRight(lines[open][:close], " \t")
		tail := strings.TrimLeft(lines[open][close:], " \t")
		out := make([]string, 0, len(lines)+2)
		out = append(out, lines[:open]...)
		out = append(out, head, "    "+strconv.Quote(entry)+",  "+comment, tail)
		out = append(out, lines[open+1:]...)
		return strings.Join(out, "\n"), nil
	}
	for i := open + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "]") {
			indent := "    "
			if i-1 > open {
				indent = leadingWhitespace(lines[i-1])
			}
			out := make([]string, 0, len(lines)+1)
			out = append(out, lines[:i]...)
			out = append(out, indent+strconv.Quote(entry)+",  "+comment)
			out = append(out, lines[i:]...)
			return strings.Join(out, "\n"), nil
		}
	}
	return "", errors.New("overlay 数组不闭合（缺收口 ]）——元数据文件异常，中止不改写")
}

// leadingWhitespace 行首空白（缩进继承用；全空白行原样返回）。
func leadingWhitespace(line string) string {
	for i, r := range line {
		if r != ' ' && r != '\t' {
			return line[:i]
		}
	}
	return line
}

// ensureMoothGitignore .mooth/.gitignore 缺省时写入白名单五件（已有不覆盖）。
func ensureMoothGitignore(root string) error {
	path := filepath.Join(root, gitignoreFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(gitignoreContent), 0o644)
}
