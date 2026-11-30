package genapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/importfmt"
	"golang.org/x/tools/imports"
)

// writeEcodeFile 预写 modules/<m>/internal/ecode/ecode.go（联动目标文件）。
func writeEcodeFile(t *testing.T, dir, src string) {
	t.Helper()
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ecodeTplSrc 模板形态 ecode.go（new-module 产物，含 NOTE 锚与首个码）。
const ecodeTplSrc = `// Package ecode demo 模块私有错误码（ ，号段 7xxx）。
// 通用 3xxx/4xxx 见 shared/ecode；本模块码从 700001 起递增。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（7xxx 段，文案登记进模块 langs/）
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")
`

// TestAppendDomainEcodeFresh 模板形态文件上追加域 NotFound 码：NOTE 锚后插入、
// 码号 max+1、imports.Process 幂等（产物必须 goimports 口径规范）。
func TestAppendDomainEcodeFresh(t *testing.T) {
	dir := t.TempDir()
	writeEcodeFile(t, dir, ecodeTplSrc)
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")

	code, err := appendDomainEcode(dir, "demo", "Demo")
	if err != nil {
		t.Fatalf("追加失败: %v", err)
	}
	if code != 700002 {
		t.Fatalf("新码应 700002（max+1），实际 %d", code)
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), `var DemoNotFound = xcode.NewWithMessage(700002, "记录不存在")`) {
		t.Fatalf("应追加 DemoNotFound 700002:\n%s", src)
	}
	// 锚语义：新码在 NOTE 锚行之后
	if strings.Index(string(src), "// NOTE: 模块业务错误码") > strings.Index(string(src), "var DemoNotFound") {
		t.Fatalf("DemoNotFound 应在 NOTE 锚之后:\n%s", src)
	}
	// imports.Process 幂等（未使用 import/形态不规范会再被改写 → 不幂等即红；
	// 显式设 LocalPrefix 锚闸口径——全局态在同二进制内被 importfmt 先行赋值）
	imports.LocalPrefix = importfmt.LocalPrefix
	processed, err := imports.Process(path, src, nil)
	if err != nil {
		t.Fatalf("语法破坏: %v", err)
	}
	if string(processed) != string(src) {
		t.Fatalf("产物应 goimports 幂等:\n--- 产物 ---\n%s\n--- 规范化 ---\n%s", src, processed)
	}
}

// TestAppendDomainEcodeIdempotent 已有 NotFound 标识符时零改动、返回既有码号
// （幂等重跑安全；覆盖场景重跑不重复追加）。
func TestAppendDomainEcodeIdempotent(t *testing.T) {
	dir := t.TempDir()
	writeEcodeFile(t, dir, ecodeTplSrc)
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")

	if _, err := appendDomainEcode(dir, "demo", "Demo"); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	code, err := appendDomainEcode(dir, "demo", "Demo")
	if err != nil {
		t.Fatalf("重跑应幂等: %v", err)
	}
	if code != 700002 {
		t.Fatalf("重跑应返回既有码号 700002，实际 %d", code)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("重跑应零改动:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

// TestAppendDomainEcodeNoAnchor NOTE 锚被手删时报错指路（手工加码提示），
// 绝不猜插入位置。
func TestAppendDomainEcodeNoAnchor(t *testing.T) {
	dir := t.TempDir()
	writeEcodeFile(t, dir, `package ecode

import "github.com/gomooth/xerror/xcode"

var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")
`)
	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("锚缺失应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "锚") || !strings.Contains(msg, "手工") {
		t.Fatalf("报错应指路（锚 + 手工）: %v", msg)
	}
}

// TestAppendDomainEcodeNoLiteralCodes 码表全非字面量（或无码）时报错指路，
// 不猜码号。
func TestAppendDomainEcodeNoLiteralCodes(t *testing.T) {
	dir := t.TempDir()
	writeEcodeFile(t, dir, `package ecode

import "github.com/gomooth/xerror/xcode"

var DemoInternalError = xcode.NewWithMessage(baseCode, "demo 模块内部错误")

const baseCode = 700001
`)
	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("无字面量码应报错（不猜）")
	}
}

// TestAppendDomainEcodeMissingFile ecode.go 不存在时报错指路（new-module
// 产物恒有；手删过的模块提示手工补），不静默创建。
func TestAppendDomainEcodeMissingFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "modules", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("文件缺失应报错")
	}
	if !strings.Contains(err.Error(), "ecode") {
		t.Fatalf("报错应点名 ecode 文件: %v", err)
	}
}

