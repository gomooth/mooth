package tmplup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ReadModuleName 读目标仓 go.mod 的 module 名。入口闸据此对拍：非
// server-api 即硬报错（模块改名支持未实现，指路保留模块名——改名树的
// 平台壳 import 前缀与装时基线全量分叉，三方合并无从判等）。
func ReadModuleName(repoRoot string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("读 go.mod 失败（cwd 应为目标仓根）: %w", err)
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "module ") {
			name := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if name == "" {
				break
			}
			return name, nil
		}
	}
	return "", fmt.Errorf("go.mod 缺 module 声明")
}
