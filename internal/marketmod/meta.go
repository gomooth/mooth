// Package marketmod 市场仓基线同步：把市场仓（完整模板同构 clone）的
// 基线推进到模板仓任意提交。包内四件事——元数据（.mooth/market.toml）
// 解析、基线四分类集运算、git 操作层、Sync/Check 编排。
package marketmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/gomooth/mooth/internal/moothpaths"
)

// metaFile 市场仓基线元数据落点（.mooth/ 收拢，mooth 独占维护；旧落点
// .mooth-market.toml 经 Resolve 双读兜底）。命名规则：结构化元数据文档
// 带格式后缀（编辑器/工具/AI 即识）；单值标记（如 .mooth/layout）不带。
const metaFile = moothpaths.MetaFile

// MarketMeta 市场仓基线元数据。
type MarketMeta struct {
	Upstream string   `toml:"upstream"` // 上游远端 URL
	Baseline string   `toml:"baseline"` // 最近同步的模板仓完整 sha
	Overlay  []string `toml:"overlay"`  // 市场自有路径/目录前缀清单
}

// LoadMarketMeta 读市场仓元数据（.mooth/market.toml，旧落点
// .mooth-market.toml 兜底；均无返回 nil 非错误——非市场仓形态的判定
// 归 Sync 前置）。
func LoadMarketMeta(root string) (*MarketMeta, error) {
	rel, _ := moothpaths.Resolve(root, moothpaths.MetaFile, moothpaths.LegacyMetaFile)
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseMarketMeta(string(data))
}

// parseMarketMeta 标准库级 TOML 解析（BurntSushi——与模板仓 config 同库
// 同版本）。严格未知键：拼错的键（如 overlays）直接报错而非静默忽略
// ——这份文件守护破坏性同步的 overlay 正确性，宁可严报。
func parseMarketMeta(src string) (*MarketMeta, error) {
	var meta MarketMeta
	md, err := toml.Decode(src, &meta)
	if err != nil {
		return nil, fmt.Errorf("市场元数据解析失败: %w", err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		keys := make([]string, 0, len(unknown))
		for _, k := range unknown {
			keys = append(keys, k.String())
		}
		return nil, fmt.Errorf("市场元数据含未知键 %s（拼错会使 overlay 保护失效——修正键名或升级 mooth）", strings.Join(keys, ", "))
	}
	return &meta, nil
}
