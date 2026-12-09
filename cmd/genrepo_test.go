package cmd

import (
	"strings"
	"testing"
)

// TestGenRepoPrintsDoneOnce gen-repo 成功路径的「生成完成」只在命令层打印一次，
// 且在依赖补齐与收尾自检都通过之后。
func TestGenRepoPrintsDoneOnce(t *testing.T) {
	t.Chdir(miniFixture)
	out, _ := captureOut(t, func() {
		if err := finishGenRepo("order"); err != nil {
			t.Errorf("mini fixture 应通过收尾自检，实际: %v", err)
		}
	})
	if got := strings.Count(out, "生成完成"); got != 1 {
		t.Errorf("「生成完成」应恰打印一次，实际 %d 处:\n%s", got, out)
	}
}
