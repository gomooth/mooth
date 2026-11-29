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
// glob 驱动——将来加 zh-HK 自动覆盖，spec §5.2）。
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

// TestInsertLangEntriesNoDir langs 目录不存在报错指路（new-module 产物恒有；
// 手删过的模块提示手工登记），不静默创建。
func TestInsertLangEntriesNoDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := insertLangEntries(dir, "demo", 600002)
	if err == nil {
		t.Fatal("langs 目录缺失应报错")
	}
	if !strings.Contains(err.Error(), "langs") {
		t.Fatalf("报错应点名 langs: %v", err)
	}
}
