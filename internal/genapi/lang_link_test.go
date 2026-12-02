package genapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLangFile 预写 modules/demo/langs/<lang>.json。
func writeLangFile(t *testing.T, dir, lang, content string) {
	t.Helper()
	path := filepath.Join(dir, "modules", "demo", "langs", lang+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// langPath langs 文件路径便捷取。
func langPath(dir, lang string) string {
	return filepath.Join(dir, "modules", "demo", "langs", lang+".json")
}

// TestInsertLangEntriesBothLangs zh-CN/en-US 双文件插入：键 600002、zh 中文文案
// en 英文文案、键字典序、2 空格缩进、末尾换行。
func TestInsertLangEntriesBothLangs(t *testing.T) {
	dir := t.TempDir()
	writeLangFile(t, dir, "zh-CN", "{\n  \"600001\": \"示例\"\n}\n")
	writeLangFile(t, dir, "en-US", "{\n  \"600001\": \"example\"\n}\n")

	if err := insertLangEntries(dir, "demo", 600002); err != nil {
		t.Fatalf("插入失败: %v", err)
	}

	zh, err := os.ReadFile(langPath(dir, "zh-CN"))
	if err != nil {
		t.Fatal(err)
	}
	wantZh := "{\n  \"600001\": \"示例\",\n  \"600002\": \"记录不存在\"\n}\n"
	if string(zh) != wantZh {
		t.Fatalf("zh-CN 应字典序插入 600002 中文文案:\n--- 实际 ---\n%s--- 期望 ---\n%s", zh, wantZh)
	}

	en, err := os.ReadFile(langPath(dir, "en-US"))
	if err != nil {
		t.Fatal(err)
	}
	wantEn := "{\n  \"600001\": \"example\",\n  \"600002\": \"record not found\"\n}\n"
	if string(en) != wantEn {
		t.Fatalf("en-US 应插入英文文案:\n--- 实际 ---\n%s--- 期望 ---\n%s", en, wantEn)
	}
}

// TestInsertLangEntriesIdempotent 键已存在跳过（不覆盖手写文案），重跑零改动。
func TestInsertLangEntriesIdempotent(t *testing.T) {
	dir := t.TempDir()
	writeLangFile(t, dir, "zh-CN", "{\n  \"600001\": \"示例\"\n}\n")

	if err := insertLangEntries(dir, "demo", 600001); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	zh, err := os.ReadFile(langPath(dir, "zh-CN"))
	if err != nil {
		t.Fatal(err)
	}
	if string(zh) != "{\n  \"600001\": \"示例\"\n}\n" {
		t.Fatalf("键已存在应零改动（不覆盖手写文案）:\n%s", zh)
	}
}

// TestInsertLangEntriesMessyJson 手写乱序键 + 4 空格缩进 + 无末尾换行：
// 插入后归一为字典序、2 空格缩进、末尾换行，既有词条语义不丢（Review Focus #2）。
func TestInsertLangEntriesMessyJson(t *testing.T) {
	dir := t.TempDir()
	messy := "{\n    \"600003\": \"第三条\",\n    \"600001\": \"第一条\"\n}"
	writeLangFile(t, dir, "zh-CN", messy)

	if err := insertLangEntries(dir, "demo", 600002); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	zh, err := os.ReadFile(langPath(dir, "zh-CN"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"600001\": \"第一条\",\n  \"600002\": \"记录不存在\",\n  \"600003\": \"第三条\"\n}\n"
	if string(zh) != want {
		t.Fatalf("乱序 json 应归一（字典序 + 2 空格 + 末尾换行）:\n--- 实际 ---\n%s--- 期望 ---\n%s", zh, want)
	}
}

// TestInsertLangEntriesOnlyOneLangFile 只有单语言文件时只写该文件（有几个写几个，
// glob 驱动——将来加 zh-HK 自动覆盖）。
func TestInsertLangEntriesOnlyOneLangFile(t *testing.T) {
	dir := t.TempDir()
	writeLangFile(t, dir, "ja-JP", "{\n  \"600001\": \"サンプル\"\n}\n")

	if err := insertLangEntries(dir, "demo", 600002); err != nil {
		t.Fatalf("插入失败: %v", err)
	}
	ja, err := os.ReadFile(langPath(dir, "ja-JP"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ja), `"600002": "record not found"`) {
		t.Fatalf("非 zh 语言应插英文文案:\n%s", ja)
	}
}

// TestInsertLangEntriesScaffoldOnMissing langs 目录缺失（无码模块首跑
// gen-api）时连带创建三语言骨架（zh-CN/en-US/zh-HK 各含该码词条）；
// zh 系中文文案、en 英文文案、2 空格缩进+末尾换行；重跑幂等（键已存在
// 跳过，文件内容不变）。
func TestInsertLangEntriesScaffoldOnMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := insertLangEntries(dir, "demo", 13001); err != nil {
		t.Fatalf("连带创建失败: %v", err)
	}
	for _, lang := range []string{"zh-CN", "en-US", "zh-HK"} {
		data, err := os.ReadFile(langPath(dir, lang))
		if err != nil {
			t.Fatalf("语言文件 %s 应连带创建: %v", lang, err)
		}
		msg := "record not found"
		if lang == "zh-CN" || lang == "zh-HK" {
			msg = "记录不存在"
		}
		want := "{\n  \"13001\": \"" + msg + "\"\n}\n"
		if string(data) != want {
			t.Fatalf("%s 内容不符:\n got: %q\nwant: %q", lang, string(data), want)
		}
	}

	// 重跑幂等：键已存在跳过（不覆盖手写文案）
	if err := insertLangEntries(dir, "demo", 13001); err != nil {
		t.Fatalf("重跑应幂等: %v", err)
	}
	data, err := os.ReadFile(langPath(dir, "zh-CN"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\n  \"13001\": \"记录不存在\"\n}\n" {
		t.Fatalf("重跑后内容应不变: %q", string(data))
	}
}

// TestInsertLangEntriesScaffoldOnEmptyDir langs 目录存在但无 json 文件时
// 同样连带创建三语言骨架（空目录与缺失目录同构处理）。
func TestInsertLangEntriesScaffoldOnEmptyDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo", "langs"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := insertLangEntries(dir, "demo", 13001); err != nil {
		t.Fatalf("空目录应连带创建: %v", err)
	}
	for _, lang := range []string{"zh-CN", "en-US", "zh-HK"} {
		if _, err := os.Stat(langPath(dir, lang)); err != nil {
			t.Fatalf("语言文件 %s 应连带创建: %v", lang, err)
		}
	}
}

// TestInsertLangEntriesScaffoldLangSetFromShared 语言集合从仓现状推导：
// shared/lang/langs/*.json 是机制级语言权威（支持的语言标识以实际文件为准）——
// 仓内含 fr-FR（第四语言）时无码模块的词条骨架必须跟齐，缺语言=该语言下
// 词条静默回退内置文案；shared 不可达/为空时 fallback 三语言（见
// TestInsertLangEntriesScaffoldOnMissing）。
func TestInsertLangEntriesScaffoldLangSetFromShared(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	sharedLangs := filepath.Join(dir, "shared", "lang", "langs")
	if err := os.MkdirAll(sharedLangs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"zh-CN", "en-US", "fr-FR"} {
		if err := os.WriteFile(filepath.Join(sharedLangs, lang+".json"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := insertLangEntries(dir, "demo", 13001); err != nil {
		t.Fatalf("连带创建失败: %v", err)
	}
	for _, lang := range []string{"zh-CN", "en-US", "fr-FR"} {
		if _, err := os.Stat(langPath(dir, lang)); err != nil {
			t.Fatalf("语言文件 %s 应按仓现状连带创建: %v", lang, err)
		}
	}
	// 非 zh 语言用英文文案（fallback 语义与插入循环一致）
	data, err := os.ReadFile(langPath(dir, "fr-FR"))
	if err != nil {
		t.Fatal(err)
	}
	assertLangEntry(t, string(data), "13001", "record not found")
}

// assertLangEntry 断言词条文件为单键形态 { "<code>": "<msg>" }。
func assertLangEntry(t *testing.T, got, code, msg string) {
	t.Helper()
	want := "{\n  \"" + code + "\": \"" + msg + "\"\n}\n"
	if got != want {
		t.Fatalf("词条文件不符:\n got: %q\nwant: %q", got, want)
	}
}
