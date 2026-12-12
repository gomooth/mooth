package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

// listOptions list-modules 的旗标集合（结构体形态——运行面测试直呼不经过
// cobra 全局变量）。
type listOptions struct {
	Source    string // 本地市场源路径（--source；优先级最高）
	Remote    string // 市场仓远端（--remote；空=缺省 github.com/gomooth/modules）
	Version   string // 已退役旗标（--version；保留注册防旧脚本硬崩，设了即报错）
	JSON      bool   // --json 机器读输出
	Installed bool   // --installed 已装视角（只看本机装了什么、什么状态）
}

// listModulesCmd 市场模块目录发现（只读零写入；不跑 preflight——那是
// 写盘前置闸，list 是发现面）。
var listModulesCmd = &cobra.Command{
	Use:   "list-modules",
	Short: "列出市场仓可安装模块（读目录索引，双向对拍防漂移）",
	Long: `读取市场仓根的 .mooth-index.toml 目录索引并与 modules/ 树双向对拍：
条目含名称/描述/版本/号段/出厂标记，依赖面从各模块 .mooth-module 实时
聚合（索引不复述——单一权威）。索引与树不一致即红（树有索引无=漏登记；
索引有树无=索引幻觉），退出码 1。版本事实由各模块自己的 tag 承载：
成品件显示市场源最新发布版（最新 tag 之后子树有改动标 +未发布；
无发布版显示 未发布），出厂件显示（随模板）。

--json 输出机器读格式（AI/脚本消费，字段稳定）：{modules: [...], drift: {...}}，
每模块含 version/unreleased/installed 键。

--installed 切已装视角：只列本机已安装的市场模块及其安装态（已最新/
可升级/未发布内容，基线对拍市场源判定）；须在模板仓根目录执行。
--version 已退役（整仓 tag 取版已下线）——旗标保留注册防旧脚本硬崩，
设了即报错。

源解析与 add-module 同族：--source 本地路径直通（优先级最高）；
否则 --remote（缺省 github.com/gomooth/modules）取缺省分支（每次重拉）。

示例:
  mooth list-modules
  mooth list-modules --source /path/to/modules-clone
  mooth list-modules --installed
  mooth list-modules --json`,
	Run: func(cmd *cobra.Command, args []string) {
		os.Exit(runListModules(os.Stdout, os.Stderr, listFlags))
	},
}

// listFlags cobra 旗标绑定的运行参数（init 里注册，Run 里消费）。
var listFlags listOptions

