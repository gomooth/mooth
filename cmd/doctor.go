package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gomooth/mooth/internal/preflight"
	"github.com/spf13/cobra"
)

var (
	doctorJSON    bool
	doctorOffline bool
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "一键体检（版本配套/config 完整性/引擎接线/编译）",
	Long: `在 quick-server-template 根目录执行的一键体检（只读零写入）：
模板仓识别、layout 版本对拍、config 完整性、引擎接线一致性
（engines.go 已注册引擎核对 go.mod 依赖行与驱动钉版）、编译与静态检查、
已装市场模块更新检查（--offline 跳过联网部分）。

分级: 运行时确定红 = fail（退出码 1）；上手未完成/可容错 = warn；无对象 = skip。
--json 输出机器读格式（AI/脚本消费，字段稳定）。

示例:
  mooth doctor
  mooth doctor --json
  mooth doctor --offline`,
	Run: func(cmd *cobra.Command, args []string) {
		rep := preflight.RunDoctor(".", preflight.DoctorOptions{Offline: doctorOffline})
		if doctorJSON {
			if err := writeDoctorJSON(rep, os.Stdout); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
		} else {
			fmt.Print(renderDoctor(rep))
		}
		if rep.HasFail() {
			os.Exit(1)
		}
	},
}

func init() {
	doctorCmd.Flags().BoolVar(&doctorJSON, "json", false, "输出 JSON（机器读，AI/脚本消费）")
	doctorCmd.Flags().BoolVar(&doctorOffline, "offline", false, "离线体检（跳过市场模块联网更新检查）")
}

// statusSymbol 人读行式符号。
func statusSymbol(st preflight.Status) string {
	switch st {
	case preflight.StatusOK:
		return "✔"
	case preflight.StatusWarn:
		return "⚠"
	case preflight.StatusFail:
		return "✘"
	default:
		return "−"
	}
}

// renderDoctor 人读渲染：mooth 自身信息头 + 每检查一行 + 末尾汇总。
func renderDoctor(rep preflight.Report) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "mooth %s / %s\n", rep.Mooth.ModuleVersion, rep.Mooth.LayoutVersion)
	var nOK, nWarn, nFail, nSkip int
	for _, c := range rep.Checks {
		switch c.Status {
		case preflight.StatusOK:
			nOK++
		case preflight.StatusWarn:
			nWarn++
		case preflight.StatusFail:
			nFail++
		default:
			nSkip++
		}
		fmt.Fprintf(&sb, "%s %-8s %s\n", statusSymbol(c.Status), c.Check, c.Detail)
	}
	fmt.Fprintf(&sb, "\n汇总: %d ok / %d warn / %d fail / %d skip（fail 时退出码 1）\n", nOK, nWarn, nFail, nSkip)
	return sb.String()
}

// writeDoctorJSON --json 路径：Report 直 marshal（json tag 已定稳定 schema）。
func writeDoctorJSON(rep preflight.Report, w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
