package preflight

import (
	"testing"
)

// TestReadEngineValueEdgeCases 值解析边角（终审 Minor #3）：内联注释取引号内
// 值；无引号值支持；段边界外同键不误读。
func TestReadEngineValueEdgeCases(t *testing.T) {
	cfg := `[consumer]
engine = "redis" # 内联注释：缺省引擎

[other]
engine = "kafka"
`
	cases := []struct {
		section string
		want    string
		found   bool
	}{
		{"consumer", "redis", true}, // 内联注释剥离
		{"other", "kafka", true},    // 其他段不受干扰
		{"producer", "", false},     // 段不存在
	}
	for _, tc := range cases {
		got, found := readEngineValue(cfg, tc.section)
		if got != tc.want || found != tc.found {
			t.Errorf("readEngineValue(%q): want (%q,%v) got (%q,%v)", tc.section, tc.want, tc.found, got, found)
		}
	}
}

// TestEnginesCheckCaseInsensitive 引擎名大小写归一（平台 normalizeEngine
// 大小写不敏感；doctor 字面比较会把 "Redis" 误报未知引擎——终审 Minor #3）。
func TestEnginesCheckCaseInsensitive(t *testing.T) {
	cfg := "[consumer]\nengine = \"Redis\"\n\n[producer]\nengine = \"redis\"\n"
	st, detail := enginesCheck(cfg, "package x", "module x\n")
	if st != StatusOK {
		t.Errorf("Redis 大写应归一为 redis 恒已接线（与平台行为一致），实际 %s: %s", st, detail)
	}
}
