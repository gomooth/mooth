package tmplup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// templateChangelogFile 模板仓变更记录的约定文件名。它是项目权威文件，不
// 随升级送达使用者仓；其对使用者的价值经升级报告的「上游变更说明」送达：
// 解析上游树的变更记录、对照装时基线树算出增量，概览打印在报告头部
// （破坏性变更逐条列出），全文落盘留痕。
const templateChangelogFile = "CHANGELOG.md"

// templateUnreleased 模板变更记录「未发布」节的版本占位（无日期）。
const templateUnreleased = "未发布"

// templateBreakingSection 模板变更记录破坏性变更小节的标题文本（概览里
// 单列的小节）。
const templateBreakingSection = "破坏性变更"

// ChangelogSection 模板变更记录的一个分类小节：标题与条目列表。条目直挂
// 版本节（前面没有 ### 小节标题）时归入空题小节。
type ChangelogSection struct {
	Title string
	Items []string
}

// ChangelogRelease 模板变更记录的一个版本节：版本、日期与分类小节。版本号
// 不带 v 前缀存放；未发布节的 Version 为 templateUnreleased、Date 为空。
type ChangelogRelease struct {
	Version  string
	Date     string
	Sections []ChangelogSection
}

// templateVersionRe 版本节二级标题形态：`## v<semver>`，日期（全角括号包
// YYYY-MM-DD）可缺省。
var templateVersionRe = regexp.MustCompile(`^## v(\d+\.\d+\.\d+)(?:（(\d{4}-\d{2}-\d{2})）)?\s*$`)

// ParseTemplateChangelog 解析模板仓变更记录：二级标题只认 `## v<semver>
// （YYYY-MM-DD）`（日期可缺省）与 `## 未发布`；三级标题为分类小节；`- ` 行
// 为条目，前面的缩进行是折行续段、并入上一条目。首个版本节前的顶格说明段
// 以及版本节之间的顶格文字，既不是标题也不是条目，忽略。二级标题是其它
// 文本时报错并点名该行。返回按文件顺序排列的版本节。
func ParseTemplateChangelog(data []byte) ([]ChangelogRelease, error) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var rs []ChangelogRelease
	var cur *ChangelogRelease
	var sec *ChangelogSection
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "## "):
			version, date, err := parseTemplateReleaseTitle(strings.TrimSpace(line))
			if err != nil {
				return nil, err
			}
			rs = append(rs, ChangelogRelease{Version: version, Date: date})
			cur = &rs[len(rs)-1]
			sec = nil
		case strings.HasPrefix(line, "### "):
			if cur == nil {
				return nil, fmt.Errorf("分类小节 %q 出现在版本节之前", strings.TrimSpace(line))
			}
			cur.Sections = append(cur.Sections, ChangelogSection{Title: strings.TrimSpace(strings.TrimPrefix(line, "### "))})
			sec = &cur.Sections[len(cur.Sections)-1]
		case strings.HasPrefix(line, "- "):
			if cur == nil {
				return nil, fmt.Errorf("条目 %q 出现在版本节之前", strings.TrimSpace(line))
			}
			// 小节可选：条目直挂版本节时归入隐式空题小节
			if sec == nil {
				cur.Sections = append(cur.Sections, ChangelogSection{})
				sec = &cur.Sections[len(cur.Sections)-1]
			}
			sec.Items = append(sec.Items, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
		default:
			text := strings.TrimSpace(line)
			if text == "" || !isIndentedLine(line) {
				continue // 空行与顶格说明段：不进条目也不报错
			}
			if cur != nil && sec != nil && len(sec.Items) > 0 {
				// 折行续段并入上一条目（条目末尾与续行首之间补一个空格）
				last := len(sec.Items) - 1
				sec.Items[last] += " " + text
			}
		}
	}
	if rs == nil {
		return []ChangelogRelease{}, nil
	}
	return rs, nil
}

// parseTemplateReleaseTitle 解析版本节二级标题：未发布节或带可选日期的
// v 版本节（版本号去 v 前缀存放）；其余文本报错并点名该行。
func parseTemplateReleaseTitle(line string) (version, date string, err error) {
	if line == "## "+templateUnreleased {
		return templateUnreleased, "", nil
	}
	if m := templateVersionRe.FindStringSubmatch(line); m != nil {
		return m[1], m[2], nil
	}
	return "", "", fmt.Errorf("非法的模板变更记录二级标题 %q", line)
}

