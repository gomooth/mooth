package preflight

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/moothpaths"
)

// TestReadLayoutMark 标记读取三态：正常（trim 容错）/ 文件不存在（found=false 非
// error）/ 存在但损坏（error——损坏≠缺失，语义分开）。损坏判定：trim 后空或含
// 换行（多行）；版本格式校验归 parseLayoutNum（对拍阶段报），Read 只管文件形态。
func TestReadLayoutMark(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
		found   bool
		wantErr bool
	}{
		{"正常V5", "TEMPLATE_LAYOUT_V5\n", "TEMPLATE_LAYOUT_V5", true, false},
		{"前后空白trim", "  TEMPLATE_LAYOUT_V5  \n", "TEMPLATE_LAYOUT_V5", true, false},
		{"无换行结尾", "TEMPLATE_LAYOUT_V5", "TEMPLATE_LAYOUT_V5", true, false},
		{"空文件损坏", "", "", true, true},
		{"仅空白损坏", "   \n", "", true, true},
		{"两行损坏", "TEMPLATE_LAYOUT_V5\nTEMPLATE_LAYOUT_V6\n", "", true, true},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		writeMark(t, dir, tc.content, true)
		got, found, err := ReadLayoutMark(dir)
		if tc.wantErr != (err != nil) {
			t.Errorf("%s: wantErr=%v 实际 err=%v", tc.name, tc.wantErr, err)
			continue
		}
		if found != tc.found {
			t.Errorf("%s: found want %v got %v", tc.name, tc.found, found)
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("%s: mark want %q got %q", tc.name, tc.want, got)
		}
	}
	// 不存在：found=false 且零 error（缺失是警告语义不是错误）
	got, found, err := ReadLayoutMark(t.TempDir())
	if found || err != nil || got != "" {
		t.Errorf("不存在: want (\"\",false,nil) got (%q,%v,%v)", got, found, err)
	}
}

// writeMark 写布局标记到 dir（newPath 为真写新落点 .mooth/layout，否则写旧
// 落点仓根 .mooth-layout）。父目录按需创建。
func writeMark(t *testing.T, dir, content string, newPath bool) {
	t.Helper()
	rel := moothpaths.LayoutFile
	if !newPath {
		rel = moothpaths.LegacyLayoutFile
	}
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestReadLayoutMarkMatrix 双读矩阵：仅新/仅旧都读出 V6（旧落点兜底）；双存
// 取新（两份内容不同以证明读的是哪份）；均无 ("", false, nil)（缺失语义
// 不变）；新路径多行 → error（损坏判据照旧）；仅旧落点损坏（空文件/两行）
// 同样 error 且文案点名旧落点——兜底不吞损坏。
func TestReadLayoutMarkMatrix(t *testing.T) {
	t.Run("仅新", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\n", true)
		got, found, err := ReadLayoutMark(dir)
		if err != nil || !found || got != "TEMPLATE_LAYOUT_V6" {
			t.Fatalf("仅新落点应读出 V6, 实得 (%q, %v, %v)", got, found, err)
		}
	})
	t.Run("仅旧", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\n", false)
		got, found, err := ReadLayoutMark(dir)
		if err != nil || !found || got != "TEMPLATE_LAYOUT_V6" {
			t.Fatalf("仅旧落点应兜底读出 V6, 实得 (%q, %v, %v)", got, found, err)
		}
	})
	t.Run("双存取新", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\n", true)
		writeMark(t, dir, "TEMPLATE_LAYOUT_V5\n", false)
		got, found, err := ReadLayoutMark(dir)
		if err != nil || !found || got != "TEMPLATE_LAYOUT_V6" {
			t.Fatalf("双存应取新落点 V6（而非旧 V5）, 实得 (%q, %v, %v)", got, found, err)
		}
	})
	t.Run("均无", func(t *testing.T) {
		got, found, err := ReadLayoutMark(t.TempDir())
		if found || err != nil || got != "" {
			t.Fatalf(`均无应得 ("", false, nil), 实得 (%q, %v, %v)`, got, found, err)
		}
	})
	t.Run("新路径多行损坏", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\nTEMPLATE_LAYOUT_V7\n", true)
		_, found, err := ReadLayoutMark(dir)
		if !found || err == nil || !strings.Contains(err.Error(), moothpaths.LayoutFile) {
			t.Fatalf("新路径多行应报损坏并点名 %s, 实得 found=%v err=%v", moothpaths.LayoutFile, found, err)
		}
	})
	// 仅旧落点命中时损坏同样要报，且文案点名旧落点（读侧兜底不吞损坏：
	// 缺失与损坏语义分开）
	t.Run("仅旧空文件损坏", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "", false)
		_, found, err := ReadLayoutMark(dir)
		if !found || err == nil || !strings.Contains(err.Error(), moothpaths.LegacyLayoutFile) {
			t.Fatalf("仅旧落点空文件应报损坏并点名 %s, 实得 found=%v err=%v", moothpaths.LegacyLayoutFile, found, err)
		}
	})
	t.Run("仅旧两行损坏", func(t *testing.T) {
		dir := t.TempDir()
		writeMark(t, dir, "TEMPLATE_LAYOUT_V6\nTEMPLATE_LAYOUT_V7\n", false)
		_, found, err := ReadLayoutMark(dir)
		if !found || err == nil || !strings.Contains(err.Error(), moothpaths.LegacyLayoutFile) {
			t.Fatalf("仅旧落点两行应报损坏并点名 %s, 实得 found=%v err=%v", moothpaths.LegacyLayoutFile, found, err)
		}
	})
}

