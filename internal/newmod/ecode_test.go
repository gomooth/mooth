package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanEcodeRangeNext 已声明 11xxx/12xxx/13xxx 时返回下一空段 14。
func TestScanEcodeRangeNext(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 11xxx")
	writeModule(t, dir, "account", "ecode: 12xxx")
	writeModule(t, dir, "audit", "ecode: 13xxx")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if seg != 14 {
		t.Errorf("下一空段应 14，实际 %d", seg)
	}
}

// TestScanEcodeRangeTolerant 非常规 README（ecode 声明不在首行、标题在前）必须容错解析
// （模板仓 example 的声明就在标题之后）。
func TestScanEcodeRangeTolerant(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "account", "ecode: 12xxx")
	writeModule(t, dir, "example", "# example 示例模块\n\necode: 13xxx\n\n说明文字。")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("非常规 README 应容错: %v", err)
	}
	if seg != 11 {
		t.Errorf("下一空段应 11，实际 %d", seg)
	}
}

// TestScanEcodeRangeExhausted 11-99 模块序号全部被声明时必须报错（不猜、不回绕）。
func TestScanEcodeRangeExhausted(t *testing.T) {
	dir := t.TempDir()
	for seg := 11; seg <= 99; seg++ {
		writeModule(t, dir, fmt.Sprintf("mod%02d", seg), fmt.Sprintf("ecode: %dxxx", seg))
	}
	if _, err := ScanEcodeRange(dir); err == nil {
		t.Fatal("号段占满应报错（11-99 全占用，无空段）")
	}
}

// TestScanEcodeRangeDuplicate 两个模块声明同一段必须报错（号段冲突）。
func TestScanEcodeRangeDuplicate(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "a", "ecode: 11xxx")
	writeModule(t, dir, "b", "ecode: 11xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("重复号段应报错")
	}
	if !strings.Contains(err.Error(), "11xxx") || !strings.Contains(err.Error(), "a") {
		t.Errorf("错误应点名冲突段与模块，实际: %v", err)
	}
}

// TestScanEcodeRangeOldFormatRejected 旧制式声明（一位段 5xxx-9xxx）不被
// 新正则认可——该模块按「段越域」报错而非静默跳过（fail loud 防漏迁：
// 残留旧声明的仓若被静默跳过，会把占用段重新分配给新模块）。
func TestScanEcodeRangeOldFormatRejected(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 11xxx")
	writeModule(t, dir, "legacy", "ecode: 5xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("旧格式声明（5xxx 一位段）应按段越域报错，不得静默跳过")
	}
	if !strings.Contains(err.Error(), "legacy") {
		t.Errorf("错误应列出声明未被识别的模块名，实际: %v", err)
	}
}

// TestScanEcodeRangeOutdatedSegment 声明了族平台段（10xxx）的模块应报
// 「段越域」而非「缺少声明」——声明存在但不在可分配区间，报缺失会
// 误导用户去补一条本就存在的声明。
func TestScanEcodeRangeOutdatedSegment(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 10xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("声明越域段应报错")
	}
	if strings.Contains(err.Error(), "缺少") {
		t.Errorf("有声明但越域应报段越域而非缺少声明，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "10xxx") {
		t.Errorf("错误应含越域段值，实际: %v", err)
	}
}

// TestScanEcodeRangeIgnoresMarketSegment add-module 装入的市场模块在 README 声明
// 六位市场号段（如 101xxx）：不占自建号段，扫描照常返回下一空段且不报错。
// README 与市场模块同形（标题在前、声明在后）。
func TestScanEcodeRangeIgnoresMarketSegment(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "rbac", "# rbac 模块\n\necode: 101xxx\n\n说明文字。")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("市场模块的六位号段声明不应致扫描失败: %v", err)
	}
	if seg != 11 {
		t.Errorf("市场号段不占自建段，下一空段应 11，实际 %d", seg)
	}
}

// TestScanEcodeRangeMixedMarket 自建段与市场段并存（自建 11-14 加市场 101xxx）：
// 市场段不挤占自建段，下一空段按自建序列取 15——两类号段互不干扰的混合场景。
func TestScanEcodeRangeMixedMarket(t *testing.T) {
	dir := t.TempDir()
	for seg := 11; seg <= 14; seg++ {
		writeModule(t, dir, fmt.Sprintf("mod%02d", seg), fmt.Sprintf("ecode: %dxxx", seg))
	}
	writeModule(t, dir, "rbac", "# rbac 模块\n\necode: 101xxx\n\n说明文字。")

	seg, err := ScanEcodeRange(dir)
	if err != nil {
		t.Fatalf("自建段与市场段并存不应致扫描失败: %v", err)
	}
	if seg != 15 {
		t.Errorf("市场段不占自建序列，下一空段应 15，实际 %d", seg)
	}
}

