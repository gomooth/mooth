// list.go 市场模块目录发现：读市场仓根索引文件并与 modules/ 树
// 双向对拍（防索引漂移），逐条目聚合 .mooth-module 的依赖面声明。
// 索引是目录卡片（人/AI 快速判断）；依赖面唯一权威在 .mooth-module，
// 索引不复述（复述必漂移）。
package addmod

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
)

// indexFile 市场仓根的目录索引落点（mooth list-modules 数据源；
// 命名规则沿 .mooth-market.toml——结构化元数据带格式后缀）。
const indexFile = ".mooth-index.toml"

// ModuleEntry 市场目录单模块条目（--json 输出字段稳定，供 AI/脚本消费）。
type ModuleEntry struct {
	Name         string   `toml:"name" json:"name"`
	Description  string   `toml:"description" json:"description"`
	Version      string   `toml:"version" json:"version"`             // 模块形态版本（出厂件空串=随模板演进）
	EcodeSegment string   `toml:"ecode_segment" json:"ecode_segment"` // 模块码区间（如 101000-101999；目录展示层，码权威在模块 internal/ecode）
	Factory      bool     `toml:"factory" json:"factory"`             // 出厂模块（随模板仓演进，非市场安装形态）
	Requires     []string `toml:"-" json:"requires"`                  // 依赖面（从 .mooth-module 实时聚合，索引不复述）
}

// Drift 索引与树的对拍漂移（任一侧非空即红）。
type Drift struct {
	TreeOnly  []string `json:"tree_only"`  // 树有目录而索引无条目（漏登记）
	IndexOnly []string `json:"index_only"` // 索引有条目而树无目录（索引幻觉）
}

// indexFile 结构化解析形态（[[module]] 数组表）。
type indexFileData struct {
	Module []ModuleEntry `toml:"module"`
}

// LoadIndex 读市场源目录索引并双向对拍：条目按 name 排序返回；
// requires 逐条目从 modules/<name>/.mooth-module 聚合（无声明=空，
// 非错误）。缺索引文件报错指路（不静默降级扫树——降级会把漏登记
// 伪装成正常输出）。
func LoadIndex(source string) ([]ModuleEntry, Drift, error) {
	var drift Drift

	data, err := os.ReadFile(filepath.Join(source, indexFile))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, drift, fmt.Errorf("市场源 %s 缺 %s（索引是 list 数据源；换源或升级 mooth）", source, indexFile)
		}
		return nil, drift, fmt.Errorf("读索引文件失败: %w", err)
	}
	var idx indexFileData
	md, err := toml.Decode(string(data), &idx)
	if err != nil {
		return nil, drift, fmt.Errorf("索引解析失败: %w", err)
	}
	// 严格未知键（沿市场元数据先例——拼错的键直接报错而非静默忽略）
	if unknown := md.Undecoded(); len(unknown) > 0 {
		keys := make([]string, 0, len(unknown))
		for _, k := range unknown {
			keys = append(keys, k.String())
		}
		return nil, drift, fmt.Errorf("索引含未知键 %s（修正键名或升级 mooth）", joinQuoted(keys))
	}
	// 条目名健壮性：空名会成幽灵漂移、重名会双输出——手工维护件与
	// 未知键同口径严格（报错点名）
	seen := map[string]bool{}
	for _, m := range idx.Module {
		if m.Name == "" {
			return nil, drift, fmt.Errorf("索引含空 name 条目（补全 name 或删除条目）")
		}
		if seen[m.Name] {
			return nil, drift, fmt.Errorf("索引含重名条目 %q（每模块一条——修正重复）", m.Name)
		}
		seen[m.Name] = true
	}

	// 树侧目录集合（modules.go 等非目录项天然排除）
	entries, err := os.ReadDir(filepath.Join(source, "modules"))
	if err != nil {
		return nil, drift, fmt.Errorf("读市场源 modules 目录失败: %w", err)
	}
	treeDirs := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			treeDirs[e.Name()] = true
		}
	}

	// 双向对拍
	indexed := map[string]bool{}
	for _, m := range idx.Module {
		indexed[m.Name] = true
		if !treeDirs[m.Name] {
			drift.IndexOnly = append(drift.IndexOnly, m.Name)
		}
	}
	for name := range treeDirs {
		if !indexed[name] {
			drift.TreeOnly = append(drift.TreeOnly, name)
		}
	}
	sort.Strings(drift.IndexOnly)
	sort.Strings(drift.TreeOnly)

	// requires 聚合 + 排序输出
	for i := range idx.Module {
		meta, err := LoadModuleMeta(filepath.Join(source, "modules", idx.Module[i].Name))
		if err != nil {
			return nil, drift, fmt.Errorf("读模块 %s 依赖声明失败: %w", idx.Module[i].Name, err)
		}
		if meta != nil {
			idx.Module[i].Requires = meta.Requires
		}
	}
	sort.Slice(idx.Module, func(i, j int) bool { return idx.Module[i].Name < idx.Module[j].Name })
	return idx.Module, drift, nil
}

// joinQuoted 逗号连接的引号形态（错误信息用）。
func joinQuoted(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%q", s)
	}
	return out
}
