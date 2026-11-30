package anchor

import (
	"strings"
	"testing"
)

// TestLineIndex 行级 trimmed 前缀匹配（I1 先例契约）：多锚首命中、尾注兼容、
// 注释化的锚不误命中、空锚集/未命中返回 -1。
func TestLineIndex(t *testing.T) {
	lines := []string{
		"func Register() {",
		"\t// // NOTE: 新任务登记加在此处之前",
		"",
		"\t// NOTE: 新面/新任务的登记加在此处之前（保持释放链登记收尾）",
		"}",
	}
	if got := LineIndex(lines, "// NOTE: 新任务登记加在此处之前"); got != -1 {
		t.Errorf("注释化的锚不得命中，实际 %d", got)
	}
	if got := LineIndex(lines, "// NOTE: 新面/新任务的登记加在此处之前"); got != 3 {
		t.Errorf("前缀匹配应兼容锚行尾注，实际 %d", got)
	}
	if got := LineIndex(lines, "无此锚", "func Register() {"); got != 0 {
		t.Errorf("多锚应首命中（先到先得），实际 %d", got)
	}
	if got := LineIndex(lines); got != -1 {
		t.Errorf("空锚集应返回 -1，实际 %d", got)
	}
	if got := LineIndex(lines, "无此锚"); got != -1 {
		t.Errorf("未命中应返回 -1，实际 %d", got)
	}
}

// TestInsertBefore 插入几何：块插锚行前、块尾 TrimRight、块与锚行间留一空行
// （gofmt 稳定）、插入点前既有空行原样保留；无锚命中 ok=false 且原文不动。
func TestInsertBefore(t *testing.T) {
	src := "func Register() {\n\n\t// NOTE: 新任务登记加在此处之前\n}\n"
	block := "\tregistry.RegisterJob(x)\n\n"

	out, ok := InsertBefore(src, block, "// NOTE: 新任务登记加在此处之前")
	if !ok {
		t.Fatal("锚在应命中")
	}
	want := "func Register() {\n\n\tregistry.RegisterJob(x)\n\n\t// NOTE: 新任务登记加在此处之前\n}\n"
	if out != want {
		t.Errorf("插入几何不符:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", want, out)
	}

	if out, ok := InsertBefore(src, block, "无此锚"); ok || out != "" {
		t.Errorf("无锚应返回 (\"\", false)，实际 (%q, %v)", out, ok)
	}
}

// TestInsertBeforeIndex 自定义落点（newmod 回退链「Register 行后」先例）：
// idx=1 时块落首行之后、块与后续行间留一空行，后续行原样后移。
func TestInsertBeforeIndex(t *testing.T) {
	src := "a\nb\nc\n"
	if got := InsertBeforeIndex(src, 1, "X\n"); got != "a\nX\n\nb\nc\n" {
		t.Errorf("自定义落点插入不符:\n--- 期望 ---\n%s\n--- 实际 ---\n%s", "a\nX\n\nb\nc\n", got)
	}
}

// TestFormat gofmt 校验拒写：合法源规范化返回；语法破坏返回错误且错误附
// 改写后源码正文（调用方据此零落盘/零返回）。
func TestFormat(t *testing.T) {
	got, err := Format("anchor_test.go", "package p\n\nfunc f(){}\n")
	if err != nil {
		t.Fatalf("合法源应通过: %v", err)
	}
	if !strings.Contains(got, "func f() {}") {
		t.Errorf("应规范化空格，实际:\n%s", got)
	}

	if _, err := Format("anchor_test.go", "package p\n\nfunc f({\n"); err == nil {
		t.Error("语法破坏应报错")
	} else if !strings.Contains(err.Error(), "--- 改写后 ---") {
		t.Errorf("错误应附改写后源码正文，实际: %v", err)
	} else if !strings.Contains(err.Error(), "func f({") {
		t.Errorf("错误正文应含破坏点源码，实际: %v", err)
	}
}