// runListModules 执行发现面。错误行统一走 errOut（stderr）：--json 模式
// stdout 是机器契约（只放 JSON，错误不污染）；人读模式同样走 stderr
// （Unix 惯例——命令族错误流统一属后续统一项，本命令先行）。
// 退出码：成功与「有可升级模块」均为 0（发现面不是闸）；错误与索引
// 漂移为 1。返回退出码。
func runListModules(out, errOut io.Writer, opts listOptions) int {
	// 退役旗标闸：--version 保留注册只为旧脚本不硬崩，语义上不再收版本
	if strings.TrimSpace(opts.Version) != "" {
		fmt.Fprintf(errOut, "❌ --version 已退役：整仓 tag 取版已下线，目录源恒取缺省分支（模块版本由各模块自己的 tag 承载）——去掉 --version 重试；本地开发态用 --source 指市场仓路径\n")
		return 1
	}

	// 已装视角的顺序闸：modules/ 目录存在性（目标是否模板仓根）先于目录源
	// 解析——目录源解析可能联网克隆，目标不对时等一次无谓的网络尝试才报错
	// 属浪费；非已装视角顺序不变。
	modulesDir := newmod.DefaultModulesDir
	if opts.Installed {
		if _, err := os.Stat(modulesDir); err != nil {
			fmt.Fprintf(errOut, "❌ 未找到 %s 目录（已装视角请在模板仓根目录执行）\n", modulesDir)
			return 1
		}
	}

	// 目录源解析：恒取缺省分支当前内容（Version=modver.Head；索引是
	// 发现面，不按版本取版）。已装视角下目录源不可达不整条失败——警告一行
	// 后改按各模块基线源巡检；其余视角源失败即退出。
	res, err := addmod.Resolve(addmod.Options{
		Source:  opts.Source,
		Remote:  opts.Remote,
		Version: modver.Head,
	})
	var entries []addmod.ModuleEntry
	var drift addmod.Drift
	srcFailed := false // 目录源不可达/索引读不了：已装视角不再拿它当巡检 override
	if err != nil {
		if !opts.Installed {
			fmt.Fprintf(errOut, "❌ %v\n", err)
			return 1
		}
		srcFailed = true
		fmt.Fprintf(errOut, "⚠️ 目录源不可达（%v）——已装视角改按各模块基线源巡检\n", err)
	} else {
		entries, drift, err = addmod.LoadIndex(res.Dir)
		if err != nil {
			if !opts.Installed {
				fmt.Fprintf(errOut, "❌ %v\n", err)
				return 1
			}
			srcFailed = true
			fmt.Fprintf(errOut, "⚠️ 目录索引读取失败（%v）——已装视角改按各模块基线源巡检\n", err)
			entries, drift = nil, addmod.Drift{}
		} else if warnings := addmod.Enrich(entries, res.Dir); len(warnings) > 0 {
			// 版本事实富化：成品件填最新发布版与未发布事实；单模块发现失败
			// 只告警（stderr 一行一条），发现面不因单模块失败整体报错
			for _, w := range warnings {
				fmt.Fprintf(errOut, "⚠️ %s\n", w)
			}
		}
	}

	if opts.Installed {
		// 已装视角：目标必须是模板仓根（modules/ 目录存在，上方已闸），
		// 叠加本机安装态后只留已装条目；override 用 --source/--remote（市场视角
		// 与巡检判定同源——都不传则各模块按自己的基线源逐源判定）
		// 巡检 override：--source 优先、--remote 次之；目录源坏了不再拿
		// Source 当 override（恒 unknown 毫无信息量），降级 --remote，
		// 仍空则逐模块按各自基线源判定
		override := opts.Source
		if override == "" || srcFailed {
			override = opts.Remote
		}
		full, warnings, err := addmod.EnrichInstalled(entries, modulesDir, override)
		if err != nil {
			fmt.Fprintf(errOut, "❌ %v\n", err)
			return 1
		}
		for _, w := range warnings {
			fmt.Fprintf(errOut, "⚠️ %s\n", w)
		}
		installed := installedOnly(full)
		if opts.JSON {
			if err := encodeListJSON(out, errOut, installed, drift); err != nil {
				return 1
			}
		} else if len(installed) == 0 {
			fmt.Fprintln(out, "未安装任何市场模块（安装：mooth add-module <name>；查看可装清单：mooth list-modules）")
		} else {
			fmt.Fprint(out, renderInstalled(installed))
		}
	} else if opts.JSON {
		if err := encodeListJSON(out, errOut, entries, drift); err != nil {
			return 1
		}
	} else {
		fmt.Fprint(out, renderListModules(res.Dir, entries, drift))
	}

	// 索引漂移两视角同口径：任一侧非空即红
	if len(drift.TreeOnly) > 0 || len(drift.IndexOnly) > 0 {
		return 1
	}
	return 0
}

// installedOnly 从富化后的全量条目里滤出已装条目（Installed 非 nil）；
// 恒返回非 nil 切片（零安装时 --json 的 modules 是 [] 而非 null）。
func installedOnly(entries []addmod.ModuleEntry) []addmod.ModuleEntry {
	out := make([]addmod.ModuleEntry, 0)
	for _, e := range entries {
		if e.Installed != nil {
			out = append(out, e)
		}
	}
	return out
}

// encodeListJSON 机器读输出（顶层结构两视角同一：modules + drift）。
func encodeListJSON(out, errOut io.Writer, entries []addmod.ModuleEntry, drift addmod.Drift) error {
	payload := struct {
		Modules []addmod.ModuleEntry `json:"modules"`
		Drift   addmod.Drift         `json:"drift"`
	}{Modules: entries, Drift: drift}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintf(errOut, "❌ JSON 输出失败: %v\n", err)
		return err
	}
	return nil
}

