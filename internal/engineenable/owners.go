package engineenable

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// OwnersFile 仓根的引擎接线归属文件（mooth 独占维护）：连带启用引擎时在这里
// 登记「引擎 → 引入它的模块」，模块退役时据此判断接线是否还有模块在用。
// 手工接线与旧版 mooth 留下的接线不在表内——归属只认这份文件，不从配置或
// 代码推断。命名规则沿 .mooth-market.toml（结构化元数据带格式后缀）。
const OwnersFile = ".mooth-engines.toml"

// engineMarkerText 注册块标记注释的正文前缀（不含注释符号）：mooth 写入的
// 每个注册块上方都有这样一行，拆除时只认带标记的注册块。
const engineMarkerText = "mooth:engine "

// engineMarker 引擎注册块的标记注释正文（engineMarkerText + 引擎名）。
func engineMarker(engine string) string {
	return engineMarkerText + engine
}

// ownersHeader 归属文件首部的说明注释（每次写入都带上）。
const ownersHeader = "# 引擎接线归属（mooth 独占维护）\n" +
	"# <引擎>.modules = 经 mooth 连带启用该引擎接线的模块；最后一个模块退役时接线随之拆除\n"

// Owners 引擎名 → 引入该引擎接线的模块名列表（登记序，无重复）。
type Owners map[string][]string

// ownerEntry 归属文件里单个引擎表的形状。
type ownerEntry struct {
	Modules []string `toml:"modules"` // 引入该引擎接线的模块
}

// EnginesOf 登记了模块 module 的引擎名（字母序）；未登记返回 nil。
func (o Owners) EnginesOf(module string) []string {
	var engines []string
	for engine, modules := range o {
		if slices.Contains(modules, module) {
			engines = append(engines, engine)
		}
	}
	slices.Sort(engines)
	return engines
}

// LoadOwners 读仓根的归属表。没有归属文件（从未连带启用过引擎的项目）返回
// 空表且不报错。严格解析：文件不是合法 TOML、含未知键、登记了不认识的引擎
// 一律报错——归属表决定模块退役时拆不拆接线，读不懂就不动接线。
func LoadOwners(repoRoot string) (Owners, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, OwnersFile))
	if err != nil {
		if os.IsNotExist(err) {
			return Owners{}, nil
		}
		return nil, fmt.Errorf("读引擎接线归属文件失败: %w", err)
	}
	return parseOwners(string(data))
}

// parseOwners 归属文件文本 → 归属表（解析规则见 LoadOwners）。
func parseOwners(src string) (Owners, error) {
	var entries map[string]ownerEntry
	md, err := toml.Decode(src, &entries)
	if err != nil {
		return nil, fmt.Errorf("引擎接线归属文件（%s）不是合法 TOML: %w", OwnersFile, err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		keys := make([]string, 0, len(unknown))
		for _, k := range unknown {
			keys = append(keys, k.String())
		}
		return nil, fmt.Errorf("引擎接线归属文件（%s）含未知键 %s（修正键名或升级 mooth）", OwnersFile, strings.Join(keys, ", "))
	}
	owners := Owners{}
	for engine, entry := range entries {
		if _, ok := Drivers[engine]; !ok {
			return nil, fmt.Errorf("引擎接线归属文件（%s）登记了未知引擎 %q（修正该文件或升级 mooth）", OwnersFile, engine)
		}
		owners[engine] = entry.Modules
	}
	return owners, nil
}

// AddOwner 登记归属：把模块 module 记为引擎 engine 接线的使用方（已在表中
// 则不重复）。redis 是模板自带的缺省引擎，没有连带启用，不登记。
func AddOwner(repoRoot, engine, module string) error {
	if err := validateOwner(engine, module); err != nil {
		return err
	}
	owners, err := LoadOwners(repoRoot)
	if err != nil {
		return err
	}
	if !slices.Contains(owners[engine], module) {
		owners[engine] = append(owners[engine], module)
	}
	return writeOwners(repoRoot, owners)
}

// ReleaseOwner 释放归属：把模块 module 从引擎 engine 的使用方里移除，返回
// 仍在使用该引擎的模块数。模块不在表中时表不变，返回现有模块数。使用方
// 清空的引擎移出归属表；归属表整体清空时删除归属文件。
func ReleaseOwner(repoRoot, engine, module string) (remaining int, err error) {
	if err := validateOwner(engine, module); err != nil {
		return 0, err
	}
	owners, err := LoadOwners(repoRoot)
	if err != nil {
		return 0, err
	}
	modules := owners[engine]
	if !slices.Contains(modules, module) {
		return len(modules), nil
	}
	remaining = len(modules) - 1
	if remaining == 0 {
		delete(owners, engine)
	} else {
		owners[engine] = slices.DeleteFunc(slices.Clone(modules), func(m string) bool { return m == module })
	}
	if err := writeOwners(repoRoot, owners); err != nil {
		return 0, err
	}
	return remaining, nil
}

// validateOwner 归属登记的参数：引擎须是可连带启用的引擎，模块名不能为空
// （空模块名永远等不到释放，会让接线一直被认作有人在用）。
func validateOwner(engine, module string) error {
	if _, ok := Drivers[engine]; !ok {
		return fmt.Errorf("引擎 %q 不登记接线归属（可登记: kafka, httpsqs, rabbitmq；redis 为缺省已接线）", engine)
	}
	if module == "" {
		return fmt.Errorf("登记引擎 %s 的接线归属需要模块名", engine)
	}
	return nil
}

// writeOwners 整文件重写归属表（引擎表按名排序，mooth 独占维护不留手写
// 排版）；归属表为空时删除归属文件。
func writeOwners(repoRoot string, owners Owners) error {
	target := filepath.Join(repoRoot, OwnersFile)
	if len(owners) == 0 {
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("删除引擎接线归属文件失败: %w", err)
		}
		return nil
	}
	entries := make(map[string]ownerEntry, len(owners))
	for engine, modules := range owners {
		entries[engine] = ownerEntry{Modules: modules}
	}
	var buf bytes.Buffer
	buf.WriteString(ownersHeader)
	if err := toml.NewEncoder(&buf).Encode(entries); err != nil {
		return fmt.Errorf("写引擎接线归属文件失败: %w", err)
	}
	if err := os.WriteFile(target, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("写引擎接线归属文件失败: %w", err)
	}
	return nil
}
