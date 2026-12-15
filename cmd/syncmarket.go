package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/gomooth/mooth/internal/marketmod"
	"github.com/spf13/cobra"
)

var (
	syncMarketRemote string
	syncMarketRef    string
	syncMarketDryRun bool
	syncMarketCheck  bool
)

// syncMarketCmd 市场仓基线同步（维护侧命令——在市场仓根执行）。
var syncMarketCmd = &cobra.Command{
	Use:   "sync-market",
	Short: "推进市场仓基线至模板仓最新提交",
	Long: `把市场仓（完整模板同构 clone）的基线推进到模板仓任意提交：
克隆上游 → 基线文件覆盖与删除（overlay 声明的市场自有文件永不触碰）→
模块清单重生成 → tidy + build + test 全量验证 → 锚自检 → 全绿才落一笔
基线推进提交（失败保留现场、不落提交）。

须在市场仓根目录执行（仓内有 .mooth/market.toml 元数据）。

示例:
  mooth sync-market             # 推进至上游默认分支 HEAD
  mooth sync-market --dry-run   # 预演（零写盘）
  mooth sync-market --check     # 漂移守护：基线纪律对拍 + 落后报告（只读）

发布模块前先跑一次本命令（见 release-module）——tag message 建议记
「基线 = 模板仓@<短sha>」。
push 与 tag 由你执行（mooth 不代发布）。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘（cwd=市场仓根）
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		if err := runSyncMarket(syncMarketCheck, syncMarketRemote, syncMarketRef, syncMarketDryRun, os.Stdout); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
	},
}

// runSyncMarket 可测主体（沿 runRegen 先例：错误返回、输出注入）：
// --check=漂移守护双报告（纪律分叉=错误即退出码非零；落后=报告不红），
// 默认=同步闭环。
func runSyncMarket(check bool, remote, ref string, dryRun bool, out io.Writer) error {
	opts := marketmod.Options{Remote: remote, Ref: ref, Out: out, DryRun: dryRun}
	if !check {
		return marketmod.Sync(opts)
	}
	report, err := marketmod.Check(opts)
	if err != nil {
		return err
	}
	if len(report.PinDivergence) > 0 {
		return fmt.Errorf("基线纪律分叉 %d 处——市场侧改动了基线文件（详见报告；恢复原状或推进基线后重跑）", len(report.PinDivergence))
	}
	fmt.Fprintln(out, "✅ 漂移守护通过（纪律零分叉）")
	return nil
}

func init() {
	syncMarketCmd.Flags().StringVar(&syncMarketRemote, "remote", "", "上游模板仓远端（缺省取 .mooth/market.toml 的 upstream）")
	syncMarketCmd.Flags().StringVar(&syncMarketRef, "ref", "", "上游分支/tag（缺省=默认分支 HEAD）")
	syncMarketCmd.Flags().BoolVar(&syncMarketDryRun, "dry-run", false, "预演形态：输出三类清单、零写盘")
	syncMarketCmd.Flags().BoolVar(&syncMarketCheck, "check", false, "漂移守护：基线纪律对拍（分叉=非零退出）+ 落后报告（只读）")
	rootCmd.AddCommand(syncMarketCmd)
}
