package addmod

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// StructField 模型结构体单字段快照（破坏闸对拍单元）。
type StructField struct {
	Name string // 字段名（嵌入字段=类型名）
	Type string // 类型表达式文本
	Tag  string // tag 规范形（strconv.Quote 归一——双引号/反引号同义写法不误报）
}

// ModelSnapshot 模型字段集快照：相对模块根的文件路径 → 结构体名 → 字段集。
type ModelSnapshot map[string]map[string][]StructField

// SnapshotModels 解析 moduleRoot/internal/model/*.go 顶层 type 声明中的
// 结构体字段集——升级破坏闸基座（装时快照与升级时对拍同源）。
// 无 model 目录返回空快照零错误；单文件语法错返回错误。
func SnapshotModels(moduleRoot string) (ModelSnapshot, error) {
	dir := filepath.Join(moduleRoot, "internal", "model")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ModelSnapshot{}, nil
		}
		return nil, fmt.Errorf("读 model 目录失败: %w", err)
	}
	snap := ModelSnapshot{}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
		}
		fileSnap := map[string][]StructField{}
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
				fileSnap[ts.Name.Name] = structFields(st)
			}
		}
		if len(fileSnap) > 0 {
			rel, err := filepath.Rel(moduleRoot, path)
			if err != nil {
				return nil, fmt.Errorf("相对路径计算失败: %w", err)
			}
			snap[filepath.ToSlash(rel)] = fileSnap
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
