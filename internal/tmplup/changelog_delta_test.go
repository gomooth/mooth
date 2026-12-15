package tmplup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// templateChangelogFixture 仿真实模板 CHANGELOG.md 摘录的夹具：首节前的
// 顶格说明段、v0.5.2 版本节（破坏性变更小节含折行条目）、新增小节、未发布节。
const templateChangelogFixture = `# Changelog

本文件记录模板仓对外可见的变更。顶格说明段不是版本节也不是条目。

## v0.5.2（2026-12-11）

版本概述段（顶格文字，忽略）。

### 破坏性变更

- **入参不再做 HTML 实体化**：全局入参过滤器此前以严格策略净化所有请求入参
  现原样入库、原样回显。需要净化的路由改为显式开启
- **登录资格以角色行为准**：经管理端接口创建的超管不再能登录用户端

### 新增

- **协议级请求体上限**：中间件与配置键

## 未发布

- **进行中的变更**：尚未发版
`

// TestParseTemplateChangelog 模板变更记录解析：v 前缀版本节（日期可缺省）、
// 未发布节、### 小节、缩进续行并入条目、破坏性变更小节识别；`## 杂项` 这类
// 非法二级标题报错并点名该行；首节前的顶格说明被忽略。
func TestParseTemplateChangelog(t *testing.T) {
	rs, err := ParseTemplateChangelog([]byte(templateChangelogFixture))
	if err != nil {
		t.Fatalf("解析报错: %v", err)
	}
	if len(rs) != 2 {
		t.Fatalf("应有 2 个版本节, 实得 %d: %+v", len(rs), rs)
	}
	v := rs[0]
	if v.Version != "0.5.2" || v.Date != "2026-12-11" {
		t.Fatalf("版本节应为 0.5.2（2026-12-11）, 实得 %q（%q）", v.Version, v.Date)
	}
	if len(v.Sections) != 2 {
		t.Fatalf("v0.5.2 应有 2 个小节, 实得 %d: %+v", len(v.Sections), v.Sections)
	}
	brk := v.Sections[0]
	if brk.Title != "破坏性变更" {
		t.Fatalf("首个小节应为破坏性变更, 实得 %q", brk.Title)
	}
	if len(brk.Items) != 2 {
		t.Fatalf("破坏性变更应有 2 条, 实得 %d: %+v", len(brk.Items), brk.Items)
	}
	wantFirst := "**入参不再做 HTML 实体化**：全局入参过滤器此前以严格策略净化所有请求入参 现原样入库、原样回显。需要净化的路由改为显式开启"
	if brk.Items[0] != wantFirst {
		t.Fatalf("缩进续行应并入条目（单空格连接）, 实得:\n%q\nwant:\n%q", brk.Items[0], wantFirst)
	}
	if got := v.Sections[1]; got.Title != "新增" || len(got.Items) != 1 {
		t.Fatalf("第二小节应为新增（1 条）, 实得 %+v", got)
	}
	u := rs[1]
	if u.Version != "未发布" || u.Date != "" {
		t.Fatalf("未发布节应无日期, 实得 %q（%q）", u.Version, u.Date)
	}
	if len(u.Sections) != 1 || len(u.Sections[0].Items) != 1 {
		t.Fatalf("未发布节应单小节单条目, 实得 %+v", u)
	}
	// 顶格说明段与版本概述段不进任何条目
	for _, r := range rs {
		for _, s := range r.Sections {
			for _, it := range s.Items {
				if strings.Contains(it, "顶格说明段") || strings.Contains(it, "版本概述段") {
					t.Fatalf("顶格说明不应进条目: %q", it)
				}
			}
		}
	}

	// 日期可缺省的版本节
	rs, err = ParseTemplateChangelog([]byte("## v1.2.3\n\n- 条目\n"))
	if err != nil || len(rs) != 1 || rs[0].Version != "1.2.3" || rs[0].Date != "" {
		t.Fatalf("无日期版本节应解析为 1.2.3（空日期）: %v %+v", err, rs)
	}

	// CRLF 归一：条目直挂版本节（隐式空题小节）也应解析出来
	rs, err = ParseTemplateChangelog([]byte("## v1.0.0（2026-01-02）\r\n\r\n- 条目\r\n"))
	if err != nil || len(rs) != 1 || len(rs[0].Sections) != 1 || len(rs[0].Sections[0].Items) != 1 {
		t.Fatalf("CRLF 应归一解析: %v %+v", err, rs)
	}

	// 非法二级标题：报错并点名该行
	if _, err := ParseTemplateChangelog([]byte("## 杂项\n")); err == nil || !strings.Contains(err.Error(), "## 杂项") {
		t.Fatalf("非法二级标题应报错并点名该行, 实得 %v", err)
	}
}

