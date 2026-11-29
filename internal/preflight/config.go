// config 行级 TOML 只读解析（doctor 专用）：不引 TOML 库（mooth 无该依赖，
// engineenable.hasTomlSection 行级先例同风格）；只读段头与 engine 赋值行，
// 深解析随 config 结构演化会过时——doctor 只查段存在性与引擎值。
package preflight

import (
	"strings"
)

// hasTomlSection 段头行级判断（trimmed 相等——防注释/值文本误命中）。
func hasTomlSection(src string, header string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.TrimSpace(line) == header {
			return true
		}
	}
	return false
}

// readEngineValue 读 `[section]` 段内 engine 赋值行的值（去引号 trim）：
// (value, sectionFound)。段不存在返回 ("", false)；段存在但无 engine 行
// 返回 ("", true)（值空——语义归引擎检查层：consumer 空=运行时归一 redis，
// producer 空=懒构造合法）。注释行跳过。
func readEngineValue(src string, section string) (string, bool) {
	inSection := false
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inSection = trimmed == "["+section+"]"
			continue
		}
		if inSection {
			if key, val, ok := splitTomlAssign(trimmed); ok && key == "engine" {
				return strings.Trim(strings.TrimSpace(val), "\""), true
			}
		}
	}
	return "", false
}

// splitTomlAssign 拆 key = value 赋值行（无等号或键空返回 false）。
func splitTomlAssign(line string) (string, string, bool) {
	idx := strings.Index(line, "=")
	if idx <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:idx]), tomlValue(strings.TrimSpace(line[idx+1:])), true
}

// tomlValue 取 TOML 值：引号值取引号内内容（内联注释自然剥离——`"redis" # x`
// 取 redis）；裸值取 `#` 注释前段 trim（终审 Minor #3）。
func tomlValue(raw string) string {
	if strings.HasPrefix(raw, `"`) {
		if end := strings.Index(raw[1:], `"`); end >= 0 {
			return raw[1 : 1+end]
		}
	}
	if idx := strings.Index(raw, "#"); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(raw)
}
