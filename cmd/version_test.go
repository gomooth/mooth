package cmd

import (
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/newmod"
	"github.com/gomooth/mooth/internal/preflight"
)

// TestFormatVersion --version 三行输出：mooth 版本行 / module version 行（源码
// 构建说明）/ TemplateLayout 行。TemplateLayout 引用 newmod.TemplateLayoutVersion
// 单源（防漂移——版本常量改了此处自动跟随）。
func TestFormatVersion(t *testing.T) {
	got := formatVersion()
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("应三行输出，实际 %d 行: %q", len(lines), got)
	}
	if !strings.Contains(lines[0], "mooth") {
		t.Errorf("首行应含 mooth，实际: %q", lines[0])
	}
	if !strings.Contains(lines[1], "module version") {
		t.Errorf("次行应含 module version，实际: %q", lines[1])
	}
	// ⑥ legend 动态：测试进程恒 dev → 显示「源码构建」；真 tag/伪版本时无 legend
	if got := preflight.ResolveModuleVersion(); got == "dev" && !strings.Contains(lines[1], "源码构建") {
		t.Errorf("dev 时次行应含「源码构建」legend，实际: %q", lines[1])
	}
	if lines[2] != newmod.TemplateLayoutVersion {
		t.Errorf("第三行应为 %s 单源常量，实际: %q", newmod.TemplateLayoutVersion, lines[2])
	}
	// 非空性：module version 行应带实际解析值（dev 或 tag 版本）
	if !strings.Contains(lines[1], preflight.ResolveModuleVersion()) {
		t.Errorf("次行应含解析的 module 版本，实际: %q", lines[1])
	}
}