// TestChangelogDelta 增量计算：base 已有的版本节不再返回、target 新增的
// 按 target 文件顺序返回；无基线（baseData == nil）只取 target 首节；
// target 无新节为空；基线损坏（解析失败）按空基线——全部 target 版本都算新。
func TestChangelogDelta(t *testing.T) {
	base := []byte("## v0.5.0（2026-12-01）\n\n### 修复\n\n- 修一\n\n## v0.5.1（2026-12-05）\n\n### 修复\n\n- 修二\n")
	target := []byte("## v0.5.0（2026-12-01）\n\n### 修复\n\n- 修一\n\n## v0.5.1（2026-12-05）\n\n### 修复\n\n- 修二\n\n## v0.5.2（2026-12-11）\n\n### 破坏性变更\n\n- **新破坏**：说明\n")

	delta, err := ChangelogDelta(base, target)
	if err != nil {
		t.Fatalf("增量计算报错: %v", err)
	}
	if len(delta) != 1 || delta[0].Version != "0.5.2" {
		t.Fatalf("应只返回 v0.5.2, 实得 %+v", delta)
	}

	// 无基线：只取 target 首节（最新一版）
	delta, err = ChangelogDelta(nil, target)
	if err != nil || len(delta) != 1 || delta[0].Version != "0.5.0" {
		t.Fatalf("无基线应只回首节 v0.5.0: %v %+v", err, delta)
	}

	// target 无新节 → 空
	delta, err = ChangelogDelta(target, base)
	if err != nil || len(delta) != 0 {
		t.Fatalf("无新版本节应为空: %v %+v", err, delta)
	}

	// 基线损坏按空基线：全部 target 版本都算新（不阻塞）
	delta, err = ChangelogDelta([]byte("## 杂项\n"), target)
	if err != nil {
		t.Fatalf("基线损坏不应让增量失败: %v", err)
	}
	if len(delta) != 3 {
		t.Fatalf("基线损坏应视全部 target 版本为新, 实得 %d: %+v", len(delta), delta)
	}
}

// TestRenderChangelogDelta 渲染：概览含版本数头行、逐版一行（未发布无日期）、
// 破坏性变更单列计数与条目标题、其余小节只计数不列条目、末行指向全文位置；
// 全文形态含全部条目且不带指向行；空清单渲染为空串。
func TestRenderChangelogDelta(t *testing.T) {
	if got, want := breakingItemTitle("**标题**：正文"), "标题"; got != want {
		t.Fatalf("条目标题应取首个 ** 界定的文本, 实得 %q", got)
	}
	if got, want := breakingItemTitle(strings.Repeat("字", 90)), strings.Repeat("字", 80)+"…"; got != want {
		t.Fatalf("无标题条目应截前 80 字补省略号, 实得长度 %d", len([]rune(got)))
	}

	rs := []ChangelogRelease{
		{Version: "0.5.2", Date: "2026-12-11", Sections: []ChangelogSection{
			{Title: "破坏性变更", Items: []string{
				"**入参不再做 HTML 实体化**：全局入参过滤器此前以严格策略净化所有请求入参（正文不进概览）",
				strings.Repeat("字", 90),
			}},
			{Title: "新增", Items: []string{"**协议级请求体上限**：中间件与配置键"}},
		}},
		{Version: "未发布", Sections: []ChangelogSection{
			{Title: "新增", Items: []string{"**进行中的变更**：尚未发版"}},
		}},
	}
	brief := RenderChangelogDelta(rs, false)
	if !strings.Contains(brief, "上游变更说明（2 版）：") {
		t.Fatalf("概览应有版本数头行:\n%s", brief)
	}
	if !strings.Contains(brief, "\n  v0.5.2（2026-12-11）\n") || !strings.Contains(brief, "\n  未发布\n") {
		t.Fatalf("概览应逐版一行（未发布无日期）:\n%s", brief)
	}
	if !strings.Contains(brief, "    破坏性变更（2 条）\n") {
		t.Fatalf("破坏性变更应单列并计数:\n%s", brief)
	}
	if !strings.Contains(brief, "    - 入参不再做 HTML 实体化\n") {
		t.Fatalf("破坏性条目应只列 **标题**:\n%s", brief)
	}
	if !strings.Contains(brief, "    - "+strings.Repeat("字", 80)+"…\n") {
		t.Fatalf("无标题的破坏性条目应截前 80 字补省略号:\n%s", brief)
	}
	if strings.Contains(brief, "净化所有请求入参（正文不进概览）") || strings.Contains(brief, "协议级请求体上限") {
		t.Fatalf("概览不应含破坏性条目正文与其它小节的条目:\n%s", brief)
	}
	if !strings.Contains(brief, changelogPointerLine) {
		t.Fatalf("概览末行应指向全文位置:\n%s", brief)
	}

	full := RenderChangelogDelta(rs, true)
	for _, want := range []string{"净化所有请求入参（正文不进概览）", "**协议级请求体上限**", "**进行中的变更**"} {
		if !strings.Contains(full, want) {
			t.Fatalf("全文应含条目 %q:\n%s", want, full)
		}
	}
	if strings.Contains(full, changelogPointerLine) {
		t.Fatalf("全文形态不应带概览指向行:\n%s", full)
	}

	if got := RenderChangelogDelta(nil, false); got != "" {
		t.Fatalf("空清单应渲染为空串, 实得 %q", got)
	}
}