// TestParseLayoutNum 版本数值解析：V 尾数必须十进制数字；前缀不符即损坏。
// V10 vs V9 是字典序陷阱的回归锚（字典序 "V10" < "V9" 会把升级漂移误判成
// 降级方向，静默放行——反目标「漂移静默放行」的直接对照）。
func TestParseLayoutNum(t *testing.T) {
	cases := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"TEMPLATE_LAYOUT_V5", 5, false},
		{"TEMPLATE_LAYOUT_V9", 9, false},
		{"TEMPLATE_LAYOUT_V10", 10, false},
		{"TEMPLATE_LAYOUT_VX", 0, true},
		{"LAYOUT_V5", 0, true},
		{"", 0, true},
		{"TEMPLATE_LAYOUT_", 0, true},
	}
	for _, tc := range cases {
		got, err := parseLayoutNum(tc.in)
		if tc.wantErr != (err != nil) {
			t.Errorf("%q: wantErr=%v 实际 err=%v", tc.in, tc.wantErr, err)
			continue
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("%q: want %d got %d", tc.in, tc.want, got)
		}
	}
}

// TestEnsureLayoutCompatible 三向对拍矩阵。mooth 侧版本 = newmod.TemplateLayoutVersion
// （本测试运行期恒为 TEMPLATE_LAYOUT_V6）。硬报错（err 非空）只发生在升级方向
// （模板 > mooth，杀伤链确定：旧 mooth 不懂新结构）；降级方向与缺失为警告放行
// （兼容与否由编译收尾裁决——硬报错会误伤兼容场景）。InstallHint 全串必须出现在
// 升级报错里（可粘贴指令——报错示例里的可粘贴代码必须有该路径的测试）。
func TestEnsureLayoutCompatible(t *testing.T) {
	cases := []struct {
		name        string
		mark        string // 空 = 不写标记文件
		wantErr     string // 非空 = 期望 err 含此子串
		wantWarning string // 非空 = 期望 warning 含此子串
	}{
		// 相等：静默放行
		{"相等放行", "TEMPLATE_LAYOUT_V6\n", "", ""},
		// 升级方向（模板 > mooth）：硬报错 + 可粘贴重装指令
		{"模板高一级", "TEMPLATE_LAYOUT_V7\n", InstallHint, ""},
		{"模板高五级", "TEMPLATE_LAYOUT_V11\n", InstallHint, ""},
		// 数值比较回归锚：V10 > V9，字典序会把 V10 误判小于 V9（多级高差方向）
		{"模板V10对moothV6", "TEMPLATE_LAYOUT_V10\n", InstallHint, ""},
		// 降级方向（模板 < mooth）：警告放行
		{"模板旧于mooth", "TEMPLATE_LAYOUT_V4\n", "", "git pull"},
		// 标记缺失：警告放行（静默跳过是反目标）
		{"标记缺失", "", "", ".mooth/layout"},
		// 损坏：对拍报损坏 error（读阶段已拒，但此处防御性覆盖）
		{"损坏标记", "TEMPLATE_LAYOUT_VX\n", "损坏", ""},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		if tc.mark != "" {
			writeMark(t, dir, tc.mark, true)
		}
		warning, err := EnsureLayoutCompatible(dir)
		if tc.wantErr == "" && err != nil {
			t.Errorf("%s: 不应报错，实际: %v", tc.name, err)
			continue
		}
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: 应报含 %q 的错误，实际: %v", tc.name, tc.wantErr, err)
				continue
			}
		}
		if tc.wantWarning != "" {
			if warning == "" || !strings.Contains(warning, tc.wantWarning) {
				t.Errorf("%s: 应有含 %q 的警告，实际: %q", tc.name, tc.wantWarning, warning)
			}
		}
		if tc.wantWarning == "" && warning != "" {
			t.Errorf("%s: 不应有警告，实际: %q", tc.name, warning)
		}
	}
}