// TestScanEcodeRangeMarketDuplicate 两个市场模块声明同一市场段与自建段双声明
// 同性质（号段必须全仓唯一）：静默放行会让撞码在运行期才暴露，硬错误报出。
func TestScanEcodeRangeMarketDuplicate(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "rbac", "ecode: 101xxx")
	writeModule(t, dir, "notify", "ecode: 101xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("两个市场模块声明同一市场段应报错（号段必须全仓唯一）")
	}
	if !strings.Contains(err.Error(), "101xxx") || !strings.Contains(err.Error(), "rbac") || !strings.Contains(err.Error(), "notify") {
		t.Errorf("错误应点名冲突段与两个模块，实际: %v", err)
	}
}

// TestDeclaredSegmentOwner genapi 连带创建的跨模块段唯一性对拍入口：
// 自建段占用返回占用者、空段返回空串；目录里有市场模块时不报错（市场号段
// 不占自建段）——此前市场段声明按越域报错，连带创建在装有市场模块的项目里
// 全部失败；本用例锁定放宽后的行为。
func TestDeclaredSegmentOwner(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 11xxx")
	writeModule(t, dir, "rbac", "# rbac 模块\n\necode: 101xxx\n\n说明文字。")

	owner, err := DeclaredSegmentOwner(dir, 11)
	if err != nil {
		t.Fatalf("自建段占用查询失败: %v", err)
	}
	if owner != "example" {
		t.Errorf("11 段占用者应 example，实际 %q", owner)
	}

	if owner, err = DeclaredSegmentOwner(dir, 12); err != nil {
		t.Fatalf("空段查询失败: %v", err)
	}
	if owner != "" {
		t.Errorf("未占用段的占用者应空串，实际 %q", owner)
	}
}

// TestCheckEcodeSegmentWithMarketModule 显式指定号段时，目录下的市场模块声明
// 同样不构成占用、不致检查失败（显式入口与自动扫描同一号段纪律）。
func TestCheckEcodeSegmentWithMarketModule(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "rbac", "# rbac 模块\n\necode: 101xxx\n\n说明文字。")

	if err := CheckEcodeSegment(dir, 16); err != nil {
		t.Errorf("存在市场模块声明时显式指定空段 16 不应报错: %v", err)
	}
}

// TestScanEcodeRangeRejectsForeignSixDigit 市场段之外的六位声明（如 999xxx，
// 首位不是 1）仍按「段越域」报错——放行市场号段不等于放行所有六位声明。
func TestScanEcodeRangeRejectsForeignSixDigit(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "rbac", "ecode: 999xxx")

	_, err := ScanEcodeRange(dir)
	if err == nil {
		t.Fatal("市场段之外的六位声明应报错")
	}
	if !strings.Contains(err.Error(), "越可分配区间") {
		t.Errorf("错误应说明声明越可分配区间，实际: %v", err)
	}
}

// TestScanEcodeRangeMarketBounds 市场号段的识别边界：三位段号且首位为 1
// （码 100000-199999）放行；首位不是 1 的六位、以 1 开头的七位码仍报
// 「越可分配区间」。
func TestScanEcodeRangeMarketBounds(t *testing.T) {
	cases := []struct {
		decl   string
		market bool
	}{
		{"100xxx", true},   // 市场段下界
		{"199xxx", true},   // 市场段上界
		{"200xxx", false},  // 首位不是 1 的六位
		{"1000xxx", false}, // 以 1 开头的七位码
	}
	for _, c := range cases {
		dir := t.TempDir()
		writeModule(t, dir, "rbac", "ecode: "+c.decl)

		_, err := ScanEcodeRange(dir)
		if !c.market {
			if err == nil || !strings.Contains(err.Error(), "越可分配区间") {
				t.Errorf("声明 %s 应报越可分配区间，实际: %v", c.decl, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("市场号段声明 %s 不应报错: %v", c.decl, err)
		}
	}
}

// TestScanEcodeRangeMissingREADME 存在无 README 声明的模块目录时必须报错（不猜）：
// 漏掉它会把已占用段分配给新模块造成号段冲突，所以列出缺失模块名并提示显式
// --ecode-start 或补 README。
func TestScanEcodeRangeMissingREADME(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 11xxx")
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

// TestEcodeSegmentTaken 显式指定号段时的检查：段域越界拒绝、已声明段拒绝、空段通过。
func TestEcodeSegmentTaken(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "example", "ecode: 12xxx")

	if err := CheckEcodeSegment(dir, 10); err == nil {
		t.Error("显式指定族平台 10 段应报错（越可分配区间）")
	}
	if err := CheckEcodeSegment(dir, 12); err == nil {
		t.Error("显式指定已声明的 12 段应报错")
	}
	if err := CheckEcodeSegment(dir, 11); err != nil {
		t.Errorf("空段 11 不应报错: %v", err)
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
// 视为无声明，自动分配从 11 起（两路径对同一输入不得给出相反结论；10 段属族平台码）。
func TestScanEcodeRangeNoDir(t *testing.T) {
	seg, err := ScanEcodeRange(filepath.Join(t.TempDir(), "nonexistent"))
	if err != nil {
		t.Fatalf("目录不存在应视为无声明: %v", err)
	}
	if seg != 11 {
		t.Errorf("空仓自动分配应 11，实际 %d", seg)
	}
}