// isIndentedLine 行是否为缩进行（空格/tab 开头）——折行续段的判定口径。
func isIndentedLine(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// ChangelogDelta 计算上游变更记录的增量：target 版本节中标题（版本号——
// 日期可能被编辑，不作比对依据）不在 base 版本集合里的，按 target 文件
// 顺序返回。baseData 为 nil（自举没有基线树，或基线树没有变更记录）时只取
// target 首节（最新一版），target 没有版本节则返回空。target 解析失败原样
// 报错；base 解析失败按空基线（全部 target 版本都算新）——基线文件损坏
// 不阻塞升级报告。
func ChangelogDelta(baseData, targetData []byte) ([]ChangelogRelease, error) {
	targetRs, err := ParseTemplateChangelog(targetData)
	if err != nil {
		return nil, err
	}
	if baseData == nil {
		if len(targetRs) == 0 {
			return []ChangelogRelease{}, nil
		}
		return targetRs[:1], nil
	}
	seen := map[string]bool{}
	if baseRs, err := ParseTemplateChangelog(baseData); err == nil {
		for _, r := range baseRs {
			seen[r.Version] = true
		}
	}
	var out []ChangelogRelease
	for _, r := range targetRs {
		if !seen[r.Version] {
			out = append(out, r)
		}
	}
	return out, nil
}

// changelogPointerLine 概览末行的指向文案（预演形态整行替换为指向上游）。
const changelogPointerLine = "  （其余条目全文见落盘报告）\n"

// RenderChangelogDelta 渲染上游变更说明。full=false 是终端概览：逐版一行，
// 破坏性变更小节单列（逐条只列条目标题，见 breakingItemTitle），其余小节
// 只计数，末行指向全文位置；full=true 是落盘全文：全部小节全部条目原样。
// 清单为空返回空串——上游没有增量时报告不留空段。
func RenderChangelogDelta(rs []ChangelogRelease, full bool) string {
	return renderChangelogDelta(rs, full, false)
}

// renderChangelogDelta 渲染内核。noBaseline 为真（自举首跑，没有装时基线
// 可比）时头行改「无基线，仅展示最新一版」：此时的清单恒为最新一版，
// 版本计数头行会让使用者误读成「N 版累积增量」。
func renderChangelogDelta(rs []ChangelogRelease, full, noBaseline bool) string {
	if len(rs) == 0 {
		return ""
	}
	var sb strings.Builder
	writeItems := func(items []string) {
		for _, item := range items {
			sb.WriteString("    - " + item + "\n")
		}
	}
	if noBaseline {
		fmt.Fprintf(&sb, "上游变更说明（无基线，仅展示最新一版）：\n")
	} else {
		fmt.Fprintf(&sb, "上游变更说明（%d 版）：\n", len(rs))
	}
	for _, r := range rs {
		head := "  v" + r.Version
		if r.Version == templateUnreleased {
			head = "  " + r.Version
		}
		if r.Date != "" {
			head += "（" + r.Date + "）"
		}
		sb.WriteString(head + "\n")
		for _, s := range r.Sections {
			// 隐式空题小节没有标题行：概览整节跳过，全文形态只列条目
			if s.Title == "" {
				if full {
					writeItems(s.Items)
				}
				continue
			}
			fmt.Fprintf(&sb, "    %s（%d 条）\n", s.Title, len(s.Items))
			if s.Title == templateBreakingSection && !full {
				for _, item := range s.Items {
					sb.WriteString("    - " + breakingItemTitle(item) + "\n")
				}
				continue
			}
			if full {
				writeItems(s.Items)
			}
		}
	}
	if !full {
		sb.WriteString(changelogPointerLine)
	}
	return sb.String()
}

// breakingItemTitle 破坏性变更条目的标题：`**标题**：正文` 形态取首个
// ** 界定的标题；没有加粗前缀的条目截前 80 字（截断补 …）。
func breakingItemTitle(item string) string {
	if strings.HasPrefix(item, "**") {
		if end := strings.Index(item[2:], "**"); end >= 0 {
			return item[2 : 2+end]
		}
	}
	return truncateHead(item, 80)
}

// truncateHead 截取前 n 个字符（按 rune 计），截断时补省略号。
func truncateHead(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// changelogReport 升级报告的上游变更说明输入：解析上游树的变更记录、对照
// 装时基线树算增量，brief 给终端报告（概览）、full 给落盘报告（全文）。
// 上游树没有变更记录时两者皆空（报告不留空段）；任一步出错降级为一行指路
// 文案，不阻塞升级。baseDir 为空（自举流程）或基线读取失败时按无基线处理
// ——头行标注只随前者：自举首跑显式标注「无基线，仅展示最新一版」，基线
// 树缺变更记录只按空基线算增量、头行维持版本计数。
func changelogReport(baseDir, targetDir string, dryRun bool, ref string) (brief, full string) {
	targetData, err := os.ReadFile(filepath.Join(targetDir, templateChangelogFile))
	if err != nil {
		if os.IsNotExist(err) {
			return "", ""
		}
		return degradedChangelogBrief(err), degradedChangelogBrief(err)
	}
	var baseData []byte
	if baseDir != "" {
		if baseData, err = os.ReadFile(filepath.Join(baseDir, templateChangelogFile)); err != nil {
			baseData = nil
		}
	}
	delta, err := ChangelogDelta(baseData, targetData)
	if err != nil {
		return degradedChangelogBrief(err), degradedChangelogBrief(err)
	}
	noBaseline := baseDir == ""
	brief, full = renderChangelogDelta(delta, false, noBaseline), renderChangelogDelta(delta, true, noBaseline)
	if dryRun {
		// 预演零写盘：指向行改指上游 ref 的 CHANGELOG.md
		brief = strings.ReplaceAll(brief, changelogPointerLine,
			fmt.Sprintf("  （预演不落盘；全文见上游 %s 的 CHANGELOG.md）\n", ref))
	}
	return brief, full
}

// degradedChangelogBrief 变更记录不可用时的降级文案（终端与落盘同一份）。
func degradedChangelogBrief(err error) string {
	return fmt.Sprintf("上游变更说明不可用：%v；请查阅上游 CHANGELOG.md\n", err)
}
