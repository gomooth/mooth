package upmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/newmod"
)

// writeConfig 测试夹具：落一个 config.toml，返回路径。
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const cfgWithUserSection = `[app]
id = "x"

[modules.rbac]
strict = false
# 注释行不解析

[other]
k = "v"
`

// TestCaptureSection 捕获原文整段（含声明行，不含下一节）。
func TestCaptureSection(t *testing.T) {
	path := writeConfig(t, cfgWithUserSection)
	section, ok := CaptureSection("rbac", path)
	if !ok {
		t.Fatal("应捕获到 [modules.rbac] 段")
	}
	if !strings.Contains(section, "[modules.rbac]") {
		t.Fatalf("捕获段应含声明行: %q", section)
	}
	if !strings.Contains(section, "strict = false") {
		t.Fatalf("捕获段应含用户值: %q", section)
	}
	if strings.Contains(section, "[other]") {
		t.Fatalf("捕获段不应含下一节: %q", section)
	}

	if _, ok := CaptureSection("absent", path); ok {
		t.Fatal("无段应返回 false")
	}
}

// TestParseUserValues 段内非注释 key=value 解析；注释/空行跳过。
func TestParseUserValues(t *testing.T) {
	section := `[modules.rbac]
strict = false
db_connect = "mysql-a"

# strict = true
// 杂行
`
	vals := ParseUserValues(section)
	if len(vals) != 2 {
		t.Fatalf("恰 2 键: %v", vals)
	}
	if vals["strict"] != "false" || vals["db_connect"] != "\"mysql-a\"" {
		t.Fatalf("键值不符（值保持 TOML 原文含引号）: %v", vals)
	}
}

// TestReplayUserValues 回写：注释键替换为实值行、未声明键 dropped。
func TestReplayUserValues(t *testing.T) {
	path := writeConfig(t, `[app]
id = "x"

[modules.rbac]
# db_connect = "platform"      # 数据库连接名（缺省 platform）
# strict = true                # 未登记路由拦截（fail-secure 缺省）
`)
	replayed, dropped, err := ReplayUserValues("rbac", path, map[string]string{"strict": "false"})
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed) != 1 || replayed[0] != "strict" {
		t.Fatalf("replayed 应恰含 strict: %v", replayed)
	}
	if len(dropped) != 0 {
		t.Fatalf("dropped 应为空: %v", dropped)
	}
	data, _ := os.ReadFile(path)
	cfg := string(data)
	if !strings.Contains(cfg, "strict = false") {
		t.Fatalf("实值行应写入:\n%s", cfg)
	}
	if strings.Contains(cfg, "# strict") {
		t.Fatalf("strict 注释行应被替换:\n%s", cfg)
	}
	if !strings.Contains(cfg, "# db_connect") {
		t.Fatalf("db_connect 注释行应保留:\n%s", cfg)
	}
}

// TestReplayUserValuesDropped 旧键新版未声明：dropped 警告清单、不落盘。
func TestReplayUserValuesDropped(t *testing.T) {
	path := writeConfig(t, `[app]
id = "x"

[modules.rbac]
# strict = true
`)
	replayed, dropped, err := ReplayUserValues("rbac", path, map[string]string{"legacy_flag": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed) != 0 || len(dropped) != 1 || dropped[0] != "legacy_flag" {
		t.Fatalf("未知键应 dropped: replayed=%v dropped=%v", replayed, dropped)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "legacy_flag") {
		t.Fatalf("dropped 键不应落盘:\n%s", string(data))
	}
}

// TestReplayUserValuesReplaceRealValue 新段已有实值行：替换其值。
func TestReplayUserValuesReplaceRealValue(t *testing.T) {
	path := writeConfig(t, `[app]
id = "x"

[modules.rbac]
strict = true
`)
	replayed, dropped, err := ReplayUserValues("rbac", path, map[string]string{"strict": "false"})
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed) != 1 || len(dropped) != 0 {
		t.Fatalf("应替换实值行: %v %v", replayed, dropped)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "strict = false") {
		t.Fatalf("实值行应为用户值:\n%s", string(data))
	}
}

// TestStripModuleConfigSection newmod 剥段路径注入形态：段边界精确、
// 邻段保留、无段幂等、无文件零动作。
func TestStripModuleConfigSection(t *testing.T) {
	path := writeConfig(t, cfgWithUserSection)
	if err := newmod.StripModuleConfigSection("rbac", path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	cfg := string(data)
	if strings.Contains(cfg, "[modules.rbac]") || strings.Contains(cfg, "strict = false") {
		t.Fatalf("段应被剥除:\n%s", cfg)
	}
	if !strings.Contains(cfg, "[app]") || !strings.Contains(cfg, "[other]") {
		t.Fatalf("邻段应保留:\n%s", cfg)
	}

	// 无段幂等
	if err := newmod.StripModuleConfigSection("rbac", path); err != nil {
		t.Fatalf("无段应幂等零动作: %v", err)
	}
	// 无文件零动作
	if err := newmod.StripModuleConfigSection("rbac", filepath.Join(t.TempDir(), "none.toml")); err != nil {
		t.Fatalf("无文件应零动作: %v", err)
	}
}
