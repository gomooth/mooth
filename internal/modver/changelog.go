package modver

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ChangelogFile 模块变更记录文件的约定文件名。
const ChangelogFile = "CHANGELOG.md"

// UnreleasedTitle 变更记录中「未发布」节的二级标题文本。
const UnreleasedTitle = "未发布"

// BreakingSection 变更记录中破坏性变更分类小节的标题文本。
const BreakingSection = "破坏性变更"

// Section 变更记录中的一个分类小节：标题与条目列表。
type Section struct {
	Title string
	Items []string
}

// Release 变更记录中的一个发布节：版本、日期与分类小节。
// 未发布节的 Version 为 UnreleasedTitle、Date 为空。
type Release struct {
	Version  string
	Date     string
	Sections []Section
}

// ItemCount 返回该发布节所有小节的条目总数。
func (r Release) ItemCount() int {
	n := 0
	for _, s := range r.Sections {
		n += len(s.Items)
	}
	return n
}

// releaseTitleRe 二级标题形态：`## 未发布` 或 `## <版本>（<YYYY-MM-DD>）`（日期括号可缺省）。
var releaseTitleRe = regexp.MustCompile(`^## (\S+?)(?:（(\d{4}-\d{2}-\d{2})）)?\s*$`)

// ParseChangelog 解析模块变更记录：只认二级标题 `## 未发布` 与
// `## <版本>（<日期>）`（日期括号可缺省），三级标题为分类小节（可选——
// 缺省时 `- ` 条目归入隐式空题小节），`- ` 行为条目。
// 返回按文件顺序排列的发布节；二级标题是其它文本时报错。
func ParseChangelog(data []byte) ([]Release, error) {
	lines := splitLines(data)
	var rs []Release
	var cur *Release
	var sec *Section
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "## "):
			version, date, err := parseReleaseTitle(strings.TrimSpace(line))
			if err != nil {
				return nil, err
			}
			rs = append(rs, Release{Version: version, Date: date})
			cur = &rs[len(rs)-1]
			sec = nil
		case strings.HasPrefix(line, "### "):
			if cur == nil {
				return nil, fmt.Errorf("分类小节 %q 出现在发布节之前", strings.TrimSpace(line))
			}
			cur.Sections = append(cur.Sections, Section{Title: strings.TrimSpace(strings.TrimPrefix(line, "### "))})
			sec = &cur.Sections[len(cur.Sections)-1]
		case strings.HasPrefix(line, "- "):
			if cur == nil {
				return nil, fmt.Errorf("条目 %q 出现在发布节之前", strings.TrimSpace(line))
			}
			// 小节可选：条目直挂版本节时归入隐式空题小节。
			if sec == nil {
				cur.Sections = append(cur.Sections, Section{})
				sec = &cur.Sections[len(cur.Sections)-1]
			}
			sec.Items = append(sec.Items, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
		default:
			// 续行收窄为缩进行（空格/tab 开头——Markdown 折行惯例）：折行条目的
			// 后半句追加到上一个条目末尾（条目末尾与续行首之间按需补一个空格）。
			// 顶格的非空非标题行（四级标题、水平分隔线、独立备注段）不并入也不
			// 报错——原样留在文件里、不进条目。
			if text := strings.TrimSpace(line); text != "" && isIndented(line) &&
				cur != nil && sec != nil && len(sec.Items) > 0 {
				last := len(sec.Items) - 1
				sec.Items[last] = appendContinuation(sec.Items[last], text)
			}
		}
	}
	if rs == nil {
		return []Release{}, nil
	}
	return rs, nil
}

// parseReleaseTitle 解析二级标题：未发布节或带可选日期的版本节；其余文本报错。
func parseReleaseTitle(line string) (version, date string, err error) {
	m := releaseTitleRe.FindStringSubmatch(line)
	if m == nil {
		return "", "", fmt.Errorf("非法的变更记录二级标题 %q", line)
	}
	if m[1] == UnreleasedTitle {
		return UnreleasedTitle, "", nil
	}
	if !IsValid(m[1]) {
		return "", "", fmt.Errorf("非法的变更记录二级标题 %q：%q 不是合法版本号", line, m[1])
	}
	return m[1], m[2], nil
}

