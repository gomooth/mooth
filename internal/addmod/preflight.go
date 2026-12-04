package addmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ModuleMarkFile 市场侧模块声明标记（结构化元数据带格式后缀——家族命名
// 规则统一，2026-12-04 收口带后缀形态）。
const ModuleMarkFile = ".mooth-module.toml"

// ModuleMeta 模块安装前置声明（modules/<name>/ModuleMarkFile——市场模块
// 声明对目标模板仓的能力依赖，安装器据此对拍拒绝不兼容基线）。
type ModuleMeta struct {
	Name     string
	Requires []string // 「相对路径:特征串」——目标仓源码须含的特征锚
}

// LoadModuleMeta 读模块元数据（无文件返回 nil 非错误——无声明不设闸）。
func LoadModuleMeta(moduleRoot string) (*ModuleMeta, error) {
	data, err := os.ReadFile(filepath.Join(moduleRoot, ModuleMarkFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseModuleMeta(string(data))
}

// parseModuleMeta 极简 TOML 子集解析（name 字符串+requires 字符串数组）。
func parseModuleMeta(src string) (*ModuleMeta, error) {
	meta := &ModuleMeta{}
	inArray := false
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if inArray {
			if strings.HasPrefix(line, "]") {
				inArray = false
				continue
			}
			// 数组项：以引号包裹
			inner := strings.Trim(line, ",")
			inner = strings.Trim(strings.TrimSpace(inner), `"`)
			if inner != "" {
				meta.Requires = append(meta.Requires, inner)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "name"):
			meta.Name = strings.Trim(strings.SplitN(line, "=", 2)[1], ` "`)
		case strings.HasPrefix(line, "requires"):
			rest := strings.TrimSpace(strings.SplitN(line, "=", 2)[1])
			if strings.HasPrefix(rest, "[") {
				inArray = true
				rest = strings.TrimPrefix(rest, "[")
				if strings.HasSuffix(rest, "]") {
					rest = strings.TrimSuffix(rest, "]")
					inArray = false
				}
				rest = strings.Trim(rest, ",")
				if item := strings.Trim(strings.TrimSpace(rest), `"`); item != "" {
					meta.Requires = append(meta.Requires, item)
				}
			} else {
				// 单值形态
				if item := strings.Trim(rest, `"`); item != "" {
					meta.Requires = append(meta.Requires, item)
				}
			}
		}
	}
	return meta, nil
}

// CheckFeatures 特征对拍闸：逐条「路径:特征串」读目标仓文件（剥 // 注释
// 行——注释中的特征不算满足），非注释源码精确包含即满足。
// 返回缺失清单（空=全满足）；路径不存在按缺失论。
func CheckFeatures(targetRoot string, requires []string) ([]string, error) {
	var missing []string
	for _, req := range requires {
		path, feature, ok := strings.Cut(req, ":")
		if !ok || path == "" || feature == "" {
			return nil, fmt.Errorf("非法特征声明 %q（形态：路径:特征串）", req)
		}
		data, err := os.ReadFile(filepath.Join(targetRoot, filepath.FromSlash(path)))
		if err != nil {
			missing = append(missing, req)
			continue
		}
		if !containsFeature(string(data), feature) {
			missing = append(missing, req)
		}
	}
	return missing, nil
}

// containsFeature 剥注释后的精确包含。
func containsFeature(src, feature string) bool {
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(line, feature) {
			return true
		}
	}
	return false
}
