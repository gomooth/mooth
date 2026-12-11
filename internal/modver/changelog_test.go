package modver

import (
	"strings"
	"testing"
)

const changelogSample = `# Changelog

## 未发布

### 修复

- 修一件事

## 0.1.0（2026-01-01）

### 新增

- 功能 A
- 功能 B

### 修复

- 修一个 bug

## 0.2.0

### 新增

- 老功能
`

func TestParseChangelog(t *testing.T) {
	rs, err := ParseChangelog([]byte(changelogSample))
	if err != nil {
		t.Fatalf("ParseChangelog 报错: %v", err)
	}
	if len(rs) != 3 {
		t.Fatalf("解析出 %d 个 Release, 期望 3", len(rs))
	}
	if rs[0].Version != UnreleasedTitle || rs[0].Date != "" {
		t.Fatalf("首节 = %q/%q, 期望 未发布/空日期", rs[0].Version, rs[0].Date)
	}
	if rs[1].Version != "0.1.0" || rs[1].Date != "2026-01-01" {
		t.Fatalf("第二节 = %q/%q, 期望 0.1.0/2026-01-01", rs[1].Version, rs[1].Date)
	}
	if len(rs[1].Sections) != 2 {
		t.Fatalf("0.1.0 小节数 = %d, 期望 2", len(rs[1].Sections))
	}
	if rs[1].Sections[0].Title != "新增" || len(rs[1].Sections[0].Items) != 2 ||
		rs[1].Sections[0].Items[0] != "功能 A" || rs[1].Sections[0].Items[1] != "功能 B" {
		t.Fatalf("0.1.0 首小节 = %+v, 期望 新增[功能 A,功能 B]", rs[1].Sections[0])
	}
	if rs[1].Sections[1].Title != "修复" || len(rs[1].Sections[1].Items) != 1 ||
		rs[1].Sections[1].Items[0] != "修一个 bug" {
		t.Fatalf("0.1.0 次小节 = %+v, 期望 修复[修一个 bug]", rs[1].Sections[1])
	}
	if rs[2].Version != "0.2.0" || rs[2].Date != "" {
		t.Fatalf("第三节 = %q/%q, 期望 0.2.0/空日期", rs[2].Version, rs[2].Date)
	}
	if n := rs[1].ItemCount(); n != 3 {
		t.Fatalf("0.1.0 ItemCount = %d, 期望 3", n)
	}
	if u := UnreleasedSection(rs); u == nil || len(u.Sections) == 0 || u.Sections[0].Items[0] != "修一件事" {
		t.Fatalf("UnreleasedSection = %+v, 期望含条目 修一件事", u)
	}
	if u := UnreleasedSection(rs[1:]); u != nil {
		t.Fatalf("无未发布节时 UnreleasedSection = %+v, 期望 nil", u)
	}
}

const changelogFlat = `# Changelog

## 未发布

- 直挂条目一
- 直挂条目二

## 0.1.0（2026-01-01）

- 老条目
`

func TestParseChangelogFlatItems(t *testing.T) {
	rs, err := ParseChangelog([]byte(changelogFlat))
	if err != nil {
		t.Fatalf("ParseChangelog(平铺) 报错: %v", err)
	}
	if len(rs) != 2 {
		t.Fatalf("解析出 %d 个 Release, 期望 2", len(rs))
	}
	for i, wantItems := range [][]string{{"直挂条目一", "直挂条目二"}, {"老条目"}} {
		if len(rs[i].Sections) != 1 || rs[i].Sections[0].Title != "" {
			t.Fatalf("第 %d 节 Sections = %+v, 期望单个空题小节", i, rs[i].Sections)
		}
		if strings.Join(rs[i].Sections[0].Items, "|") != strings.Join(wantItems, "|") {
			t.Fatalf("第 %d 节条目 = %v, 期望 %v", i, rs[i].Sections[0].Items, wantItems)
		}
	}
	if n := rs[0].ItemCount(); n != 2 {
		t.Fatalf("未发布 ItemCount = %d, 期望 2", n)
	}
}

func TestParseChangelogMixedForms(t *testing.T) {
	doc := "# Changelog\n\n## 未发布\n\n- 平铺条目\n\n## 0.1.0\n\n### 新增\n\n- 小节条目\n"
	rs, err := ParseChangelog([]byte(doc))
	if err != nil {
		t.Fatalf("ParseChangelog(混合) 报错: %v", err)
	}
	if len(rs) != 2 || rs[0].Sections[0].Title != "" || rs[0].Sections[0].Items[0] != "平铺条目" {
		t.Fatalf("未发布节 = %+v, 期望平铺空题小节", rs[0])
	}
	if rs[1].Sections[0].Title != "新增" || rs[1].Sections[0].Items[0] != "小节条目" {
		t.Fatalf("0.1.0 节 = %+v, 期望 新增[小节条目]", rs[1].Sections)
	}
}

