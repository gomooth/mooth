package newmod

import (
	"slices"
	"testing"

	"github.com/gomooth/mooth/internal/engineenable"
)

// TestValidEnginesDriversParity 校验面与接线面引擎值域锁定：validEngines 键集
// 去掉缺省引擎 redis（模板已接线、无连带启用——有意不在 Drivers）后，必须与
// engineenable.Drivers 键集相等。双向语义：校验面放行的每个非缺省引擎必须有
// 接线条目；接线面不得出现校验面未放行的引擎。任一侧增引擎而另一侧未跟，
// 本测试红即为门禁信号。
// 测试专用跨包 import：两包平级无依赖方向，锁定的是仓内一致性而非包间契约。
func TestValidEnginesDriversParity(t *testing.T) {
	want := make([]string, 0, len(validEngines))
	for k := range validEngines {
		if k != "redis" {
			want = append(want, k)
		}
	}
	got := make([]string, 0, len(engineenable.Drivers))
	for k := range engineenable.Drivers {
		got = append(got, k)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		t.Errorf("引擎表漂移：校验面非缺省引擎 %v vs 接线面 %v", want, got)
	}
}
