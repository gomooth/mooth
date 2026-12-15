package tmplup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// dirtyHintText 判脏清单里模板维护文件的去向提示（行尾追加，前导两个空格
// 与路径分隔）。
const dirtyHintText = "  ← 模板维护文件，勿就地修改——平台规则修正请回流上游，项目约定迁入 .claude/rules/project/"

// dirtyHintSuffix 判脏路径是否带去向提示：平台权威的 .claude 树文件——
// .claude/CLAUDE.md、.claude/rules/ 顶层规则文件、.claude/skills/ 整树。
// 这些是模板维护面，就地修改会在每次升级时判脏，正解是平台规则修正回流
// 上游、项目约定迁入 .claude/rules/project/；其余路径返回空串。
func dirtyHintSuffix(p string) string {
	if OwnershipOf(p) != OwnPlatform {
		return ""
	}
	switch {
	case p == ".claude/CLAUDE.md":
		return dirtyHintText
	case strings.HasPrefix(p, ".claude/rules/"):
		// 顶层规则文件（.claude/rules/<file>）；project/ 子树是项目权威，
		// 已在上面被排除
		if !strings.Contains(strings.TrimPrefix(p, ".claude/rules/"), "/") {
			return dirtyHintText
		}
	case strings.HasPrefix(p, ".claude/skills/"):
		return dirtyHintText
	}
	return ""
}

// writeUpstreamCopies 项目权威且上游本版改过的文件落上游副本：把
// targetDir/<p> 复制到 .mooth/upgrade/upstream/<ts>/<p>（相对路径原样保留，
// 目录按需创建），返回副本目录的绝对路径。同秒同名的目录已存在时依次改用
// <ts>-1、<ts>-2；stale 为空返回空串、不建任何目录。上游目录自带内容为 *
// 的 .gitignore，副本不出现在 git status 里。
func writeUpstreamCopies(repoRoot, targetDir string, stale []string) (string, error) {
	if len(stale) == 0 {
		return "", nil
	}
	if err := moothpaths.EnsureIgnoredDir(repoRoot, moothpaths.UpstreamDir); err != nil {
		return "", err
	}
	root := filepath.Join(repoRoot, filepath.FromSlash(moothpaths.UpstreamDir))
	ts := time.Now().Format("20060102-150405")
	dir := filepath.Join(root, ts)
	for i := 1; ; i++ {
		// 名字可探及即换下一个（stat 出错视同名字未被占用——目录刚建好，
		// 探测不该失败）；循环随 i 递增必然终止
		if _, err := os.Stat(dir); err != nil {
			break
		}
		dir = filepath.Join(root, fmt.Sprintf("%s-%d", ts, i))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for _, p := range stale {
		src := filepath.Join(targetDir, filepath.FromSlash(p))
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := copyFile(src, dst); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// lineDiff 行数差对照（装时基线版 vs 上游版）：git diff --no-index
// --numstat 解析出「+N −M」。有差异时 git 的退出码是 1，属正常结局；取
// 不到文件、二进制（numstat 列为 -）、无输出等一切解析不了的形态一律返回
// 「±?」——这是报告里的对照参考，不是闸，不值得为它打断升级。
func lineDiff(baseDir, targetDir, p string) string {
	if baseDir == "" {
		return "±?" // 无基线树（自举）无从比对；生产路径 stale 为空进不到这里
	}
	var stdout bytes.Buffer
	cmd := exec.Command("git", "diff", "--no-index", "--numstat",
		filepath.Join(baseDir, filepath.FromSlash(p)),
		filepath.Join(targetDir, filepath.FromSlash(p)))
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1 {
			return "±?"
		}
	}
	fields := strings.Fields(strings.TrimSpace(stdout.String()))
	if len(fields) < 2 || fields[0] == "-" || fields[1] == "-" {
		return "±?"
	}
	return "+" + fields[0] + " −" + fields[1]
}

// lineDiffOf stale 文件清单的行数差对照（路径 → 「+N −M」），报告段逐个引用。
func lineDiffOf(baseDir, targetDir string, stale []string) map[string]string {
	out := make(map[string]string, len(stale))
	for _, p := range stale {
		out[p] = lineDiff(baseDir, targetDir, p)
	}
	return out
}

// changelogMigrationHint CHANGELOG.md 迁移提示：CHANGELOG.md 归本项目所有，
// 但本地文件若原样带着基线里的模板版本节标题（升级未收编的旧版本节整段
// 照抄上游），逐行列出并提示可自行删除。判定=baseData 中的版本节标题行
// （## v<semver>，日期可缺省）在 oursData 里字面出现。无重合或任一输入为
// 空时返回空串。
func changelogMigrationHint(oursData, baseData []byte) string {
	if len(oursData) == 0 || len(baseData) == 0 {
		return ""
	}
	ours := string(oursData)
	var kept []string
	for _, line := range strings.Split(strings.ReplaceAll(string(baseData), "\r\n", "\n"), "\n") {
		if !templateVersionRe.MatchString(line) {
			continue
		}
		if heading := strings.TrimSpace(line); strings.Contains(ours, heading) {
			kept = append(kept, heading)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "CHANGELOG.md 归本项目所有；检测到含模板的版本节 %d 个（逐行）：\n", len(kept))
	for _, h := range kept {
		fmt.Fprintf(&sb, "  %s\n", h)
	}
	sb.WriteString("可自行删除\n")
	return sb.String()
}

// changelogHintFor 从盘上读 ours（repoRoot）与装时基线树（baseDir）的变更
// 记录算迁移提示。只在两份都在场时计算：baseDir 为空（自举没有基线树）或
// 任一文件读取失败返回空串——提示是参考信息，不阻塞升级。
func changelogHintFor(repoRoot, baseDir string) string {
	if baseDir == "" {
		return ""
	}
	oursData, err := os.ReadFile(filepath.Join(repoRoot, templateChangelogFile))
	if err != nil {
		return ""
	}
	baseData, err := os.ReadFile(filepath.Join(baseDir, templateChangelogFile))
	if err != nil {
		return ""
	}
	return changelogMigrationHint(oursData, baseData)
}