// TestAppendDomainEcodeNonLiteralExisting 标识符已存在但为非字面量形态
// （变量间接/无同行构造）时必须零改动 + 报错指路，绝不追加重复声明后报成功
// （幂等判据是「标识符存在」而非「标识符+字面量」）。
func TestAppendDomainEcodeNonLiteralExisting(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"变量间接码号", `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（7xxx 段，文案登记进模块 langs/）
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")
var DemoNotFound = xcode.NewWithMessage(baseNotFound, "记录不存在")

const baseNotFound = 700002
`},
		{"无同行构造", `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（7xxx 段，文案登记进模块 langs/）
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")
var DemoNotFound = demoNotFoundImpl

var demoNotFoundImpl = xcode.NewWithMessage(700002, "记录不存在")
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeEcodeFile(t, dir, tc.src)
			path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")

			_, err := appendDomainEcode(dir, "demo", "Demo")
			if err == nil {
				t.Fatal("非字面量形态的既有 NotFound 应报错指路（不猜码号），不应报成功")
			}
			if !strings.Contains(err.Error(), "DemoNotFound") || !strings.Contains(err.Error(), "字面量") {
				t.Fatalf("报错应点名标识符并指路字面量形态: %v", err)
			}

			// 文件零改动（绝不追加重复声明）
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.src {
				t.Fatalf("应零改动（不追加重复声明）:\n--- 预期 ---\n%s--- 实际 ---\n%s", tc.src, got)
			}
			if strings.Count(string(got), "var DemoNotFound") != 1 {
				t.Fatalf("DemoNotFound 不得出现重复声明:\n%s", got)
			}
		})
	}
}

// writeEcodeSibling 在 internal/ecode/ 下预写旁文件（码表分散形态——守护
// 扫 *.go 全目录，联动侧同口径）。
func writeEcodeSibling(t *testing.T, dir, name, src string) {
	t.Helper()
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAppendDomainEcodeSiblingScan 码表扫描须覆盖 internal/ecode/ 全目录
// （与 archtest 守护同口径）：旁文件的字面量码参与 max+1，旁文件已有
// NotFound 标识符时同样幂等（不重复追加、返回既有码号）。
func TestAppendDomainEcodeSiblingScan(t *testing.T) {
	t.Run("旁文件码号参与 max+1", func(t *testing.T) {
		dir := t.TempDir()
		writeEcodeFile(t, dir, ecodeTplSrc)
		writeEcodeSibling(t, dir, "vars.go", `package ecode

import "github.com/gomooth/xerror/xcode"

var DemoBusy = xcode.NewWithMessage(700010, "业务繁忙")
`)

		code, err := appendDomainEcode(dir, "demo", "Demo")
		if err != nil {
			t.Fatalf("追加失败: %v", err)
		}
		if code != 700011 {
			t.Fatalf("新码应 700011（旁文件 700010 的 max+1），实际 %d", code)
		}
	})

	t.Run("旁文件已有 NotFound 幂等", func(t *testing.T) {
		dir := t.TempDir()
		writeEcodeFile(t, dir, ecodeTplSrc)
		writeEcodeSibling(t, dir, "vars.go", `package ecode

import "github.com/gomooth/xerror/xcode"

var DemoNotFound = xcode.NewWithMessage(700005, "记录不存在")
`)

		code, err := appendDomainEcode(dir, "demo", "Demo")
		if err != nil {
			t.Fatalf("旁文件已有 NotFound 应幂等: %v", err)
		}
		if code != 700005 {
			t.Fatalf("应返回旁文件既有码号 700005，实际 %d", code)
		}
		// 主文件零改动
		got, err := os.ReadFile(filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != ecodeTplSrc {
			t.Fatalf("主文件应零改动:\n%s", got)
		}
	})
}

// TestAppendDomainEcodeSyntaxBrokenRejectWrite 语法破坏的 ecode.go：正则级
// 扫描可提取码号但 imports.Process 解析失败 → 校验拒写（文件零改动），
// 绝不落盘半损坏产物（改自 3：行为经探针验证正确，此处补回归锚）。
func TestAppendDomainEcodeSyntaxBrokenRejectWrite(t *testing.T) {
	dir := t.TempDir()
	broken := `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（7xxx 段，文案登记进模块 langs/）
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")

var broken = {  // 语法破坏：缺类型与右括号
`
	writeEcodeFile(t, dir, broken)
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")

	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("语法破坏文件应规范化失败报错")
	}
	if !strings.Contains(err.Error(), "规范化失败") && !strings.Contains(err.Error(), "拒写") {
		t.Fatalf("报错应表明校验拒写语义: %v", err)
	}

	// 拒写：文件字节零变化
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != broken {
		t.Fatalf("拒写语义：文件应零改动:\n--- 预期 ---\n%s--- 实际 ---\n%s", broken, got)
	}
}
