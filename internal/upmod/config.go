package upmod

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// CaptureSection 捕获 [modules.<name>] 原文整段（含声明行、到下一节前），
// 供升级失败恢复时原样回写。无段/无文件返回 ("", false)。
func CaptureSection(name, configPath string) (string, bool) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return "", false
	}
	src := string(data)
	section := "\n[modules." + name + "]\n"
	idx := strings.Index(src, section)
	if idx < 0 {
		return "", false
	}
	rest := src[idx+len(section):]
	if end := strings.Index(rest, "\n["); end >= 0 {
		rest = rest[:end]
	}
	return section[1:] + rest, true
}

// ParseUserValues 段内非注释 key=value 行 → map（注释/空行/段声明跳过）。
func ParseUserValues(section string) map[string]string {
	vals := map[string]string{}
	for _, raw := range strings.Split(section, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "//") || strings.HasPrefix(line, "[") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k := strings.TrimSpace(key)
		v := strings.TrimSpace(value)
		if k == "" || v == "" {
			continue
		}
		vals[k] = v
	}
	return vals
}

// ReplayUserValues 配置值回放：把用户已设键写回 install 刚追加的新段。
// 只回写新段中已声明的键——注释形态 `# key = ...`（替换为实值行）或
// 实值行（替换值）；新版未声明的旧键返回 dropped（调用方打警告、
// 不落盘——杜绝未知键引发启动解析报错）。无段返回错误。
func ReplayUserValues(name, configPath string, vals map[string]string) (replayed, dropped []string, err error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, nil, fmt.Errorf("读配置文件失败: %w", err)
	}
	src := string(data)
	section := "\n[modules." + name + "]\n"
	idx := strings.Index(src, section)
	if idx < 0 {
		return nil, nil, fmt.Errorf("配置段 [modules.%s] 不存在（install 应已追加）", name)
	}
	bodyStart := idx + len(section)
	rest := src[bodyStart:]
	tail := ""
	if end := strings.Index(rest, "\n["); end >= 0 {
		rest, tail = rest[:end], rest[end:]
	}

	lines := strings.Split(rest, "\n")
	for key, value := range vals {
		replaced := false
		for i, raw := range lines {
			stripped := strings.TrimSpace(raw)
			if stripped == "" {
				continue
			}
			text := stripped
			if strings.HasPrefix(stripped, "#") {
				text = strings.TrimSpace(strings.TrimPrefix(stripped, "#"))
			}
			if k, _, ok := strings.Cut(text, "="); ok && strings.TrimSpace(k) == key {
				lines[i] = key + " = " + value
				replaced = true
				break
			}
		}
		if replaced {
			replayed = append(replayed, key)
		} else {
			dropped = append(dropped, key)
		}
	}
	sort.Strings(replayed)
	sort.Strings(dropped)

	out := src[:bodyStart] + strings.Join(lines, "\n") + tail
	if err := os.WriteFile(configPath, []byte(out), 0o644); err != nil {
		return nil, nil, fmt.Errorf("写配置文件失败: %w", err)
	}
	return replayed, dropped, nil
}