func init() {
	listModulesCmd.Flags().StringVar(&listFlags.Source, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	listModulesCmd.Flags().StringVar(&listFlags.Remote, "remote", "", "市场仓远端地址（缺省 github.com/gomooth/modules）")
	listModulesCmd.Flags().StringVar(&listFlags.Version, "version", "", "已退役（整仓 tag 取版已下线；保留注册防旧脚本硬崩，设了即报错）")
	listModulesCmd.Flags().BoolVar(&listFlags.JSON, "json", false, "输出 JSON（机器读，AI/脚本消费）")
	listModulesCmd.Flags().BoolVar(&listFlags.Installed, "installed", false, "已装视角：只列本机已安装的市场模块及安装态（须在模板仓根执行）")
	rootCmd.AddCommand(listModulesCmd)
}

// renderListModules 市场视角人读渲染：源信息头 + 逐条目一行（名称/版本
// 事实/号段/出厂标记/描述）+ 依赖面明细 + 漂移警告 + 汇总。
func renderListModules(src string, entries []addmod.ModuleEntry, drift addmod.Drift) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "市场模块目录（源: %s）\n", src)
	for _, m := range entries {
		version := m.Version
		switch {
		case m.Factory:
			// 出厂件随模板仓演进（非市场安装形态）
			version = "（随模板）"
		case version == "":
			// 无发布版的成品件：市场源还没有该模块的 tag
			version = "未发布"
		case m.Unreleased != nil && *m.Unreleased:
			// 最新 tag 之后子树有改动（发布待打版）
			version += "+未发布"
		}
		factory := "否"
		if m.Factory {
			factory = "是"
		}
		segment := m.EcodeSegment
		if segment == "" {
			segment = "-"
		}
		fmt.Fprintf(&sb, "%-12s %-14s %-16s 出厂:%s  %s\n", m.Name, version, segment, factory, m.Description)
	}

	// 依赖面明细（有声明的条目）
	var withReq []addmod.ModuleEntry
	for _, m := range entries {
		if len(m.Requires) > 0 {
			withReq = append(withReq, m)
		}
	}
	if len(withReq) > 0 {
		sb.WriteString("\n依赖面（目标模板仓能力锚）:\n")
		for _, m := range withReq {
			reqs := append([]string{}, m.Requires...)
			sort.Strings(reqs)
			fmt.Fprintf(&sb, "  %s: %s\n", m.Name, strings.Join(reqs, "; "))
		}
	}

	nDrift := len(drift.TreeOnly) + len(drift.IndexOnly)
	if nDrift > 0 {
		fmt.Fprintf(&sb, "\n⚠️ 索引漂移（树与目录不一致，退出码 1）:\n")
		if len(drift.TreeOnly) > 0 {
			fmt.Fprintf(&sb, "  树有索引无（漏登记）: %s\n", strings.Join(drift.TreeOnly, ", "))
		}
		if len(drift.IndexOnly) > 0 {
			fmt.Fprintf(&sb, "  索引有条目树无目录（索引幻觉）: %s\n", strings.Join(drift.IndexOnly, ", "))
		}
	}
	fmt.Fprintf(&sb, "\n汇总: %d 模块 / %d 漂移（非零即红）\n", len(entries), nDrift)
	return sb.String()
}

// renderInstalled 已装视角人读渲染：表头 + 逐模块一行（名称/已装版本/
// 市场源最新发布/安装态）。状态文案统一走 modver.Describe（不另造口径）。
func renderInstalled(entries []addmod.ModuleEntry) string {
	var sb strings.Builder
	sb.WriteString("已安装的市场模块\n")
	fmt.Fprintf(&sb, "%-12s %-13s %-13s %s\n", "模块", "已装", "最新发布", "状态")
	for _, e := range entries {
		fmt.Fprintf(&sb, "%-12s %-13s %-13s %s\n",
			e.Name,
			installedVersionDisplay(e.Name, e.Installed),
			latestDisplay(e.Installed),
			installedStateText(e.Name, e.Installed))
	}
	return sb.String()
}

// installedVersionDisplay 已装版本列：ref 形态经 modver.Display（非 tag
// 引用追加 +head 后缀）；local:/旧格式等无 ref 记录原样展示。
func installedVersionDisplay(name string, inst *addmod.InstalledInfo) string {
	if inst == nil || inst.Version == "" || inst.Ref == "" {
		if inst == nil {
			return "-"
		}
		return inst.Version
	}
	return modver.Display(modver.Installed{Name: name, Version: inst.Version, Ref: inst.Ref, Format: 3})
}

// latestDisplay 市场源最新发布列（拿不到时占位横线）。
func latestDisplay(inst *addmod.InstalledInfo) string {
	if inst == nil || inst.Latest == "" {
		return "-"
	}
	return inst.Latest
}

// installedStateText 状态列：由安装态事实重构 modver.Status 后交给
// modver.Describe 出文案（状态口径单一权威在 modver）。
func installedStateText(name string, inst *addmod.InstalledInfo) string {
	behind := -1
	if inst != nil && inst.Behind != nil {
		behind = *inst.Behind
	}
	state := modver.StateUnknown
	if inst != nil {
		state = modver.State(inst.State)
	}
	version, latest := "", ""
	if inst != nil {
		version, latest = inst.Version, inst.Latest
	}
	return modver.Describe(modver.Status{
		Module:  name,
		Version: version,
		Latest:  latest,
		State:   state,
		Behind:  behind,
	})
}