func TestArchiveFlatRoundtrip(t *testing.T) {
	out, err := Archive([]byte(changelogFlat), "0.2.0", "2026-12-11")
	if err != nil {
		t.Fatalf("Archive(平铺) 报错: %v", err)
	}
	rs, err := ParseChangelog(out)
	if err != nil {
		t.Fatalf("归档结果解析报错: %v", err)
	}
	if len(rs) != 3 {
		t.Fatalf("归档后 %d 个 Release, 期望 3", len(rs))
	}
	if rs[0].Version != UnreleasedTitle || rs[0].ItemCount() != 0 {
		t.Fatalf("归档后首节 = %q/%d 条, 期望空未发布节", rs[0].Version, rs[0].ItemCount())
	}
	if rs[1].Version != "0.2.0" || rs[1].Sections[0].Title != "" ||
		strings.Join(rs[1].Sections[0].Items, "|") != "直挂条目一|直挂条目二" {
		t.Fatalf("归档后第二节 = %+v, 期望 0.2.0 平铺两条", rs[1])
	}
	if rs[2].Version != "0.1.0" || strings.Join(rs[2].Sections[0].Items, "|") != "老条目" {
		t.Fatalf("归档后第三节 = %+v, 期望 0.1.0 平铺 老条目", rs[2])
	}
}

func TestRenderReleaseImplicitSection(t *testing.T) {
	out := RenderRelease(Release{Version: "0.2.0", Sections: []Section{{Items: []string{"直挂条目"}}}})
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "    ") {
			t.Fatalf("RenderRelease(空题小节) 不应输出小节标题行: %q", out)
		}
	}
	if !strings.Contains(out, "    - 直挂条目\n") {
		t.Fatalf("RenderRelease(空题小节) 缺四格缩进条目: %q", out)
	}
}

