package upmod

import (
	"strconv"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/addmod"
)

// quoteTag 测试夹具：gorm tag 原文 → 快照规范形（strconv.Quote 形态）。
func quoteTag(raw string) string {
	return "\"" + strings.ReplaceAll(raw, "\"", "\\\"") + "\""
}

// gateBase 旧版字段集（结构体名键）：Role 两字段（列名/长度/注释）、Dept 单字段。
func gateBase() addmod.ModelSnapshot {
	return addmod.ModelSnapshot{
		"Role": {
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:64;comment:名称"`)},
		},
		"Dept": {
			{Name: "ID", Type: "int64"},
		},
	}
}

// TestBreakingChangesIgnoresFileSplit 模型文件拆分（一个文件一个结构体的
// 规范化）：结构体与字段全等、只挪文件归属——快照按结构体名聚合，拆分不
// 产生任何破坏行；拆分时新文件里的新增结构体只进非破坏性清单。
func TestBreakingChangesIgnoresFileSplit(t *testing.T) {
	target := gateBase()
	// 拆分后新文件里新增的结构体（快照无文件维度，只见新增结构体）
	target["Tag"] = []addmod.StructField{{Name: "ID", Type: "int64"}}
	breaking, nonBreaking := BreakingChanges(gateBase(), target)
	if len(breaking) != 0 {
		t.Fatalf("文件拆分不应判破坏: %v", breaking)
	}
	if len(nonBreaking) != 1 || !strings.Contains(nonBreaking[0], "Tag") {
		t.Fatalf("新增结构体应进非破坏性清单: %v", nonBreaking)
	}
}

// TestBreakingChangesAdditive 新增字段/新增结构体：零破坏。
func TestBreakingChangesAdditive(t *testing.T) {
	target := gateBase()
	target["Role"] = append(target["Role"], addmod.StructField{Name: "Remark", Type: "string"})
	breaking, nonBreaking := BreakingChanges(gateBase(), target)
	if len(breaking) != 0 {
		t.Fatalf("新增应放行: %v", breaking)
	}
	if len(nonBreaking) != 1 || !strings.Contains(nonBreaking[0], "Remark") {
		t.Fatalf("新增字段应进非破坏性清单: %v", nonBreaking)
	}
}

// TestBreakingChangesFieldRemoved 删字段：一条破坏行（含结构体与字段名）。
func TestBreakingChangesFieldRemoved(t *testing.T) {
	target := gateBase()
	target["Role"] = target["Role"][:1]
	breaking, _ := BreakingChanges(gateBase(), target)
	if len(breaking) != 1 || !strings.Contains(breaking[0], "Name") {
		t.Fatalf("删 Name 应恰一条: %v", breaking)
	}
}

