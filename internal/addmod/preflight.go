package addmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// ModuleMarkFile 市场侧模块声明标记（结构化元数据带格式后缀——家族命名
// 规则统一，2026-12-04 收口带后缀形态）。
const ModuleMarkFile = ".mooth-module.toml"

// ModuleMeta 模块安装前置声明（modules/<name>/ModuleMarkFile——市场模块
// 声明对目标模板仓的能力依赖，安装器据此对拍拒绝不兼容基线）。
type ModuleMeta struct {
	Name     string   `toml:"name"`
	Version  string   `toml:"version"`  // 最近一次发布的版本（不带 v；从未发布为空串）
	Requires []string `toml:"requires"` // 「相对路径:特征串」——目标仓源码须含的特征锚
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

// parseModuleMeta 标准 TOML 解析（BurntSushi——与 parseMarketMeta、
// LoadIndex 同库同口径）。严格未知键：拼错的键（如 versoin）直接报错
// 而非静默忽略——这份声明守护安装前置对拍与版本号读取，宁可严报。
func parseModuleMeta(src string) (*ModuleMeta, error) {
	var meta ModuleMeta
	md, err := toml.Decode(src, &meta)
	if err != nil {
		return nil, fmt.Errorf("模块声明解析失败: %w", err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		keys := make([]string, 0, len(unknown))
		for _, k := range unknown {
			keys = append(keys, k.String())
		}
		return nil, fmt.Errorf("模块声明含未知键 %s（修正键名或升级 mooth）", strings.Join(keys, ", "))
	}
	return &meta, nil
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
