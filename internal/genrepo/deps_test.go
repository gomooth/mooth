package genrepo

import (
	"os"
	"path/filepath"
	"testing"
)

// TestUsesImport 产物目录 import 判定（复验缺陷 #1 的判定层）：walk 扫 .go
// 文本非注释行含 import 路径即真；空目录/不存在目录 false 不报错。
func TestUsesImport(t *testing.T) {
	dir := t.TempDir()
	if UsesImport(dir, "github.com/shopspring/decimal") {
		t.Error("空目录应 false")
	}
	if UsesImport(filepath.Join(dir, "no-such"), "x") {
		t.Error("不存在目录应 false")
	}
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte("package model\n\nimport \"github.com/shopspring/decimal\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !UsesImport(dir, "github.com/shopspring/decimal") {
		t.Error("含 decimal import 应 true")
	}
	if UsesImport(dir, "github.com/other/pkg") {
		t.Error("不含 other import 应 false")
	}
}

// TestMissingImports go.mod 缺失判定（行级子串——go.mod require 块）。
func TestMissingImports(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n\ngo 1.27\n\nrequire (\n\tgithub.com/shopspring/decimal v1.6.0\n)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := MissingImports(dir, []string{"github.com/shopspring/decimal", "github.com/other/pkg"})
	if len(got) != 1 || got[0] != "github.com/other/pkg" {
		t.Errorf("应只缺 other/pkg，实际: %v", got)
	}
	if got := MissingImports(dir, nil); len(got) != 0 {
		t.Errorf("空输入应零缺失，实际: %v", got)
	}
}

// TestEnsureImportsIdempotent 幂等：go.mod 已含全部依赖时零动作零改动
// （不跑 go get/tidy——测试无网络依赖；缺失场景的真拉取归 fresh-clone E2E）。
func TestEnsureImportsIdempotent(t *testing.T) {
	dir := t.TempDir()
	goMod := "module x\n\ngo 1.27\n\nrequire (\n\tgithub.com/shopspring/decimal v1.6.0\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureImports(dir, []string{"github.com/shopspring/decimal"}); err != nil {
		t.Errorf("已含依赖应幂等 nil，实际: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if string(data) != goMod {
		t.Error("幂等场景 go.mod 不应被改动")
	}
}