// TestBreakingChangesFieldRenamed 改名=旧有新无：旧名破坏行。
func TestBreakingChangesFieldRenamed(t *testing.T) {
	target := gateBase()
	target["Role"] = []addmod.StructField{
		{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
		{Name: "Title", Type: "string"}, // Name → Title
	}
	breaking, _ := BreakingChanges(gateBase(), target)
	if len(breaking) != 1 || !strings.Contains(breaking[0], "Name") {
		t.Fatalf("改名应报旧名 Name: %v", breaking)
	}
}

// TestBreakingChangesTypeChange 同名异型：破坏。
func TestBreakingChangesTypeChange(t *testing.T) {
	target := gateBase()
	target["Role"] = []addmod.StructField{
		{Name: "ID", Type: "string", Tag: quoteTag(`gorm:"primaryKey"`)},
		{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:64;comment:名称"`)},
	}
	breaking, _ := BreakingChanges(gateBase(), target)
	if len(breaking) != 1 || !strings.Contains(breaking[0], "ID") {
		t.Fatalf("ID 类型变化应破坏: %v", breaking)
	}
}

// TestBreakingChangesTagChange 既有列新增 not null：破坏（宁严勿松）。
func TestBreakingChangesTagChange(t *testing.T) {
	target := gateBase()
	target["Role"] = []addmod.StructField{
		{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
		{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:64;not null;comment:名称"`)},
	}
	breaking, nonBreaking := BreakingChanges(gateBase(), target)
	if len(breaking) != 1 {
		t.Fatalf("新增 not null 应恰一条破坏: %v", breaking)
	}
	if !strings.Contains(breaking[0], "not null") {
		t.Fatalf("破坏行应说明 not null: %v", breaking)
	}
	if len(nonBreaking) != 0 {
		t.Fatalf("破坏性字段不应进非破坏清单: %v", nonBreaking)
	}
}

// TestBreakingChangesIgnoresColumnCommentAndIndex 列注释文案与索引增减、
// 默认值标签：非破坏性清单（不进破坏）。
func TestBreakingChangesIgnoresColumnCommentAndIndex(t *testing.T) {
	target := gateBase()
	target["Role"] = []addmod.StructField{
		{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey;index"`)},
		{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:64;comment:新注释文案;default:'x'"`)},
	}
	breaking, nonBreaking := BreakingChanges(gateBase(), target)
	if len(breaking) != 0 {
		t.Fatalf("注释/索引/默认值变更不应判破坏: %v", breaking)
	}
	joined := strings.Join(nonBreaking, "\n")
	for _, want := range []string{"Role.ID", "Role.Name", "索引", "列注释", "默认值"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("非破坏清单应含 %q: %v", want, nonBreaking)
		}
	}
}

// TestBreakingChangesFlagsTypeAndNotNull 列类型与长度的破坏判据：type 变化、
// 长度缩小、既有列新增 not null、列名改变都是破坏；长度扩大放行（非破坏）。
func TestBreakingChangesFlagsTypeAndNotNull(t *testing.T) {
	t.Run("列类型改变", func(t *testing.T) {
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(32);size:64;comment:名称"`)},
		}
		base := gateBase()
		base["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(64);size:64;comment:名称"`)},
		}
		breaking, _ := BreakingChanges(base, target)
		if len(breaking) != 1 || !strings.Contains(breaking[0], "列类型") {
			t.Fatalf("type 变化应破坏: %v", breaking)
		}
	})
	t.Run("长度缩小", func(t *testing.T) {
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:32;comment:名称"`)},
		}
		breaking, _ := BreakingChanges(gateBase(), target)
		if len(breaking) != 1 || !strings.Contains(breaking[0], "长度") {
			t.Fatalf("size 缩小应破坏: %v", breaking)
		}
	})
	t.Run("长度扩大放行", func(t *testing.T) {
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;size:128;comment:名称"`)},
		}
		breaking, nonBreaking := BreakingChanges(gateBase(), target)
		if len(breaking) != 0 {
			t.Fatalf("size 扩大不应破坏: %v", breaking)
		}
		if len(nonBreaking) != 1 || !strings.Contains(nonBreaking[0], "长度") {
			t.Fatalf("size 扩大应进非破坏清单: %v", nonBreaking)
		}
	})
	t.Run("列名改变", func(t *testing.T) {
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:title;size:64;comment:名称"`)},
		}
		breaking, _ := BreakingChanges(gateBase(), target)
		if len(breaking) != 1 || !strings.Contains(breaking[0], "列名") {
			t.Fatalf("column 改变应破坏: %v", breaking)
		}
	})
	t.Run("列类型加宽放行", func(t *testing.T) {
		base := gateBase()
		base["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(64);size:64;comment:名称"`)},
		}
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(128);size:64;comment:名称"`)},
		}
		breaking, nonBreaking := BreakingChanges(base, target)
		if len(breaking) != 0 {
			t.Fatalf("列类型加宽不应判破坏: %v", breaking)
		}
		if len(nonBreaking) != 1 || !strings.Contains(nonBreaking[0], "列类型") {
			t.Fatalf("加宽应进非破坏清单: %v", nonBreaking)
		}
	})
	t.Run("列类型出现", func(t *testing.T) {
		target := gateBase()
		target["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(64);size:64;comment:名称"`)},
		}
		breaking, _ := BreakingChanges(gateBase(), target)
		if len(breaking) != 1 || !strings.Contains(breaking[0], "列类型") {
			t.Fatalf("type 标签出现应破坏: %v", breaking)
		}
	})
	t.Run("列类型消失", func(t *testing.T) {
		base := gateBase()
		base["Role"] = []addmod.StructField{
			{Name: "ID", Type: "int64", Tag: quoteTag(`gorm:"primaryKey"`)},
			{Name: "Name", Type: "string", Tag: quoteTag(`gorm:"column:name;type:varchar(64);size:64;comment:名称"`)},
		}
		breaking, _ := BreakingChanges(base, gateBase())
		if len(breaking) != 1 || !strings.Contains(breaking[0], "列类型") {
			t.Fatalf("type 标签消失应破坏: %v", breaking)
		}
	})
}

// TestBreakingChangesStructRemoved 结构体删除：破坏。
func TestBreakingChangesStructRemoved(t *testing.T) {
	target := gateBase()
	delete(target, "Dept")
	breaking, _ := BreakingChanges(gateBase(), target)
	if len(breaking) != 1 || !strings.Contains(breaking[0], "Dept") {
		t.Fatalf("结构体删除应报 Dept: %v", breaking)
	}
}

// TestBreakingChangesEmptyTarget 目标空快照（模型全删）：全破坏。
func TestBreakingChangesEmptyTarget(t *testing.T) {
	breaking, _ := BreakingChanges(gateBase(), addmod.ModelSnapshot{})
	if len(breaking) != 2 {
		t.Fatalf("全删应两条: %v", breaking)
	}
}

// TestBreakingChangesFlagsEnumRemoval 枚举取值删除即破坏；新增取值/新增
// 枚举类型放行。
func TestBreakingChangesFlagsEnumRemoval(t *testing.T) {
	base := map[string][]string{"State": {"On", "Off", "Unknown"}}
	got := BreakingEnums(base, map[string][]string{"State": {"On", "Off"}})
	if len(got) != 1 || !strings.Contains(got[0], "Unknown") {
		t.Fatalf("删除取值应报 Unknown: %v", got)
	}
	got = BreakingEnums(base, map[string][]string{})
	if len(got) != 1 || !strings.Contains(got[0], "State") {
		t.Fatalf("枚举类型整体删除应报 State: %v", got)
	}
	if got := BreakingEnums(base, map[string][]string{"State": {"On", "Off", "Unknown", "Pending"}, "Mode": {"A"}}); len(got) != 0 {
		t.Fatalf("新增取值/新增枚举应放行: %v", got)
	}
}

// TestBreakingCodesAndRoutes 错误码与路由闸：删除或改值/改路径即破坏，
// 新增放行。
func TestBreakingCodesAndRoutes(t *testing.T) {
	codes := map[string]string{"CodeA": "101001", "CodeB": "101002"}
	got := BreakingCodes(codes, map[string]string{"CodeB": "101002"})
	if len(got) != 1 || !strings.Contains(got[0], "CodeA") {
		t.Fatalf("删码应报 CodeA: %v", got)
	}
	got = BreakingCodes(codes, map[string]string{"CodeA": "101009", "CodeB": "101002"})
	if len(got) != 1 || !strings.Contains(got[0], "101009") {
		t.Fatalf("改值应报新数值: %v", got)
	}
	if got := BreakingCodes(codes, map[string]string{"CodeA": "101001", "CodeB": "101002", "CodeC": "101003"}); len(got) != 0 {
		t.Fatalf("新增码应放行: %v", got)
	}

	routes := []string{"/a", "/b"}
	breaking, _ := BreakingRoutes(routes, []string{"/b"})
	if len(breaking) != 1 || !strings.Contains(breaking[0], "/a") {
		t.Fatalf("删路由应报 /a: %v", breaking)
	}
	breaking, _ = BreakingRoutes(routes, []string{"/a2", "/b"})
	if len(breaking) != 1 || !strings.Contains(breaking[0], "/a") {
		t.Fatalf("改路径应报旧路径 /a: %v", breaking)
	}
	if b, _ := BreakingRoutes(routes, []string{"/a", "/b", "/c"}); len(b) != 0 {
		t.Fatalf("新增路由应放行: %v", b)
	}
}

// TestBreakingRoutesRegistrationCount 路由闸按注册次数对拍：同一路径下删
// 单个动词、多个面里删单个面的注册（出现次数减少）都判破坏；新版多出来的
// 注册进非破坏性清单。
func TestBreakingRoutesRegistrationCount(t *testing.T) {
	base := []string{`GET ""`, `POST ""`, `GET "/:id"`, `PUT "/:id"`, `DELETE "/:id"`}
	// 只删 DELETE "/:id"（GET/PUT 仍挂在同一路径上）：破坏
	breaking, _ := BreakingRoutes(base, []string{`GET ""`, `POST ""`, `GET "/:id"`, `PUT "/:id"`})
	if len(breaking) != 1 || !strings.Contains(breaking[0], `DELETE "/:id"`) {
		t.Fatalf("删单个动词应报 DELETE \"/:id\": %v", breaking)
	}
	// 两个面各注册一次 GET ""，新版只余一处：破坏
	breaking, _ = BreakingRoutes([]string{`GET ""`, `GET ""`}, []string{`GET ""`})
	if len(breaking) != 1 || !strings.Contains(breaking[0], `GET ""`) {
		t.Fatalf("出现次数减少应报破坏: %v", breaking)
	}
	// 新版新增元素：非破坏性清单
	breaking, nonBreaking := BreakingRoutes(base, append(append([]string{}, base...), `PATCH "/:id"`))
	if len(breaking) != 0 {
		t.Fatalf("新增注册不应破坏: %v", breaking)
	}
	if len(nonBreaking) != 1 || !strings.Contains(nonBreaking[0], `PATCH "/:id"`) {
		t.Fatalf("新增注册应进非破坏清单: %v", nonBreaking)
	}
	// 新版多出一次注册：非破坏性清单
	_, nonBreaking = BreakingRoutes([]string{`GET ""`}, []string{`GET ""`, `GET ""`})
	if len(nonBreaking) != 1 {
		t.Fatalf("新版多出一次注册应进非破坏清单: %v", nonBreaking)
	}
	// 全等：零输出
	breaking, nonBreaking = BreakingRoutes(base, base)
	if len(breaking) != 0 || len(nonBreaking) != 0 {
		t.Fatalf("全等应零输出: %v %v", breaking, nonBreaking)
	}
}

// TestClassifyTagChange 标签关键字分类矩阵：非破坏关键字（comment/default/
// index/uniqueIndex）与破坏关键字（column/type/size/not null/primaryKey 及
// 兜底未知关键字）逐项钉住。
func TestClassifyTagChange(t *testing.T) {
	same := quoteTag(`gorm:"column:name;size:64;not null;index:idx_a;comment:名称;default:'x'"`)
	if br, note := classifyTagChange(same, same); br || note != "" {
		t.Fatalf("tag 全等应零判定: %v %q", br, note)
	}
	cases := []struct {
		name     string
		oldTag   string
		newTag   string
		breaking bool
		wantNote string
	}{
		{"注释文案", quoteTag(`gorm:"comment:旧"`), quoteTag(`gorm:"comment:新"`), false, "列注释"},
		{"默认值", quoteTag(`gorm:"default:0"`), quoteTag(`gorm:"default:1"`), false, "默认值"},
		{"加索引", quoteTag(`gorm:"size:64"`), quoteTag(`gorm:"size:64;index"`), false, "索引"},
		{"无 tag 加索引", "", quoteTag(`gorm:"index"`), false, "索引"},
		{"删索引", quoteTag(`gorm:"index"`), quoteTag(`gorm:""`), false, "索引"},
		{"唯一索引", quoteTag(`gorm:"uniqueIndex"`), quoteTag(`gorm:"uniqueIndex;index"`), false, "索引"},
		{"列名", quoteTag(`gorm:"column:a"`), quoteTag(`gorm:"column:b"`), true, "列名"},
		{"列类型", quoteTag(`gorm:"type:varchar(64)"`), quoteTag(`gorm:"type:text"`), true, "列类型"},
		{"列类型加宽", quoteTag(`gorm:"type:varchar(64)"`), quoteTag(`gorm:"type:varchar(128)"`), false, "列类型"},
		{"列类型出现", quoteTag(`gorm:"size:64"`), quoteTag(`gorm:"size:64;type:varchar(64)"`), true, "列类型"},
		{"列类型消失", quoteTag(`gorm:"type:varchar(64);size:64"`), quoteTag(`gorm:"size:64"`), true, "列类型"},
		{"长度缩小", quoteTag(`gorm:"size:64"`), quoteTag(`gorm:"size:32"`), true, "长度"},
		{"长度扩大", quoteTag(`gorm:"size:32"`), quoteTag(`gorm:"size:128"`), false, "长度"},
		{"新增长度", quoteTag(`gorm:"column:a"`), quoteTag(`gorm:"column:a;size:64"`), true, "长度"},
		{"not null 新增", quoteTag(`gorm:"size:64"`), quoteTag(`gorm:"size:64;not null"`), true, "not null"},
		{"not null 移除", quoteTag(`gorm:"not null"`), quoteTag(`gorm:""`), true, "not null"},
		{"primaryKey 移除", quoteTag(`gorm:"primaryKey"`), quoteTag(`gorm:""`), true, "PRIMARYKEY"},
		{"未知关键字", quoteTag(`gorm:"autoIncrement"`), quoteTag(`gorm:""`), true, "AUTOINCREMENT"},
		{"json 段变化", quoteTag(`gorm:"size:64" json:"a"`), quoteTag(`gorm:"size:64" json:"b"`), false, ""},
		{"gorm 段新增", quoteTag(``), quoteTag(`gorm:"column:x"`), true, "列名"},
		{"not null 大小写", quoteTag(`gorm:"size:64;NOT NULL"`), quoteTag(`gorm:"size:64;not null"`), false, ""},
		{"转义分号与大小写", strconv.Quote(`gorm:"default:'a\;b';NOT NULL"`), strconv.Quote(`gorm:"default:'a\;b';not null"`), false, ""},
		{"坏标签 gorm 段", quoteTag(`gorm:primaryKey`), quoteTag(`gorm:autoIncrement`), true, "无法按关键字解析"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			br, note := classifyTagChange(tc.oldTag, tc.newTag)
			if br != tc.breaking {
				t.Fatalf("breaking = %v, want %v（note %q）", br, tc.breaking, note)
			}
			if tc.wantNote != "" && !strings.Contains(note, tc.wantNote) {
				t.Fatalf("note 应含 %q: %q", tc.wantNote, note)
			}
			if !br && tc.wantNote == "" && note != "" {
				t.Fatalf("非破坏零注释期望, 实得 %q", note)
			}
		})
	}
	// 非常规字面量无法按关键字解析：整串兜底按破坏处理
	if br, _ := classifyTagChange("raw-tag-a", "raw-tag-b"); !br {
		t.Fatal("不可解析 tag 变化应按破坏兜底")
	}
}

// TestParseGormKeywordsFollowsGorm 解析口径与 gorm 的 ParseTagSetting 对齐：
// 关键字统一转大写后比较（not null 与 NOT NULL 同键）；值里的 `\;` 不切开
// （gorm 的反斜杠转义合并规则）。
func TestParseGormKeywordsFollowsGorm(t *testing.T) {
	kws, ok := parseGormKeywords(quoteTag(`gorm:"column:name;not null"`))
	if !ok || kws["COLUMN"] != "name" || kws["NOT NULL"] != "" || len(kws) != 2 {
		t.Fatalf("关键字应大写归一: %v %v", kws, ok)
	}
	kws, ok = parseGormKeywords(strconv.Quote(`gorm:"default:'a\;b';size:64"`))
	if !ok || kws["DEFAULT"] != "'a;b'" || kws["SIZE"] != "64" || len(kws) != 2 {
		t.Fatalf("值里的 \\; 应转义不切开: %v %v", kws, ok)
	}
}

// TestGormKeyIndexSkipsQuotedValues 其他键引号值内部的「gorm:」文字不算 gorm 键
// （如 json:"see gorm:docs"）：该字段此前解析不出 gorm 段、任何差异走不可解析
// 兜底报破坏（保守方向）——现在正确取到真 gorm 键。
func TestGormKeyIndexSkipsQuotedValues(t *testing.T) {
	val, ok := gormTagValue(`json:"see gorm:docs" gorm:"column:code;not null"`)
	if !ok || val != "column:code;not null" {
		t.Fatalf("gorm 段应越过引号值内的 gorm: 文字取到真键, 实得 (%q, %v)", val, ok)
	}
	if val, ok := gormTagValue(`json:"gorm:like"`); !ok || val != "" {
		t.Fatalf("无 gorm 键的标签应返回无 gorm 段, 实得 (%q, %v)", val, ok)
	}
}
