package addmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildTarget 构造伪目标仓（满足/缺一/注释干扰三形态）。
func buildTarget(t *testing.T, withFeatures bool) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withFeatures {
		write("internal/registry/registry.go", "package registry\n\nfunc RegisterAdminRoleCheck(f func() gin.HandlerFunc) {}\nfunc RegisterAdminLoginGate(fn func(ctx, id) bool) {}\n")
		write("internal/config/project.go", "package config\n\ntype ModuleConfig struct {\n\tExtras map[string]interface{}\n}\n")
	} else {
		// 缺闸（旧模板形态：无注入位）
		write("internal/registry/registry.go", "package registry\n\nfunc RegisterRoutes() {}\n")
		write("internal/config/project.go", "package config\n\ntype ModuleConfig struct {\n\tDBConnect string\n}\n")
	}
	return root
}

func TestCheckFeatures(t *testing.T) {
	requires := []string{
		"internal/registry/registry.go:RegisterAdminRoleCheck",
		"internal/registry/registry.go:RegisterAdminLoginGate",
		"internal/config/project.go:Extras map[string]interface{}",
	}

	// 全满足
	missing, err := CheckFeatures(buildTarget(t, true), requires)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Errorf("全满足应零缺失: %v", missing)
	}

	// 缺闸
	missing, err = CheckFeatures(buildTarget(t, false), requires)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 3 {
		t.Errorf("旧形态应 3 缺: %v", missing)
	}

	// 注释干扰：特征只出现在注释里不算满足
	root := t.TempDir()
	p := filepath.Join(root, "internal/registry/registry.go")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("package registry\n\n// TODO: func RegisterAdminRoleCheck 将来加\n"), 0o644)
	missing, err = CheckFeatures(root, []string{"internal/registry/registry.go:RegisterAdminRoleCheck"})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 {
		t.Error("注释中的特征串不算满足（剥注释匹配）")
	}

	// 无元数据（空 requires）零缺失
	missing, err = CheckFeatures(buildTarget(t, false), nil)
	if err != nil || len(missing) != 0 {
		t.Errorf("无声明跳过: %v %v", missing, err)
	}
}

// TestModuleMarkFileSuffix 契约名钉测：结构化声明标记带格式后缀（家族
// 命名规则统一）。
func TestModuleMarkFileSuffix(t *testing.T) {
	if ModuleMarkFile != ".mooth-module.toml" {
		t.Fatalf("ModuleMarkFile = %q, want .mooth-module.toml", ModuleMarkFile)
	}
}

// TestLoadModuleMetaVersionAndStrict 版本键与严格未知键：声明含 version 键
// 读出版本串；不含为空串；拼错键（versoin）直接报错且信息点名该键。
func TestLoadModuleMetaVersionAndStrict(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ModuleMarkFile), []byte(`
name = "rbac"
version = "0.2.0"
requires = ["internal/registry/registry.go:RegisterAdminRoleCheck"]
`), 0o644)
	meta, err := LoadModuleMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Version != "0.2.0" {
		t.Errorf("Version = %q, want 0.2.0", meta.Version)
	}

	// 不含 version 键：空串
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, ModuleMarkFile), []byte(`
name = "rbac"
`), 0o644)
	meta, err = LoadModuleMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Version != "" {
		t.Errorf("Version = %q, want 空串", meta.Version)
	}

	// 未知键：报错且信息点名
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, ModuleMarkFile), []byte(`
name = "rbac"
versoin = "0.2.0"
`), 0o644)
	_, err = LoadModuleMeta(dir)
	if err == nil {
		t.Fatal("未知键应报错")
	}
	if !strings.Contains(err.Error(), "versoin") {
		t.Errorf("错误信息应点名未知键 versoin: %v", err)
	}
}

// TestLoadModuleMeta 元数据解析（TOML 极简形态：requires 数组）。
func TestLoadModuleMeta(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ModuleMarkFile), []byte(`
# 模块安装前置声明
name = "rbac"
requires = [
    "internal/registry/registry.go:RegisterAdminRoleCheck",
    "internal/config/project.go:Extras map[string]interface{}",
]
`), 0o644)

	meta, err := LoadModuleMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "rbac" || len(meta.Requires) != 2 {
		t.Fatalf("解析形态: %+v", meta)
	}

	// 无元数据文件：nil 非错误
	meta, err = LoadModuleMeta(t.TempDir())
	if err != nil || meta != nil {
		t.Errorf("无元数据应 nil: %v %v", meta, err)
	}
}