// UnreleasedSection 返回发布节列表中的未发布节；不存在返回 nil。
func UnreleasedSection(rs []Release) *Release {
	for i := range rs {
		if rs[i].Version == UnreleasedTitle {
			return &rs[i]
		}
	}
	return nil
}

// Archive 把变更记录中的未发布节归档为指定版本节（标题改名为
// `## <版本>（<日期>）`），并在其上方重建空的 `## 未发布` 节。
// 要求未发布节存在且至少有一条条目；其余内容逐字节保留，输出一律 LF。
func Archive(data []byte, version, date string) ([]byte, error) {
	lines := splitLines(data)
	i := -1
	for k, line := range lines {
		if strings.TrimSpace(line) == "## "+UnreleasedTitle {
			i = k
			break
		}
	}
	if i < 0 {
		return nil, fmt.Errorf("变更记录缺少「## %s」节，无法归档", UnreleasedTitle)
	}
	// 末节边界：默认到文件末尾（含末尾无换行的最后一行）；其后还有二级标题
	// 时截到该标题前。
	j := len(lines)
	for k := i + 1; k < len(lines); k++ {
		if strings.HasPrefix(lines[k], "## ") {
			j = k
			break
		}
	}
	unrel := Release{Sections: parseSections(lines[i+1 : j])}
	if unrel.ItemCount() == 0 {
		return nil, errors.New("「## " + UnreleasedTitle + "」节没有任何条目，无法归档")
	}
	archived := "## " + version
	if date != "" {
		archived += "（" + date + "）"
	}
	var sb strings.Builder
	sb.WriteString(strings.TrimRight(strings.Join(lines[:i], "\n"), "\n"))
	sb.WriteString("\n\n## " + UnreleasedTitle + "\n\n")
	sb.WriteString(archived + "\n\n")
	sb.WriteString(strings.Trim(strings.Join(lines[i+1:j], "\n"), "\n"))
	sb.WriteString("\n\n")
	sb.WriteString(strings.Join(lines[j:], "\n"))
	return []byte(sb.String()), nil
}

// parseSections 按 ParseChangelog 的小节规则解析一段正文，用于归档前的条目校验。
func parseSections(lines []string) []Section {
	var ss []Section
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "### "):
			ss = append(ss, Section{Title: strings.TrimSpace(strings.TrimPrefix(line, "### "))})
		case strings.HasPrefix(line, "- ") && len(ss) > 0:
			s := &ss[len(ss)-1]
			s.Items = append(s.Items, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
		case strings.HasPrefix(line, "- ") && len(ss) == 0:
			// 小节可选：平铺条目归入隐式空题小节。
			ss = append(ss, Section{})
			ss[0].Items = append(ss[0].Items, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
		default:
			// 续行：与 ParseChangelog 同口径——只有缩进行并入上一条目。
			if text := strings.TrimSpace(line); text != "" && isIndented(line) && len(ss) > 0 {
				s := &ss[len(ss)-1]
				if len(s.Items) > 0 {
					s.Items[len(s.Items)-1] = appendContinuation(s.Items[len(s.Items)-1], text)
				}
			}
		}
	}
	return ss
}

// isIndented 行是否为缩进行（空格/tab 开头）——折行续行的判定口径。
func isIndented(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// appendContinuation 把折行条目的续行拼接到条目末尾（条目末尾与续行首之间
// 按需补一个空格）。
func appendContinuation(item, cont string) string {
	if item == "" {
		return cont
	}
	return item + " " + cont
}

// RenderRelease 把一个发布节渲染为预演用缩进文本：版本行、两格缩进小节标题、
// 四格缩进条目；空题小节（平铺形态）不输出小节标题行。
func RenderRelease(r Release) string {
	var sb strings.Builder
	head := r.Version
	if r.Date != "" {
		head += "（" + r.Date + "）"
	}
	sb.WriteString(head + "\n")
	for _, s := range r.Sections {
		if s.Title != "" {
			sb.WriteString("  " + s.Title + "\n")
		}
		for _, item := range s.Items {
			sb.WriteString("    - " + item + "\n")
		}
	}
	return sb.String()
}

// splitLines 把变更记录内容按行切分：先归一 \r\n 为 \n。
func splitLines(data []byte) []string {
	return strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
}
