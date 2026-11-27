package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanEcodeRangeNext 已声明 5xxx/6xxx 时返回下一空段 7。
func TestScanEcodeRangeNext(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "account", "ecode: 5xxx")
	writeModule(t, dir, "example", "ecode: 6xxx")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if seg != 7 {
		t.Errorf("下一空段应 7，实际 %d", seg)
	}
}

// TestScanEcodeRangeTolerant 非常规 README（ecode 声明不在首行、标题在前）必须容错解析
// （Review Focus #2：模板仓 example 的声明就在标题之后）。
func TestScanEcodeRangeTolerant(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "account", "ecode: 5xxx")
	writeModule(t, dir, "example", "# example 示例模块\n\necode: 6xxx\n\n说明文字。")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("非常规 README 应容错: %v", err)
	}
	if seg != 7 {
		t.Errorf("下一空段应 7，实际 %d", seg)
	}
}

// TestScanEcodeRangeExhausted 5-9 段全部被声明时必须报错（不猜、不回绕）。
func TestScanEcodeRangeExhausted(t *testing.T) {
	dir := t.TempDir()
	names := []string{"a", "b", "c", "d", "e"}
	for i, name := range names {
		writeModule(t, dir, name, "ecode: "+string(rune('5'+i))+"xxx")
	}
	if _, err := ScanEcodeRange(dir); err == nil {
		t.Fatal("号段占满应报错（5-9 全占用，无空段）")
	}
}

// TestScanEcodeRangeDuplicate 两个模块声明同一段必须报错（Review Focus #2 号段冲突）。
func TestScanEcodeRangeDuplicate(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "a", "ecode: 6xxx")
	writeModule(t, dir, "b", "ecode: 6xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("重复号段应报错")
	}
	if !strings.Contains(err.Error(), "6xxx") || !strings.Contains(err.Error(), "a") {
		t.Errorf("错误应点名冲突段与模块，实际: %v", err)
	}
}

// TestScanEcodeRangeMissingREADME 存在无 README 声明的模块目录时必须报错（不猜）：
// 模板仓 account 曾无 README——漏掉它会把 5xxx 分配给新模块造成号段冲突，
// 所以列出缺失模块名并提示显式 --ecode-start 或补 README。
func TestScanEcodeRangeMissingREADME(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 6xxx")
	if err := os.MkdirAll(filepath.Join(dir, "account"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("存在无 README 的模块目录应报错（不猜）")
	}
	if !strings.Contains(err.Error(), "account") {
		t.Errorf("错误应列出缺失声明的模块名，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "ecode-start") {
		t.Errorf("错误应提示 --ecode-start 显式指定，实际: %v", err)
	}
}

// TestEcodeSegmentTaken 显式指定号段时的占用检查：已声明段拒绝、空段通过。
func TestEcodeSegmentTaken(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 6xxx")

	if err := CheckEcodeSegment(dir, 6); err == nil {
		t.Error("显式指定已声明的 6 段应报错")
	}
	if err := CheckEcodeSegment(dir, 7); err != nil {
		t.Errorf("空段 7 不应报错: %v", err)
	}
}

// writeModule 在 modules 目录下写一个带 README 声明的模块目录。
func writeModule(t *testing.T, modulesDir, name, readmeContent string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(modulesDir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modulesDir, name, "README.md"), []byte(readmeContent+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestScanEcodeRangeNoDir modules 目录不存在（全新项目）与显式段语义对齐：
// 视为无声明，自动分配从 5 起（I2：两路径对同一输入不得给出相反结论）。
func TestScanEcodeRangeNoDir(t *testing.T) {
	seg, err := ScanEcodeRange(filepath.Join(t.TempDir(), "nonexistent"))
	if err != nil {
		t.Fatalf("目录不存在应视为无声明: %v", err)
	}
	if seg != 5 {
		t.Errorf("空仓自动分配应 5，实际 %d", seg)
	}
}
