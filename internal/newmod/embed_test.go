package newmod

import (
	"strings"
	"testing"
)

// TestTemplatesEmbedded 模板资产内嵌断言：18 个 .tmpl 全量进 embed.FS
// （安装产物不依赖源码磁盘路径——module cache 清理后生成链不断）。
func TestTemplatesEmbedded(t *testing.T) {
	entries, err := templateFS.ReadDir("templates")
	if err != nil {
		t.Fatalf("读内嵌目录失败: %v", err)
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tmpl") {
			n++
		}
	}
	if n != 18 {
		t.Fatalf("内嵌模板应 18 个, 实得 %d", n)
	}
}
