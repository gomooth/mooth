package addmod

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// StructField 模型结构体单字段快照（破坏闸对拍单元）。
type StructField struct {
	Name string // 字段名（嵌入字段=类型名）
	Type string // 类型表达式文本
	Tag  string // tag 规范形（strconv.Quote 归一——双引号/反引号同义写法不误报）
}

// ModelSnapshot 模型字段集快照：结构体名 → 字段集（跨文件按名聚合——
// 文件怎么拆与破坏闸无关）。
type ModelSnapshot map[string][]StructField

// SnapshotModels 模块结构快照（破坏闸基座，装时与升级时同源）：
//   - 模型结构体：internal/model/*.go 顶层结构体，键为结构体名（同名结构体
//     出现在两个文件即报错并指出两个文件名）
//   - 枚举取值：internal/attr/*.go 里每个类型声明的常量块取值名（按声明顺序）
//   - 错误码：internal/ecode/*.go 常量声明中的数值文本（const 字面量与
//     构造调用首参数值两种形态）
//   - 路由注册：模块内各面 router.go 文件里 `<recv>.<HTTP动词>("<路径>"`
//     的每一次注册记一条，元素为「动词 + 路径」（如 GET /:id、POST ""），
//     排序后返回——不去重，删掉单个动词或单个面的注册才会在闸上现形
//
// 对应目录/文件缺失时该类快照为空；单文件语法错返回错误。
func SnapshotModels(moduleRoot string) (ModelSnapshot, map[string][]string, map[string]string, []string, error) {
	models, err := snapshotStructs(moduleRoot)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	enums, err := snapshotEnums(moduleRoot)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	codes, err := snapshotCodes(moduleRoot)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	routes, err := snapshotRoutes(moduleRoot)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return models, enums, codes, routes, nil
}

// isGoSource 非 _test.go 的 Go 源文件：测试侧声明（含外部测试包的同名类型
// 与常量）不进快照——否则重名硬错误会被测试文件触发。
func isGoSource(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

// snapshotStructs 模型结构体快照：结构体名 → 字段集；同名结构体跨文件报错。
func snapshotStructs(moduleRoot string) (ModelSnapshot, error) {
	dir := filepath.Join(moduleRoot, "internal", "model")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ModelSnapshot{}, nil
		}
		return nil, fmt.Errorf("读 model 目录失败: %w", err)
	}
	snap := ModelSnapshot{}
	prevFile := map[string]string{} // 结构体名 → 首次声明所在文件（重名报错点名用）
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !isGoSource(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				if _, dup := snap[ts.Name.Name]; dup {
					return nil, fmt.Errorf("结构体 %s 在两个文件中重复声明: %s 与 %s（快照键必须唯一）", ts.Name.Name, prevFile[ts.Name.Name], filepath.Base(path))
				}
				prevFile[ts.Name.Name] = filepath.Base(path)
				snap[ts.Name.Name] = structFields(st)
			}
		}
	}
	return snap, nil
}

// structFields 提取结构体字段集（AST 原序；嵌入字段名=类型名）。
func structFields(st *ast.StructType) []StructField {
	var fields []StructField
	for _, field := range st.Fields.List {
		tag := ""
		if field.Tag != nil {
			tag = canonicalStringLit(field.Tag.Value)
		}
		typeText := exprText(field.Type)
		if len(field.Names) > 0 {
			for _, name := range field.Names {
				fields = append(fields, StructField{Name: name.Name, Type: typeText, Tag: tag})
			}
			continue
		}
		fields = append(fields, StructField{Name: typeText, Type: typeText, Tag: tag})
	}
	return fields
}

// exprText 类型表达式文本（go/printer 紧凑形态）。
func exprText(e ast.Expr) string {
	var sb strings.Builder
	_ = printer.Fprint(&sb, token.NewFileSet(), e)
	return sb.String()
}

// canonicalStringLit 字面量归一为 strconv.Quote 形态（同义异形不误报）；
// 非常规字面量按原文返回。
func canonicalStringLit(v string) string {
	if u, err := strconv.Unquote(v); err == nil {
		return strconv.Quote(u)
	}
	return v
}

