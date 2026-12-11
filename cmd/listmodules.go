package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/gomooth/mooth/internal/addmod"
	"github.com/spf13/cobra"
)

var (
	listModuleSource  string
	listModuleRemote  string
	listModuleVersion string
	listModuleJSON    bool
)

// listModulesCmd 市场模块目录发现（只读零写入；不跑 preflight——那是
// 写盘前置闸，list 是发现面）。
var listModulesCmd = &cobra.Command{
	Use:   "list-modules",
	Short: "列出市场仓可安装模块（读目录索引，双向对拍防漂移）",
	Long: `读取市场仓根的 .mooth-index.toml 目录索引并与 modules/ 树双向对拍：
条目含名称/描述/版本/号段/出厂标记，依赖面从各模块 .mooth-module 实时
聚合（索引不复述——单一权威）。索引与树不一致即红（树有索引无=漏登记；
索引有树无=索引幻觉），退出码 1。

--json 输出机器读格式（AI/脚本消费，字段稳定）：{modules: [...], drift: {...}}。

源解析与 add-module 同族：--source 本地路径直通（优先级最高）；
否则 --remote（缺省 github.com/gomooth/modules）浅克隆，--version
取 tag（tag 缓存复用；缺省=默认分支 HEAD 每次重拉）。

示例:
  mooth list-modules
  mooth list-modules --source /path/to/modules-clone
  mooth list-modules --json`,
	Run: func(cmd *cobra.Command, args []string) {
		os.Exit(runListModules(os.Stdout, os.Stderr, listModuleSource, listModuleRemote, listModuleVersion, listModuleJSON))
	},
}

// runListModules 执行发现面。错误行统一走 errOut（stderr）：--json 模式
// stdout 是机器契约（只放 JSON，错误不污染）；人读模式同样走 stderr
// （Unix 惯例——命令族错误流统一属后续统一项，本命令先行）。返回退出码。
func runListModules(out, errOut io.Writer, source, remote, version string, jsonMode bool) int {
	res, err := addmod.Resolve(addmod.Options{
		Source:  source,
		Remote:  remote,
		Version: version,
	})
	if err != nil {
		fmt.Fprintf(errOut, "❌ %v\n", err)
		return 1
	}
	entries, drift, err := addmod.LoadIndex(res.Dir)
	if err != nil {
		fmt.Fprintf(errOut, "❌ %v\n", err)
		return 1
	}

	if jsonMode {
		payload := struct {
			Modules []addmod.ModuleEntry `json:"modules"`
			Drift   addmod.Drift         `json:"drift"`
		}{Modules: entries, Drift: drift}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err != nil {
			fmt.Fprintf(errOut, "❌ JSON 输出失败: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprint(out, renderListModules(res.Dir, entries, drift))
	}
	if len(drift.TreeOnly) > 0 || len(drift.IndexOnly) > 0 {
		return 1
	}
	return 0
}

func init() {
	listModulesCmd.Flags().StringVar(&listModuleSource, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	listModulesCmd.Flags().StringVar(&listModuleVersion, "version", "", "远端 tag 取版（如 v0.4.0；缺省=默认分支 HEAD）")
	listModulesCmd.Flags().StringVar(&listModuleRemote, "remote", "", "市场仓远端地址（缺省 github.com/gomooth/modules）")
	listModulesCmd.Flags().BoolVar(&listModuleJSON, "json", false, "输出 JSON（机器读，AI/脚本消费）")
	rootCmd.AddCommand(listModulesCmd)
}

// renderListModules 人读渲染：源信息头 + 逐条目一行 + 依赖面明细 +
// 漂移警告 + 汇总。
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
			// 版本字段退役形态：无模块级版本号，取版走市场仓整仓 tag
			// （--version，README 版本语义）——渲染随仓而非留空列
			version = "（随仓）"
		}
		factory := "否"
		if m.Factory {
			factory = "是"
		}
		segment := m.EcodeSegment
		if segment == "" {
			segment = "-"
		}
		fmt.Fprintf(&sb, "%-12s %-10s %-16s 出厂:%s  %s\n", m.Name, version, segment, factory, m.Description)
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
