package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/genapi"
)

// miniFixture 可编译的最小项目（收尾自检真跑 go build 与 go vet）。
var miniFixture = filepath.Join("..", "internal", "preflight", "testdata", "mini")

// TestGenAPIPrintsDoneOnce gen-api 成功路径的「生成完成」只在命令层打印一次，
// 且在有文件写入并通过收尾自检之后；预演与零改动各自打印结果，不报完成，
// 也不跑收尾自检（放在无 go.mod 的目录下，跑了必报错）。
func TestGenAPIPrintsDoneOnce(t *testing.T) {
	written := genapi.RunReport{Written: []string{"modules/order/userapi/product/controller.go"}}

	t.Run("有写入且自检通过", func(t *testing.T) {
		t.Chdir(miniFixture)
		out, _ := captureOut(t, func() {
			if err := finishGenAPI(written, false); err != nil {
				t.Errorf("mini fixture 应通过收尾自检，实际: %v", err)
			}
		})
		if got := strings.Count(out, "生成完成"); got != 1 {
			t.Errorf("「生成完成」应恰打印一次，实际 %d 处:\n%s", got, out)
		}
	})

	for name, tc := range map[string]struct {
		report genapi.RunReport
		dryRun bool
		want   string
	}{
		"预演不报完成":   {report: written, dryRun: true, want: "预演完成"},
		"没有写入不报完成": {want: "未改动任何文件"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			out, _ := captureOut(t, func() {
				if err := finishGenAPI(tc.report, tc.dryRun); err != nil {
					t.Errorf("没有可验证的对象，不应跑收尾自检，实际: %v", err)
				}
			})
			if got := strings.Count(out, "生成完成"); got != 0 {
				t.Errorf("不应打印「生成完成」，实际 %d 处:\n%s", got, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("应打印 %q，实际:\n%s", tc.want, out)
			}
		})
	}
}
