// installed.go 已装市场模块巡检：扫 modules/ 树收集带安装基线的市场模块，
// 逐模块向其基线源做版本发现并判定安装态（list-modules 与 doctor 共用数据面）。
// 只读零写入——巡检面不做任何修复动作。
package addmod

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/gomooth/mooth/internal/modver"
)

// Installed 一条已装市场模块记录（目录名 + 基线）。
type Installed struct {
	Name     string    // 模块名
	Root     string    // 模块根目录
	Baseline *Baseline // 安装基线（nil 不会出现在 LoadInstalled 结果里）
}

// Enrich 就地给目录条目填版本事实：成品件（factory=false）向市场源做版本
// 发现，Version 填最新正式版（无发布版为空）；source 是本地目录时再判
// 未发布事实（HEAD 相对最新正式版 tag 子树有差异）。某模块发现失败只留
// 一条告警、Version 留空——目录面不因单模块失败整体报错。
func Enrich(entries []ModuleEntry, source string) (warnings []string) {
	isDir := false
	if fi, err := os.Stat(source); err == nil && fi.IsDir() {
		isDir = true
	}
	for i := range entries {
		e := &entries[i]
		if e.Factory {
			continue
		}
		tags, err := modver.Tags(source, e.Name)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("模块 %s 版本发现失败: %v", e.Name, err))
			continue
		}
		e.Version = modver.Latest(tags)
		if isDir {
			unrel, err := modver.Unreleased(source, e.Name, e.Version)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("模块 %s 未发布判定失败: %v", e.Name, err))
				continue
			}
			e.Unreleased = &unrel
		}
	}
	return warnings
}

// LoadInstalled 扫 modulesDir 逐目录收集带安装基线的市场模块：出厂模块即使
// 重装落了基线也不列入（出厂件随模板演进，非市场安装形态）；无基线的目录
// 跳过（存量安装形态）；基线读不了的模块名进 corrupt。结果按 name 排序。
func LoadInstalled(modulesDir string) (installed []Installed, corrupt []string) {
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return nil, nil // 目录不存在=零安装形态
	}
	for _, e := range entries {
		if !e.IsDir() || FactoryModules[e.Name()] {
			continue
		}
		root := filepath.Join(modulesDir, e.Name())
		b, err := LoadBaseline(root)
		if err != nil {
			corrupt = append(corrupt, e.Name())
			continue
		}
		if b == nil {
			continue
		}
		installed = append(installed, Installed{Name: e.Name(), Root: root, Baseline: b})
	}
	sort.Slice(installed, func(i, j int) bool { return installed[i].Name < installed[j].Name })
	sort.Strings(corrupt)
	return installed, corrupt
}

// Inspect 逐模块巡检安装态：override 非空统一用它作市场源；否则各模块用
// NormalizeSource 归一自己的基线源（缓存路径还原远端），归一为空时回退
// DefaultRemote 并留一条警告（私有市场仓存量基线会拿官方版本表比对——
// 提示显式 --remote）。返回状态列与警告行；每模块一次版本发现、逐源独立
// ——一源失败只影响自己（unknown）。
func Inspect(list []Installed, override string) ([]modver.Status, []string) {
	out := make([]modver.Status, 0, len(list))
	var warnings []string
	for _, it := range list {
		src := override
		if src == "" {
			src = NormalizeSource(it.Baseline.Source)
			if src == "" {
				warnings = append(warnings, fmt.Sprintf(
					"模块 %s 的基线源无法归一（缓存已清且非官方市场指纹）——已回退官方市场仓比对；如使用私有市场仓请显式 --remote", it.Name))
				src = DefaultRemote
			}
		}
		tags, tagsErr := modver.Tags(src, it.Name)
		out = append(out, modver.Evaluate(modver.Installed{
			Name:    it.Name,
			Version: it.Baseline.Version,
			Ref:     it.Baseline.Ref,
			Format:  inspectFormatOf(it.Baseline.Format),
		}, tags, tagsErr))
	}
	return out, warnings
}

// inspectFormatOf 基线快照格式映射到 modver 安装记录格式：快照格式 1（模型键
// 嵌套的旧快照）与 2 同属旧格式（无法按 ref 比对），映射 modver 的旧格式编号；
// 快照格式 3 起为 ref 形态原样透传。
func inspectFormatOf(baselineFormat int) int {
	if baselineFormat < 3 {
		return 2
	}
	return baselineFormat
}

// EnrichInstalled 给目录条目填本机安装态（返回新切片，入参不被就地修改）；
// 已装但目录里没有的模块追加为条目（状态无法确定）。corrupt 模块不进巡检
// 列，但以警告行摆上台面（指路重装获得基线）——已装视角不再静默略去。
func EnrichInstalled(entries []ModuleEntry, modulesDir, override string) ([]ModuleEntry, []string, error) {
	installed, corrupt := LoadInstalled(modulesDir)
	var warnings []string
	for _, name := range corrupt {
		warnings = append(warnings, fmt.Sprintf(
			"模块 %s 安装基线损坏——remove-module 后 add-module 重装获得基线", name))
	}

	out := make([]ModuleEntry, len(entries))
	copy(out, entries)
	byName := map[string]int{}
	for i := range out {
		byName[out[i].Name] = i
	}

	statuses, inspectWarnings := Inspect(installed, override)
	warnings = append(warnings, inspectWarnings...)
	for i, st := range statuses {
		info := &InstalledInfo{
			Version: st.Version,
			Ref:     installed[i].Baseline.Ref,
			Head:    st.Head,
			State:   string(st.State),
			Latest:  st.Latest,
		}
		if st.Behind >= 0 {
			behind := st.Behind
			info.Behind = &behind
		}
		if idx, ok := byName[st.Module]; ok {
			out[idx].Installed = info
			continue
		}
		// 已装但目录里没有：追加为条目（状态「无法确定」的目录事实兜底）
		out = append(out, ModuleEntry{Name: st.Module, Installed: info})
		byName[st.Module] = len(out) - 1
	}

	return out, warnings, nil
}
