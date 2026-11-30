// Package anchor mooth 改写既有 Go 源文件的锚点插入原语（newmod 与 engineenable
// 共享）：行级锚查找、锚前插入、归一格式化校验拒写。收敛前两包各自实现逐字重复
// 约 30 行（B6 切词分叉同款风险面），自本包起唯一实现。行为契约（I1 先例）：
// 锚匹配一律行级 trimmed 前缀——全文子串会被含锚文本的行误命中，注释化的锚
// （`// // NOTE: ...`）trimmed 后不以锚文本开头不误命中；插入几何一律块尾
// TrimRight、块与锚行间留一空行（gofmt 稳定）、插入点前既有内容原样保留。
package anchor

import (
	"fmt"
	"strings"

	"github.com/gomooth/mooth/internal/importfmt"
)

// LineIndex 首个行级 trimmed 前缀匹配任一锚的行号；无匹配返回 -1。前缀匹配
// 兼容锚行尾注（如「（保持释放链登记收尾）」）。空锚集恒返回 -1（调用方
// 回退链据此降级）。
func LineIndex(lines []string, anchors ...string) int {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		for _, a := range anchors {
			if strings.HasPrefix(trimmed, a) {
				return i
			}
		}
	}
	return -1
}

// InsertBefore 在首个命中的锚行前插入 block（插入几何见 InsertBeforeIndex）。
// 无锚命中返回 ok=false——锚缺失不是异常而是调用方的回退信号：newmod 走
// 回退链（旧单锚 → Register 行后），AppendTopicConst/appendProducerFunc 落
// 文件尾，engineenable 各自措辞报错。
func InsertBefore(src, block string, anchors ...string) (string, bool) {
	lines := strings.Split(src, "\n")
	idx := LineIndex(lines, anchors...)
	if idx < 0 {
		return "", false
	}
	return InsertBeforeIndex(src, idx, block), true
}

// InsertBeforeIndex 在 src 第 idx 行（0 基）之前插入 block：块尾 TrimRight、
// 块与后续行间留一空行（gofmt 稳定），第 idx 行起原样后移。行号由调用方给出
// ——InsertBefore 传锚命中行，newmod 回退链传 `func Register() {` 行的次行
// （块落函数体首），共用同一插入几何。
func InsertBeforeIndex(src string, idx int, block string) string {
	lines := strings.Split(src, "\n")
	blockLines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(blockLines)+1)
	out = append(out, lines[:idx]...)
	out = append(out, blockLines...)
	out = append(out, "")
	out = append(out, lines[idx:]...)
	return strings.Join(out, "\n")
}

// Format 归一校验并规范化（importfmt 委托：gofmt 超集 + import 三段归位）。
// path 为改写目标文件的真实路径——x/tools 用它解析 import 候选（空串时按
// 进程 cwd 解析，补 import 行为不可控；终审 Minor 清偿项）。
// 语法破坏返回错误且不带规范化文本（调用方「校验拒写」：不落盘/不返回改写
// 结果）；错误已附改写后源码正文，调用方以 fmt.Errorf 上下文前缀 + %w 包装
// 即得各自措辞（模块装配文件 / topics / producer / engines.go 等）。
func Format(path, src string) (string, error) {
	formatted, err := importfmt.Process(path, []byte(src))
	if err != nil {
		return "", fmt.Errorf("%w\n--- 改写后 ---\n%s", err, src)
	}
	return string(formatted), nil
}