// snapshotEnums 枚举取值快照：internal/attr/*.go 每个类型声明的常量取值名
// （按声明顺序；块内无显式类型的常量继承前一条的类型）。
func snapshotEnums(moduleRoot string) (map[string][]string, error) {
	dir := filepath.Join(moduleRoot, "internal", "attr")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读 attr 目录失败: %w", err)
	}
	typeNames := map[string]bool{}
	files := []*ast.File{}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !isGoSource(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
		files = append(files, f)
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok {
					typeNames[ts.Name.Name] = true
				}
			}
		}
	}
	enums := map[string][]string{}
	for _, f := range files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			cur := "" // 块内继承：无显式类型的常量沿用前一条的类型名
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				if vs.Type != nil {
					cur = exprText(vs.Type)
				}
				if cur == "" || !typeNames[cur] {
					continue
				}
				for _, name := range vs.Names {
					if name.Name == "_" {
						continue // iota 块的占位名不是取值，不进快照
					}
					enums[cur] = append(enums[cur], name.Name)
				}
			}
		}
	}
	return enums, nil
}

// snapshotCodes 错误码快照：internal/ecode/*.go 常量声明中的数值文本——
// const 字面量（CodeX = 101001）与构造调用首参（CodeX = xcode.New...（101001, ...））
// 两种形态；首参非数值的声明不入快照。
func snapshotCodes(moduleRoot string) (map[string]string, error) {
	dir := filepath.Join(moduleRoot, "internal", "ecode")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读 ecode 目录失败: %w", err)
	}
	codes := map[string]string{}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !isGoSource(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
				continue
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				// 多名声明（var A, B = 101001, 101002）按位置取值，不得把
				// 首值安给所有名字；单名与构造调用形态走 firstIntLiteral
				for i, name := range vs.Names {
					var num string
					if i < len(vs.Values) {
						num = firstIntLiteral(vs.Values[i : i+1])
					}
					if num == "" {
						continue
					}
					codes[name.Name] = num
				}
			}
		}
	}
	return codes, nil
}

// firstIntLiteral 值表达式清单里的首个整数字面量文本：直接字面量，或构造
// 调用的首参数（错误码构造形态 NewWithMessage(101001, ...)）；调用首参非
// 数值不算（避免误抓第二参起的无关数值）。
func firstIntLiteral(values []ast.Expr) string {
	for _, v := range values {
		switch e := v.(type) {
		case *ast.BasicLit:
			if e.Kind == token.INT {
				return e.Value
			}
		case *ast.CallExpr:
			if len(e.Args) == 0 {
				continue
			}
			if lit, ok := e.Args[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
				return lit.Value
			}
		}
	}
	return ""
}

// routeVerbs 路由注册的 HTTP 动词（gin 语义）。
var routeVerbs = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "DELETE": true,
	"PATCH": true, "HEAD": true, "OPTIONS": true, "ANY": true,
}

// snapshotRoutes 路由注册快照：模块内各面 router.go 文件里
// `<recv>.<HTTP动词>("<路径>"` 的每一次注册记一条，元素为「动词 + 路径」
// （如 GET /:id、POST ""），排序后返回——不去重：同一路径下删单个动词、
// 多个面里删单个面的注册，都要在升级闸上现形。
func snapshotRoutes(moduleRoot string) ([]string, error) {
	var routes []string
	err := filepath.Walk(moduleRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Base(path) != "router.go" {
			return nil
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return fmt.Errorf("解析 %s 失败: %w", path, perr)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !routeVerbs[sel.Sel.Name] {
				return true
			}
			if _, ok := sel.X.(*ast.Ident); !ok {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			p := lit.Value
			if u, uerr := strconv.Unquote(lit.Value); uerr == nil {
				p = u
			}
			routes = append(routes, sel.Sel.Name+" "+strconv.Quote(p))
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(routes)
	return routes, nil
}
