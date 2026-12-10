package genapi

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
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

// TestAppendDomainEcodeMissingFile ecode.go 不存在且模块无 README（无号段
// 声明可依）时报错指路（补声明），不静默创建、不猜号段。有 README 声明的
// 缺失场景走连带创建（见 TestAppendDomainEcodeScaffoldOnMissing）。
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

// writeModuleReadme 预写 modules/<m>/README.md（含 ecode 号段声明行）。
func writeModuleReadme(t *testing.T, dir, decl string) {
	t.Helper()
	path := filepath.Join(dir, "modules", "demo", "README.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "# demo\n\n" + decl + "\n\n示例模块。\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAppendDomainEcodeScaffoldOnMissing ecode.go 缺失（无码模块首跑
// gen-api）时按 README 号段声明连带创建最小骨架：NOTE 锚 + 段首域码
// （NNxxx → NN001），importfmt 规范形态；重跑幂等（标识符存在走既有
// 码号分支，零重复声明）。
func TestAppendDomainEcodeScaffoldOnMissing(t *testing.T) {
	dir := t.TempDir()
	writeModuleReadme(t, dir, "ecode: 13xxx")
	path := filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go")

	code, err := appendDomainEcode(dir, "demo", "Demo")
	if err != nil {
		t.Fatalf("连带创建失败: %v", err)
	}
	if code != 13001 {
		t.Fatalf("段首域码应 13001（13xxx 段首个码），实际 %d", code)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "// NOTE: 模块业务错误码") {
		t.Fatalf("骨架应含 NOTE 锚:\n%s", src)
	}
	if !strings.Contains(string(src), `var DemoNotFound = xcode.NewWithMessage(13001, "记录不存在")`) {
		t.Fatalf("骨架应含段首域码 DemoNotFound 13001:\n%s", src)
	}
	// imports.Process 幂等（产应已是 goimports 规范形态）
	imports.LocalPrefix = importfmt.LocalPrefix
	processed, err := imports.Process(path, src, nil)
	if err != nil {
		t.Fatalf("语法破坏: %v", err)
	}
	if string(processed) != string(src) {
		t.Fatalf("骨架应 goimports 幂等:\n--- 产物 ---\n%s\n--- 规范化 ---\n%s", src, processed)
	}

	// 重跑幂等：标识符已存在，返回既有码号、零重复声明
	code2, err := appendDomainEcode(dir, "demo", "Demo")
	if err != nil {
		t.Fatalf("重跑应幂等: %v", err)
	}
	if code2 != 13001 {
		t.Fatalf("重跑应返回既有码号 13001，实际 %d", code2)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(second), "DemoNotFound") != strings.Count(string(src), "DemoNotFound") {
		t.Fatalf("重跑不应重复声明:\n%s", second)
	}
}

// TestAppendDomainEcodeScaffoldNoSegment README 无号段声明时连带创建
// 拒绝（fail loud 指路补声明），目录不落任何文件——号段是分配权威，
// 无声明不猜。
func TestAppendDomainEcodeScaffoldNoSegment(t *testing.T) {
	dir := t.TempDir()
	writeModuleReadme(t, dir, "（无声明）")
	ecodeDir := filepath.Join(dir, "modules", "demo", "internal", "ecode")

	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("无号段声明应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "ecode 号段声明") {
		t.Fatalf("报错应指路补 README 号段声明: %s", msg)
	}
	if _, statErr := os.Stat(ecodeDir); !os.IsNotExist(statErr) {
		t.Fatalf("报错时不应创建 ecode 目录: %s", ecodeDir)
	}
}

// writeSiblingModule 预写一个兄弟模块（README 号段声明 + 可选 ecode 内容）。
func writeSiblingModule(t *testing.T, dir, name, decl, ecodeSrc string) {
	t.Helper()
	base := filepath.Join(dir, "modules", name)
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "README.md"), []byte("# "+name+"\n\n"+decl+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ecodeSrc != "" {
		ed := filepath.Join(base, "internal", "ecode")
		if err := os.MkdirAll(ed, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ed, "ecode.go"), []byte(ecodeSrc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAppendDomainEcodeScaffoldSegmentConflict 跨模块同段双声明时连带创建
// 拒绝（号段必须全仓唯一——与 new-module 分配同权威）：兄弟模块已声明 13xxx，
// 本模块 README 同段声明 → 报错指路、不落任何文件（静默撞码 = 词条运行期
// 跨模块交叉污染）。
func TestAppendDomainEcodeScaffoldSegmentConflict(t *testing.T) {
	dir := t.TempDir()
	writeModuleReadme(t, dir, "ecode: 13xxx")
	writeSiblingModule(t, dir, "other", "ecode: 13xxx", ecodeTplSrc)

	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("同段双声明应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "13xxx") || !strings.Contains(msg, "other") {
		t.Fatalf("报错应点名冲突段与占用模块: %s", msg)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "modules", "demo", "internal", "ecode")); !os.IsNotExist(statErr) {
		t.Fatalf("报错时不应创建 ecode 目录")
	}
}

// TestAppendDomainEcodeScaffoldSiblingCodes internal/ecode 目录存在但主文件
// 缺失（手删场景）时连带创建拒绝：旁文件码表是权威（max 推导基线），
// scaffold 无视旁文件会写出撞码——恢复旧语义报错指路手工补建。
func TestAppendDomainEcodeScaffoldSiblingCodes(t *testing.T) {
	dir := t.TempDir()
	writeModuleReadme(t, dir, "ecode: 13xxx")
	ed := filepath.Join(dir, "modules", "demo", "internal", "ecode")
	if err := os.MkdirAll(ed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ed, "vars.go"), []byte(`package ecode

import "github.com/gomooth/xerror/xcode"

var DemoOther = xcode.NewWithMessage(13005, "旁文件码")
`), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := appendDomainEcode(dir, "demo", "Demo")
	if err == nil {
		t.Fatal("旁文件有码而主文件缺失应报错（手删场景）")
	}
	if !strings.Contains(err.Error(), "手工") {
		t.Fatalf("报错应指路手工补建: %s", err)
	}
	data, rerr := os.ReadFile(filepath.Join(ed, "ecode.go"))
	if rerr == nil {
		t.Fatalf("不应写出 ecode.go:\n%s", data)
	}
}

// literalCodes 按文件行序提取字面量错误码（码表扫描同款正则）。
func literalCodes(src string) []int {
	var codes []int
	for _, m := range ecodeNewCodeRe.FindAllStringSubmatch(src, -1) {
		code, _ := strconv.Atoi(m[1]) // 正则已限定为数字，不会失败
		codes = append(codes, code)
	}
	return codes
}

// readEcodeFile 读取 writeEcodeFile 预写位置的当前内容。
func readEcodeFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "modules", "demo", "internal", "ecode", "ecode.go"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestEcodeCodesAppendInOrder 同一模块连续生成两个域：错误码文件内的码号自上而下
// 按分配顺序递增——新码追加在最后一条既有码之后，序号大于所有旧码。
func TestEcodeCodesAppendInOrder(t *testing.T) {
	root := setupOverwriteProject(t)

	second := genInfo()
	second.Domain = "coupon"
	for _, info := range []APIInfo{genInfo(), second} {
		if err := GenerateAPI(info); err != nil {
			t.Fatalf("生成域 %s 失败: %v", info.Domain, err)
		}
	}

	src := readProjectFile(t, root, filepath.Join("modules", "order", "internal", "ecode", "ecode.go"))
	if got, want := literalCodes(src), []int{700001, 700002, 700003}; !reflect.DeepEqual(got, want) {
		t.Fatalf("错误码应按分配顺序自上而下递增 %v，实际 %v:\n%s", want, got, src)
	}
	if i, j := strings.Index(src, "var ProductNotFound"), strings.Index(src, "var CouponNotFound"); i < 0 || j < 0 || i > j {
		t.Fatalf("先生成的域在前、后生成的域在后:\n%s", src)
	}
}

// TestAppendDomainEcodeAfterLastCode 新码的插入位置是主文件最后一条字面量错误码
// 声明之后，而不是固定在 NOTE 锚块之后：其后另有非错误码声明时仍落在码表内；
// 多行写法的声明与 var 块整条跨过；NOTE 锚在登记区尾部的手写文件落锚上方。
func TestAppendDomainEcodeAfterLastCode(t *testing.T) {
	cases := []struct {
		name string
		src  string
		// positions 按出现先后排列的文本锚，全部命中且依次靠后即通过
		positions []string
	}{
		{
			name: "其后另有非错误码声明",
			src: `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")

func help() {}
`,
			positions: []string{"var DemoInternalError", "var DemoNotFound = xcode.NewWithMessage(700002", "func help()"},
		},
		{
			name: "多行写法的最后一条声明",
			src: `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码
var DemoInternalError = xcode.NewWithMessage(700001,
	"demo 模块内部错误")
`,
			positions: []string{`"demo 模块内部错误")`, "var DemoNotFound = xcode.NewWithMessage(700002"},
		},
		{
			name: "var 块内的条目",
			src: `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码
var (
	DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")

	// NOTE: 登记区尾注
)
`,
			positions: []string{"DemoInternalError = xcode.NewWithMessage(700001", "// NOTE: 登记区尾注", ")\n\nvar DemoNotFound = xcode.NewWithMessage(700002"},
		},
		{
			name: "NOTE 锚在登记区尾部",
			src: `// Package ecode demo 模块私有错误码。
package ecode

import "github.com/gomooth/xerror/xcode"

var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")

// NOTE: 模块业务错误码
`,
			positions: []string{"var DemoInternalError", "var DemoNotFound = xcode.NewWithMessage(700002", "// NOTE: 模块业务错误码"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeEcodeFile(t, dir, tc.src)

			if _, err := appendDomainEcode(dir, "demo", "Demo"); err != nil {
				t.Fatalf("追加失败: %v", err)
			}
			got := readEcodeFile(t, dir)
			prev := ""
			for _, anchor := range tc.positions {
				i := strings.Index(got, anchor)
				if i < 0 {
					t.Fatalf("产物应含 %q:\n%s", anchor, got)
				}
				if prev != "" && i < strings.Index(got, prev) {
					t.Fatalf("%q 应排在 %q 之后:\n%s", anchor, prev, got)
				}
				prev = anchor
			}
		})
	}
}

// TestInsertAfterLastCodeDeclVarBlockCloseUnindented var 块收尾括号须无缩进才
// 算块尾：块内最后一条码之后还有跨行调用（其收尾括号有缩进）时，新码不得
// 插进调用里——旧启发式把任何 trim 后为「)」的行都当块收尾。
func TestInsertAfterLastCodeDeclVarBlockCloseUnindented(t *testing.T) {
	src := "var (\n" +
		"\ta = xcode.NewWithMessage(700001, \"甲\")\n" +
		"\tb = wrap(\n" +
		"\t\t\"参数\",\n" +
		"\t)\n" +
		")\n" +
		"\nvar c = 1\n"
	block := "var dNotFound = xcode.NewWithMessage(700002, \"乙\")"

	got, ok := insertAfterLastCodeDecl(src, block)
	if !ok {
		t.Fatal("应找到插入位置")
	}
	want := "var (\n" +
		"\ta = xcode.NewWithMessage(700001, \"甲\")\n" +
		"\tb = wrap(\n" +
		"\t\t\"参数\",\n" +
		"\t)\n" +
		")\n\n" + block + "\n\nvar c = 1\n"
	if got != want {
		t.Errorf("新码应落在无缩进的块尾括号之后:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", got, want)
	}
}

// TestInsertAfterLastCodeDeclAcceptsSplitCall 行尾开括号、码号在下行的拆行
// 构造调用也算码声明行：插入位置落在整条声明（var 块）之后，而不是找不到
// 位置退回 NOTE 锚形态。
func TestInsertAfterLastCodeDeclAcceptsSplitCall(t *testing.T) {
	src := "var (\n" +
		"\taNotFound = xcode.NewWithMessage(\n" +
		"\t\t700001,\n" +
		"\t\t\"甲\",\n" +
		"\t)\n" +
		")\n" +
		"\nvar b = 1\n"
	block := "var cNotFound = xcode.NewWithMessage(700002, \"乙\")"

	got, ok := insertAfterLastCodeDecl(src, block)
	if !ok {
		t.Fatal("拆行书写的构造调用（行尾开括号形态）应能定位插入位置")
	}
	want := "var (\n" +
		"\taNotFound = xcode.NewWithMessage(\n" +
		"\t\t700001,\n" +
		"\t\t\"甲\",\n" +
		"\t)\n" +
		")\n\n" + block + "\n\nvar b = 1\n"
	if got != want {
		t.Errorf("新码应落在整条拆行声明之后:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", got, want)
	}
}

// TestInsertAfterLastCodeDeclAcceptsTopLevelSplitCall 顶层拆行声明（行尾开括号、
// 参数换行、收尾括号顶格）也应被整条跨过：新码插在顶格收尾括号之后，而不是
// 调用内部（否则 importfmt 校验拒写、域文件已部分落盘）。
func TestInsertAfterLastCodeDeclAcceptsTopLevelSplitCall(t *testing.T) {
	src := "var BNotFound = xcode.NewWithHTTPStatus(\n" +
		"\t700001,\n" +
		"\thttp.StatusBadRequest,\n" +
		"\t\"甲\",\n" +
		")\n" +
		"\nvar b = 1\n"
	block := "var CNotFound = xcode.NewWithMessage(700002, \"乙\")"

	got, ok := insertAfterLastCodeDecl(src, block)
	if !ok {
		t.Fatal("顶层拆行书写的构造调用应能定位插入位置")
	}
	want := "var BNotFound = xcode.NewWithHTTPStatus(\n" +
		"\t700001,\n" +
		"\thttp.StatusBadRequest,\n" +
		"\t\"甲\",\n" +
		")\n\n" + block + "\n\nvar b = 1\n"
	if got != want {
		t.Errorf("新码应落在顶层拆行声明（含顶格收尾括号）之后:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", got, want)
	}
}
