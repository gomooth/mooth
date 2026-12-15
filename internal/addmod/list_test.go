package addmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildMiniMarket 手工搭迷你市场仓（索引+modules 树，不经 git）。
// treeEntries 追加目录名可制造树侧漂移；indexExtra 追加索引幽灵条目
// 可制造索引侧漂移。
func buildMiniMarket(t *testing.T, treeExtras, indexExtras []string) string {
	t.Helper()
	root := t.TempDir()

	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	index := `# 市场模块目录索引
[[module]]
name = "account"
description = "出厂：用户·角色·权限"
ecode_segment = "10000-10999"
factory = true

[[module]]
name = "rbac"
description = "成品：菜单·部门·数据权限"
ecode_segment = "101000-101999"
factory = false

[[module]]
name = "notify"
description = "零依赖示例"
ecode_segment = "102000-102999"
factory = false
`
	for _, extra := range indexExtras {
		index += "\n[[module]]\nname = \"" + extra + "\"\ndescription = \"幽灵\"\necode_segment = \"\"\nfactory = false\n"
	}
	write(".mooth/index.toml", index)

	write("modules/account/module.go", "package account\n\nvar Module interface{}\n")
	write("modules/rbac/module.go", "package rbac\n\nvar Module interface{}\n")
	write("modules/rbac/.mooth-module.toml", "name = \"rbac\"\nrequires = [\n    \"internal/registry/registry.go:func RegisterAdminRoleCheck\",\n]\n")
	write("modules/notify/module.go", "package notify\n\nvar Module interface{}\n")
	write("modules/notify/.mooth-module.toml", "name = \"notify\"\n")
	write("modules/modules.go", "package modules\n")
	for _, extra := range treeExtras {
		write("modules/"+extra+"/module.go", "package "+extra+"\n\nvar Module interface{}\n")
	}
	return root
}

func TestLoadIndexBasics(t *testing.T) {
	root := buildMiniMarket(t, nil, nil)

	entries, drift, err := LoadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.TreeOnly) != 0 || len(drift.IndexOnly) != 0 {
		t.Errorf("对拍应零漂移: %+v", drift)
	}
	if len(entries) != 3 {
		t.Fatalf("条目数应 3: %d", len(entries))
	}
	// 按 name 排序
	if entries[0].Name != "account" || entries[1].Name != "notify" || entries[2].Name != "rbac" {
		t.Errorf("条目应按 name 排序: %s %s %s", entries[0].Name, entries[1].Name, entries[2].Name)
	}
	// 字段（version 键已退役：条目 Version 空串，版本事实由 Enrich 从 tag 取）
	if entries[2].Description != "成品：菜单·部门·数据权限" || entries[2].Version != "" ||
		entries[2].EcodeSegment != "101000-101999" || entries[2].Factory {
		t.Errorf("rbac 字段错: %+v", entries[2])
	}
	if !entries[0].Factory {
		t.Errorf("account 应为出厂: %+v", entries[0])
	}
	// requires 从模块声明聚合
	if len(entries[2].Requires) != 1 || !strings.Contains(entries[2].Requires[0], "RegisterAdminRoleCheck") {
		t.Errorf("rbac requires 应聚合: %v", entries[2].Requires)
	}
	if len(entries[1].Requires) != 0 {
		t.Errorf("notify 无 requires 声明应空: %v", entries[1].Requires)
	}
}

func TestLoadIndexDriftTreeOnly(t *testing.T) {
	root := buildMiniMarket(t, []string{"orphan"}, nil)

	_, drift, err := LoadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.TreeOnly) != 1 || drift.TreeOnly[0] != "orphan" {
		t.Errorf("树侧漂移应含 orphan: %+v", drift)
	}
	if len(drift.IndexOnly) != 0 {
		t.Errorf("索引侧应零漂移: %+v", drift)
	}
}

func TestLoadIndexDriftIndexOnly(t *testing.T) {
	root := buildMiniMarket(t, nil, []string{"ghost"})

	_, drift, err := LoadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift.IndexOnly) != 1 || drift.IndexOnly[0] != "ghost" {
		t.Errorf("索引侧漂移应含 ghost: %+v", drift)
	}
	if len(drift.TreeOnly) != 0 {
		t.Errorf("树侧应零漂移: %+v", drift)
	}
}

func TestLoadIndexUnknownKey(t *testing.T) {
	root := buildMiniMarket(t, nil, nil)
	// 索引塞未知键——严格解析应报错（沿市场元数据严格未知键先例）
	path := filepath.Join(root, ".mooth", "index.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, []byte("typo_key = 1\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := LoadIndex(root); err == nil {
		t.Fatal("未知键应报错（严格解析防拼写漂移）")
	}
}

func TestLoadIndexDuplicateName(t *testing.T) {
	root := buildMiniMarket(t, nil, nil)
	path := filepath.Join(root, ".mooth", "index.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 追加与既有 notify 重名的条目
	dup := "\n[[module]]\nname = \"notify\"\ndescription = \"重复\"\necode_segment = \"\"\nfactory = false\n"
	if err := os.WriteFile(path, append(data, []byte(dup)...), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err = LoadIndex(root)
	if err == nil || !strings.Contains(err.Error(), "notify") {
		t.Fatalf("重名条目应报错点名: %v", err)
	}
}

func TestLoadIndexEmptyName(t *testing.T) {
	root := buildMiniMarket(t, nil, nil)
	path := filepath.Join(root, ".mooth", "index.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	empty := "\n[[module]]\nname = \"\"\ndescription = \"空名\"\necode_segment = \"\"\nfactory = false\n"
	if err := os.WriteFile(path, append(data, []byte(empty)...), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err = LoadIndex(root)
	if err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("空名条目应报错: %v", err)
	}
}

func TestLoadIndexMissingFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadIndex(root); err == nil {
		t.Fatal("缺索引文件应报错指路（不静默降级扫树）")
	} else if !strings.Contains(err.Error(), ".mooth/index.toml") {
		t.Errorf("错误应点名索引文件: %v", err)
	}
}

func TestListModulesReadsLegacyIndex(t *testing.T) {
	// 仅旧落点 .mooth-index.toml（未迁移市场仓）→ 双读兜底仍可列
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".mooth-index.toml", "[[module]]\nname = \"rbac\"\ndescription = \"成品\"\necode_segment = \"101000-101999\"\nfactory = false\n")
	write("modules/rbac/module.go", "package rbac\n\nvar Module interface{}\n")

	entries, drift, err := LoadIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "rbac" {
		t.Errorf("仅旧落点应可列: %+v", entries)
	}
	if len(drift.IndexOnly) != 0 || len(drift.TreeOnly) != 0 {
		t.Errorf("应零漂移: %+v", drift)
	}

	// 新旧均无 → 报错点名新落点 .mooth/index.toml（指路迁移后的权威路径）
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err = LoadIndex(root)
	if err == nil || !strings.Contains(err.Error(), ".mooth/index.toml") {
		t.Fatalf("缺索引报错应点名 .mooth/index.toml: %v", err)
	}
}
