// Package importfmt 生成物 import 归一：三段制（std / 三方 / 本项目），
// 段内按路径字母序、本项目（LocalPrefix 前缀）恒为末段。
package importfmt

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"

	"golang.org/x/tools/imports"
)

// LocalPrefix 目标仓 module 前缀（quick-server-template 模板仓——与
// newmod/render.go 的 ModulePath 同源：mooth 是该仓专属脚手架，模板路径
// 全量 server-api/ 前缀，不读目标仓 go.mod 推导）。
const LocalPrefix = "server-api"

// Process 归一格式化生成物：gofmt 超集 + import 三段归位与增删修复。
// path 仅用于错误信息定位，不影响分段判定（LocalPrefix 按路径字符串匹配）。
//
// 注意：x/tools 的 local 前缀经包级变量 imports.LocalPrefix 传递（非
// Options 字段），属全局可变状态——本函数非并发安全，按 mooth CLI
// 单线程生成器的使用约定封闭。
func Process(path string, src []byte) ([]byte, error) {
	imports.LocalPrefix = LocalPrefix
	out, err := processOpts(path, src, false)
	if err != nil {
		return nil, err
	}
	return resegment(out), nil
}

// Format 渲染骨架场景的归一格式化：与 Process 同口径三段归位，但**不做
// import 增删**——模板预留 import（后续追加的函数才引用，如 producer.go
// 基座的 context/mqhelper/xerror）必须保留；Process 会把它们当未用删除，
// 令基座空 import 块整体消失、后续追加报「缺少 import 块」。
//
// 已知内核边角：全部条目皆注释的 import 块（无任何真实条目，输入近乎
// 非法、真实模板恒有真实条目）经内核剥除、注释上提为后续声明 doc——
// 与「不做增删」字面有出入，行为锁定见 TestFormat_AllCommentImportBlock。
func Format(path string, src []byte) ([]byte, error) {
	imports.LocalPrefix = LocalPrefix
	out, err := processOpts(path, src, true)
	if err != nil {
		return nil, err
	}
	return resegment(out), nil
}

func processOpts(path string, src []byte, formatOnly bool) ([]byte, error) {
	// Options 其余字段显式设全：与 nil options 的默认行为对齐——Comments
	// 零值 false 会剥掉全部注释，TabIndent/TabWidth 控制缩进形态。
	return imports.Process(path, src, &imports.Options{
		FormatOnly: formatOnly,
		Comments:   true,
		TabIndent:  true,
		TabWidth:   8,
	})
}

// resegment 把 import 块重建为固定三段：std / 三方 / 本项目（段内按路径
// 字母序）。x/tools 内核（含 -local）只做段内排序与混排拆段，**不强排段
// 序**——纯净多段（模板渲染的典型形态）原样保留；三段终态是本包自有职责。
// import 块内的独立注释行视为惰性行：归属其后首个条目的桶并作为该条目的
// doc（同段、group 前空行分隔——goimports 内核语义）；行尾注释随条目行原样。
// 块定位经 go/parser 的 ImportDecl 判定——裸字符串内顶格 `import (` 文本
// 不是声明，必须逐字保留（终审 Important #1）；解析失败保守不处理。
// 只处理首个括号形态 import 块——多块形态在本链路不可达：Go 语法限定
// import 声明位于文件头（首个非 import 声明后不得再出现），相邻多块则
// 在前段 processOpts 已被 x/tools 合并为单块；单行 import（`import "x"`）
// 无段可归一。
func resegment(src []byte) []byte {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return src
	}
	declStart, declEnd := -1, -1 // 1-based 行号：`import (` 行 / `)` 行
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.IMPORT || !gd.Lparen.IsValid() {
			continue
		}
		declStart = fset.Position(gd.Lparen).Line
		declEnd = fset.Position(gd.Rparen).Line
		break
	}
	if declStart < 0 || declEnd < 0 {
		return src
	}
	lines := strings.Split(string(src), "\n")
	// 0-based：`import (` 行 = lines[declStart-1]，`)` 行 = lines[declEnd-1]，
	// 块体 = lines[declStart : declEnd-1]
	start, end := declStart-1, declEnd-1
	if start < 0 || end >= len(lines) || start >= end {
		return src
	}

	// 收集：条目（含附着其上的前置注释行）按桶归类
	var buckets [3][]entry // 0=std 1=三方 2=本项目

	classify := func(path string) int {
		if path == LocalPrefix || strings.HasPrefix(path, LocalPrefix+"/") {
			return 2
		}
		first := path
		if i := strings.Index(path, "/"); i >= 0 {
			first = path[:i]
		}
		if first != "" && isASCIILetters(first) {
			return 0
		}
		return 1
	}

	lastNonEmpty := func() []entry {
		for i := len(buckets) - 1; i >= 0; i-- {
			if len(buckets[i]) > 0 {
				return buckets[i]
			}
		}
		return nil
	}

	var pending []string // 待附着的注释行
	total := 0
	for _, line := range lines[start+1 : end] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			pending = append(pending, line)
			continue
		}
		path := importPathOf(trimmed)
		if path == "" { // 无法解析的形态：整行附着最近桶尾，保守不丢
			if b := lastNonEmpty(); b != nil {
				b[len(b)-1].comment = append(b[len(b)-1].comment, line)
			}
			continue
		}
		b := classify(path)
		buckets[b] = append(buckets[b], entry{comment: pending, line: line, path: path})
		pending = nil
		total++
	}
	// 块尾孤儿注释（无后续条目）：附着末桶末条目；无任何条目则原样保留整块
	if len(pending) > 0 {
		if b := lastNonEmpty(); b != nil {
			b[len(b)-1].comment = append(b[len(b)-1].comment, pending...)
		} else if total == 0 {
			return src
		}
	}

	for _, b := range buckets { // 桶内按路径字母序（稳定排序，注释随条目走）
		sort.SliceStable(b, func(i, j int) bool { return b[i].path < b[j].path })
	}

	var rebuilt []string
	for _, b := range buckets {
		if len(b) == 0 {
			continue
		}
		if len(rebuilt) > 0 {
			rebuilt = append(rebuilt, "")
		}
		for i, e := range b {
			// 带 doc 注释的条目是一个独立 group（goimports 内核语义：注释行
			// 视为新 group 起点，要求与前段空行分隔）；桶首 group 无需前空行。
			if i > 0 && len(e.comment) > 0 {
				rebuilt = append(rebuilt, "")
			}
			rebuilt = append(rebuilt, e.comment...)
			rebuilt = append(rebuilt, e.line)
		}
	}

	out := make([]string, 0, len(lines))
	out = append(out, lines[:start+1]...)
	out = append(out, rebuilt...)
	out = append(out, lines[end:]...)
	return []byte(strings.Join(out, "\n"))
}

// entry 一个 import 条目及其附着的前置注释行（重建时注释保持在条目上方）。
type entry struct {
	comment []string
	line    string
	path    string
}

// importPathOf 解析 import 条目行的路径（形态：`"p"`、`别名 "p"`、`_ "p"`、
// 可带行尾注释）。取首个完整的引号段（gofmt 产物中路径即此形态）。
func importPathOf(trimmed string) string {
	for _, f := range strings.Fields(trimmed) {
		if len(f) >= 2 && strings.HasPrefix(f, `"`) && strings.HasSuffix(f, `"`) {
			return f[1 : len(f)-1]
		}
	}
	return ""
}

// isASCIILetters 判「纯 ASCII 字母」段（std 判据：域名首段必含点、本地路径
// 首段含连字符，皆非纯字母——与 genrepo splitImports 同口径）。
func isASCIILetters(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return s != ""
}