// buildUpstreamWithChangelog 两代上游：CHANGELOG.md 两代内容由调用方给，
// 其余为最小平台壳（gen2 只改 internal/a.go）。
func buildUpstreamWithChangelog(t *testing.T, cl1, cl2 string) (up, head1 string) {
	t.Helper()
	up = t.TempDir()
	git(t, up, "init", "-q", "-b", "main")
	mkTree(t, up, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"go.mod":            "module server-api\n\ngo 1.27\n",
		"docs/guide.md":     fiveLineDoc("l4"),
		"internal/a.go":     "package internal\n",
		"CHANGELOG.md":      cl1,
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen1")
	git(t, up, "tag", "v0.1.0")
	head1 = gitHeadOf(t, up)
	mkTree(t, up, map[string]string{
		"internal/a.go": "package internal // v2\n",
		"CHANGELOG.md":  cl2,
	})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen2")
	git(t, up, "tag", "v0.2.0")
	return up, head1
}

// changelogUserRepo 使用者仓：装自 head1，最小平台壳（无 CHANGELOG.md——
// 它是项目权威文件，使用者仓没有就不复活）。
func changelogUserRepo(t *testing.T, head1 string) string {
	t.Helper()
	return buildUserWithOrigin(t, head1, map[string]string{
		".mooth/layout":     "TEMPLATE_LAYOUT_V6",
		".mooth/.gitignore": dotMoothGitignore,
		"docs/guide.md":     fiveLineDoc("l4"),
		"internal/a.go":     "package internal\n",
	})
}

// TestUpgradeDryRunReportShowsChangelogBrief 预演报告在计数行之前展示上游
// 变更说明概览：逐版一行、破坏性变更单列条目标题、其余小节只计数；末行
// 指向上游 <ref> 的 CHANGELOG.md（预演不落盘）；概览全文不进终端、预演
// 不落盘报告。
func TestUpgradeDryRunReportShowsChangelogBrief(t *testing.T) {
	up, head1 := buildUpstreamWithChangelog(t,
		"## v0.1.0（2026-12-01）\n\n### 新增\n\n- 首版\n",
		"# Changelog\n\n## v0.1.0（2026-12-01）\n\n### 新增\n\n- 首版\n\n## v0.2.0（2026-12-02）\n\n### 破坏性变更\n\n- **入参实体化退役**：正文说明不进概览\n\n### 新增\n\n- **请求体上限**：新配置键\n",
	)
	repo := changelogUserRepo(t, head1)

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", DryRun: true, Out: &report}); err != nil {
		t.Fatalf("预演不应报错: %v", err)
	}
	out := report.String()
	for _, want := range []string{
		"上游变更说明（1 版）：",
		"\n  v0.2.0（2026-12-02）\n",
		"    破坏性变更（1 条）\n",
		"    - 入参实体化退役\n",
		"（预演不落盘；全文见上游 v0.2.0 的 CHANGELOG.md）",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("预演报告应含 %q:\n%s", want, out)
		}
	}
	// 概览在计数行之前
	idxBrief, idxCount := strings.Index(out, "上游变更说明"), strings.Index(out, "接收 1 /")
	if idxBrief < 0 || idxCount < 0 || idxBrief > idxCount {
		t.Fatalf("概览应在计数行之前:\n%s", out)
	}
	// 概览不含其它小节条目与默认指向行；预演不落盘
	if strings.Contains(out, "请求体上限") || strings.Contains(out, "其余条目全文见落盘报告") {
		t.Fatalf("预演概览不应含其它小节条目与默认指向行:\n%s", out)
	}
	if logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log")); len(logs) != 0 {
		t.Fatalf("预演不应落盘: %v", logs)
	}
}