func TestParseChangelogCRLFAndNoFinalNewline(t *testing.T) {
	crlf := strings.ReplaceAll(strings.TrimSuffix(changelogSample, "\n"), "\n", "\r\n")
	want, err := ParseChangelog([]byte(changelogSample))
	if err != nil {
		t.Fatalf("ParseChangelog 报错: %v", err)
	}
	got, err := ParseChangelog([]byte(crlf))
	if err != nil {
		t.Fatalf("ParseChangelog(CRLF) 报错: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("CRLF 解析出 %d 个 Release, 期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Version != want[i].Version || got[i].Date != want[i].Date ||
			len(got[i].Sections) != len(want[i].Sections) {
			t.Fatalf("CRLF 第 %d 节 = %+v, 期望 %+v", i, got[i], want[i])
		}
		for j := range want[i].Sections {
			if got[i].Sections[j].Title != want[i].Sections[j].Title ||
				strings.Join(got[i].Sections[j].Items, "|") != strings.Join(want[i].Sections[j].Items, "|") {
				t.Fatalf("CRLF 第 %d 节小节 %d = %+v, 期望 %+v", i, j, got[i].Sections[j], want[i].Sections[j])
			}
		}
	}
}

func TestParseChangelogRejectsInvalidTitle(t *testing.T) {
	if _, err := ParseChangelog([]byte("# Changelog\n\n## 0.1\n\n- 条目\n")); err == nil {
		t.Fatalf("非法二级标题 0.1 未报错")
	}
	rs, err := ParseChangelog([]byte("# Changelog\n\n无二级标题的普通文本\n"))
	if err != nil || rs == nil || len(rs) != 0 {
		t.Fatalf("无二级标题 = (%v, %v), 期望 (空切片, nil)", rs, err)
	}
}

func TestArchive(t *testing.T) {
	out, err := Archive([]byte(changelogSample), "0.2.0", "2026-12-11")
	if err != nil {
		t.Fatalf("Archive 报错: %v", err)
	}
	rs, err := ParseChangelog(out)
	if err != nil {
		t.Fatalf("归档结果解析报错: %v", err)
	}
	if len(rs) != 4 {
		t.Fatalf("归档后 %d 个 Release, 期望 4", len(rs))
	}
	if rs[0].Version != UnreleasedTitle || rs[0].ItemCount() != 0 {
		t.Fatalf("归档后首节 = %q/%d 条, 期望空未发布节", rs[0].Version, rs[0].ItemCount())
	}
	if rs[1].Version != "0.2.0" || rs[1].Date != "2026-12-11" || rs[1].ItemCount() != 1 ||
		rs[1].Sections[0].Items[0] != "修一件事" {
		t.Fatalf("归档后第二节 = %+v, 期望 0.2.0/2026-12-11 含 修一件事", rs[1])
	}
	if rs[2].Version != "0.1.0" || rs[3].Version != "0.2.0" {
		t.Fatalf("归档后后续节 = %q,%q, 期望 0.1.0,0.2.0", rs[2].Version, rs[3].Version)
	}
	// 原 0.1.0 节文本逐字节保留
	s := string(out)
	old := "## 0.1.0（2026-01-01）"
	i := strings.Index(s, "## 0.2.0（2026-12-11）")
	j := strings.Index(s, "## 0.2.0\n")
	if i < 0 || j < 0 || j < i || !strings.Contains(s[i:j], old) {
		t.Fatalf("归档输出未保留原 0.1.0 节: %s", s)
	}
	if strings.Contains(s[:i], "\r") {
		t.Fatalf("归档输出不应含 CR")
	}
}

func TestArchiveRequiresUnreleasedItems(t *testing.T) {
	// 无未发布节
	if _, err := Archive([]byte("# Changelog\n\n## 0.1.0\n\n- 条目\n"), "0.2.0", "2026-12-11"); err == nil {
		t.Fatalf("无未发布节未报错")
	}
	// 未发布节只有空小节
	doc := "# Changelog\n\n## 未发布\n\n### 新增\n\n## 0.1.0\n\n- 条目\n"
	if _, err := Archive([]byte(doc), "0.2.0", "2026-12-11"); err == nil {
		t.Fatalf("未发布节无条目未报错")
	}
}

func TestRenderRelease(t *testing.T) {
	r := Release{
		Version: "0.2.0",
		Date:    "2026-12-11",
		Sections: []Section{
			{Title: BreakingSection, Items: []string{"登录改为双 token"}},
			{Title: "新增", Items: []string{"支持刷新"}},
		},
	}
	out := RenderRelease(r)
	if !strings.Contains(out, "0.2.0（2026-12-11）") {
		t.Fatalf("RenderRelease 缺版本行: %s", out)
	}
	if !strings.Contains(out, "\n  "+BreakingSection+"\n") {
		t.Fatalf("RenderRelease 缺两格缩进小节标题: %s", out)
	}
	if !strings.Contains(out, "\n    - 登录改为双 token\n") {
		t.Fatalf("RenderRelease 缺四格缩进条目: %s", out)
	}
	if !strings.Contains(out, "支持刷新") || !strings.Contains(out, "  新增\n") {
		t.Fatalf("RenderRelease 缺小节 新增/条目: %s", out)
	}
}

// TestParseChangelogFoldedItems 折行条目：续行追加到上一个条目末尾（空格
// 拼接），不静默丢弃——真实 CHANGELOG 有折行写法，丢半句话就是丢事实。
func TestParseChangelogFoldedItems(t *testing.T) {
	doc := "# 变更记录\n\n" +
		"## 未发布\n\n" +
		"### 变更\n" +
		"- 模型 Thing 新增 Extra 字段\n" +
		"  同时补齐组合索引（迁移说明含回填脚本，\n" +
		"  先回填后建索引）\n" +
		"- 第二条完整条目\n\n" +
		"## 0.1.0（2026-01-01）\n\n" +
		"### 变更\n\n" +
		"- 旧条目\n"
	rs, err := ParseChangelog([]byte(doc))
	if err != nil {
		t.Fatalf("ParseChangelog 报错: %v", err)
	}
	unrel := UnreleasedSection(rs)
	if unrel == nil {
		t.Fatal("应有未发布节")
	}
	if unrel.ItemCount() != 2 {
		t.Fatalf("未发布节应 2 条（续行不另计条目）: %d", unrel.ItemCount())
	}
	first := unrel.Sections[0].Items[0]
	if want := "模型 Thing 新增 Extra 字段 同时补齐组合索引（迁移说明含回填脚本， 先回填后建索引）"; first != want {
		t.Fatalf("折行条目拼接不符:\n got  %q\n want %q", first, want)
	}
	if unrel.Sections[0].Items[1] != "第二条完整条目" {
		t.Fatalf("后续条目不应被续行污染: %q", unrel.Sections[0].Items[1])
	}
}

// TestArchiveFoldedRoundtrip 折行条目的归档往返：归档后条目保留全句。
func TestArchiveFoldedRoundtrip(t *testing.T) {
	doc := "# 变更记录\n\n" +
		"## 未发布\n\n" +
		"- 修一件事\n" +
		"  涉及两个子模块\n\n" +
		"## 0.1.0（2026-01-01）\n\n" +
		"- 旧条目\n"
	out, err := Archive([]byte(doc), "0.2.0", "2026-12-11")
	if err != nil {
		t.Fatalf("Archive 报错: %v", err)
	}
	rs, err := ParseChangelog(out)
	if err != nil {
		t.Fatalf("归档结果解析报错: %v", err)
	}
	var archived *Release
	for i := range rs {
		if rs[i].Version == "0.2.0" {
			archived = &rs[i]
		}
	}
	if archived == nil || archived.ItemCount() != 1 ||
		archived.Sections[0].Items[0] != "修一件事 涉及两个子模块" {
		t.Fatalf("归档后 0.2.0 节应保留折行全句: %+v", archived)
	}
}

// TestArchiveLastSectionNoFinalNewline 末节且文件末尾无换行：最后一行条目
// 不落在节边界之外（归档不误判「没有任何条目」）。
func TestArchiveLastSectionNoFinalNewline(t *testing.T) {
	doc := "# 变更记录\n\n## 未发布\n\n- 首条\n- 次条"
	out, err := Archive([]byte(doc), "0.2.0", "2026-06-01")
	if err != nil {
		t.Fatalf("末节无尾换行应归档成功: %v", err)
	}
	rs, err := ParseChangelog(out)
	if err != nil {
		t.Fatalf("归档结果解析报错: %v", err)
	}
	if len(rs) < 2 || rs[0].Version != UnreleasedTitle || rs[0].ItemCount() != 0 {
		t.Fatalf("归档后应重建空未发布节: %+v", rs)
	}
	var archived *Release
	for i := range rs {
		if rs[i].Version == "0.2.0" {
			archived = &rs[i]
		}
	}
	if archived == nil || archived.ItemCount() != 2 {
		t.Fatalf("归档后 0.2.0 节应含全部 2 条: %+v", archived)
	}
}

// TestParseChangelogContinuationOnlyIndented 续行规则收窄：只有缩进行
// （空格/tab 开头）并入上一条目；顶格的非空非标题行（四级标题、水平
// 分隔线、独立备注段）不并入也不报错——原样留在文件里、不污染条目。
func TestParseChangelogContinuationOnlyIndented(t *testing.T) {
	doc := "# 变更记录\n\n" +
		"## 未发布\n\n" +
		"### 变更\n" +
		"- 条目首句\n" +
		"  缩进续行并入\n" +
		"#### 四级标题顶格\n" +
		"---\n" +
		"顶格备注段独立成段\n" +
		"- 第二条\n\n" +
		"## 0.1.0（2026-01-01）\n\n- 旧条目\n"
	rs, err := ParseChangelog([]byte(doc))
	if err != nil {
		t.Fatalf("顶格非标题行不应报错: %v", err)
	}
	unrel := UnreleasedSection(rs)
	if unrel == nil || unrel.ItemCount() != 2 {
		t.Fatalf("未发布节应恰 2 条: %+v", unrel)
	}
	if first := unrel.Sections[0].Items[0]; first != "条目首句 缩进续行并入" {
		t.Fatalf("缩进续行应并入上一条目: %q", first)
	}
	for _, item := range unrel.Sections[0].Items {
		for _, banned := range []string{"四级标题", "分隔", "---", "备注段"} {
			if strings.Contains(item, banned) {
				t.Fatalf("顶格行不应并入条目（%q 出现在 %q）", banned, item)
			}
		}
	}
}

// TestArchiveContinuationOnlyIndented 归档侧同口径：顶格非标题行不并入
// 条目，且原样保留在归档后的文件里（parseSections 与 ParseChangelog 一致）。
func TestArchiveContinuationOnlyIndented(t *testing.T) {
	doc := "# 变更记录\n\n" +
		"## 未发布\n\n" +
		"- 条目首句\n" +
		"  缩进续行并入\n" +
		"#### 四级标题\n" +
		"---\n\n" +
		"## 0.1.0（2026-01-01）\n\n- 旧条目\n"
	out, err := Archive([]byte(doc), "0.2.0", "2026-06-01")
	if err != nil {
		t.Fatalf("含顶格非标题行应归档成功: %v", err)
	}
	for _, want := range []string{"#### 四级标题", "---"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("归档后文件应原样保留 %q:\n%s", want, out)
		}
	}
	rs, err := ParseChangelog(out)
	if err != nil {
		t.Fatalf("归档结果解析报错: %v", err)
	}
	for _, r := range rs {
		if r.Version != "0.2.0" {
			continue
		}
		if r.ItemCount() != 1 || r.Sections[0].Items[0] != "条目首句 缩进续行并入" {
			t.Fatalf("归档节条目不符: %+v", r)
		}
	}
}