// TestChangelogReportNoBaselineHeader 无基线（自举首跑，baseDir 为空）时的
// 头行标注：增量非空时头行必须是「无基线，仅展示最新一版」而非版本计数
// ——此时的清单恒为最新一版，计数头行会误读成 N 版累积；有基线时维持
// 「N 版」计数，无增量仍为空串。
func TestChangelogReportNoBaselineHeader(t *testing.T) {
	target := t.TempDir()
	targetChangelog := "## v0.2.0（2026-12-02）\n\n### 新增\n\n- 上游新功能\n"
	if err := os.WriteFile(filepath.Join(target, templateChangelogFile), []byte(targetChangelog), 0o644); err != nil {
		t.Fatal(err)
	}

	brief, full := changelogReport("", target, false, "v0.2.0")
	for label, got := range map[string]string{"终端概览": brief, "落盘全文": full} {
		if !strings.Contains(got, "上游变更说明（无基线，仅展示最新一版）：") {
			t.Fatalf("%s头行应带无基线标注:\n%s", label, got)
		}
		if strings.Contains(got, "上游变更说明（1 版）：") {
			t.Fatalf("%s无基线形态不得用版本计数头行:\n%s", label, got)
		}
	}

	// 有基线：头行维持版本计数
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, templateChangelogFile), []byte("## v0.1.0（2026-12-01）\n\n- 首版\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	brief, full = changelogReport(base, target, false, "v0.2.0")
	if !strings.Contains(brief, "上游变更说明（1 版）：") || !strings.Contains(full, "上游变更说明（1 版）：") {
		t.Fatalf("有基线形态头行应为版本计数:\n概览:\n%s\n全文:\n%s", brief, full)
	}

	// 无增量：仍为空串（无基线标注也不得造出空段）
	if err := os.WriteFile(filepath.Join(base, templateChangelogFile), []byte(targetChangelog), 0o644); err != nil {
		t.Fatal(err)
	}
	if brief, _ = changelogReport(base, target, false, "v0.2.0"); brief != "" {
		t.Fatalf("无增量应渲染空串: %q", brief)
	}
}

// TestChangelogReportDegraded 上游变更记录非法（二级标题不合规）时升级不
// 阻塞：报告降级为一行指路文案，Upgrade 返回 nil；落盘报告同一文案；
// 上游的 CHANGELOG.md 是项目权威文件，不随升级送达使用者仓。
func TestChangelogReportDegraded(t *testing.T) {
	up, head1 := buildUpstreamWithChangelog(t,
		"## v0.1.0（2026-12-01）\n\n### 新增\n\n- 首版\n",
		"# Changelog\n\n说明\n\n## 杂项\n\n- 非法二级标题\n",
	)
	repo := changelogUserRepo(t, head1)

	var report strings.Builder
	if err := Upgrade(repo, Options{Source: up, Tag: "v0.2.0", Out: &report}); err != nil {
		t.Fatalf("变更记录解析失败不应阻塞升级, 实得: %v", err)
	}
	out := report.String()
	if !strings.Contains(out, "上游变更说明不可用：") || !strings.Contains(out, "请查阅上游 CHANGELOG.md") {
		t.Fatalf("报告应有降级文案:\n%s", out)
	}
	if _, ok := readTree(t, repo)["CHANGELOG.md"]; ok {
		t.Fatal("CHANGELOG.md 是项目权威文件，不应随升级送达使用者仓")
	}
	// 落盘报告同位置是全文形态——降级时两者相同
	logs, _ := filepath.Glob(filepath.Join(repo, "storage", "logs", "upgrade-template-*.log"))
	if len(logs) != 1 {
		t.Fatalf("应恰有一份落盘报告: %v", logs)
	}
	data, _ := os.ReadFile(logs[0])
	if !strings.Contains(string(data), "上游变更说明不可用：") {
		t.Fatalf("落盘报告应有降级文案:\n%s", data)
	}
}
