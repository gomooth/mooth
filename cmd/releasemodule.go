package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/relmod"
	"github.com/spf13/cobra"
)

var (
	releaseModuleBump    string
	releaseModuleVersion string
	releaseModuleDryRun  bool
)

// releaseModuleCmd 市场模块发布（维护侧命令——在市场仓根执行）。
var releaseModuleCmd = &cobra.Command{
	Use:   "release-module <name>",
	Short: "发布市场模块新版本（校验链全绿才写盘：推进声明版本 + 归档变更记录 + 提交 + 打模块 tag）",
	Long: `把市场仓里某模块的当前内容发布为新版本：
校验链（市场形态 → 工作树干净 → 旗标互斥 → 目录索引 → 版本推导 →
子树确有变更 → 变更记录「未发布」条目 → 声明未被手改 → 快照对拍与
变更分级 → 锚自检 → tidy+build+test → 新鲜度）全部通过才写盘：
推进 .mooth-module 的 version、把 CHANGELOG「未发布」节归档为版本节、
落一笔发布提交并打附注 tag（<模块>/v<版本>，含模板基线留痕，未推送）。
写盘前失败自动恢复原状；提交成功而打 tag 失败时给出补救命令。

须在市场仓根目录执行（根下有 .mooth-market.toml 元数据）。
--bump 与 --version 必须且只能给其一；首个版本必须 --version。

示例:
  mooth release-module rbac --bump minor      # 自动推导下一版本
  mooth release-module rbac --version 1.0.0   # 显式目标版本
  mooth release-module rbac --version 0.1.0 --dry-run   # 预演（零写盘）

发布前先跑一次 sync-market 对齐基线。push 与 tag 推送由你执行。`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘（cwd=市场仓根，沿 sync-market 先例）
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		if code := runReleaseModule(relmod.Options{
			MarketRoot: ".",
			Name:       args[0],
			Bump:       releaseModuleBump,
			Version:    releaseModuleVersion,
			DryRun:     releaseModuleDryRun,
			Out:        os.Stdout,
		}); code != 0 {
			os.Exit(code)
		}
	},
}

// runReleaseModule 可测主体（沿 runSyncMarket 先例：退出码返回、输出注入）：
// 预演走 Prepare（零写盘）渲染计划；实发走 Release。渲染由命令层统一负责
// （Release 内建输出关掉，防重复）。ErrNothingToRelease 不红——照实说明
// 已是最新发布版并以 0 结束。
func runReleaseModule(opts relmod.Options) int {
	out := opts.Out
	opts.Out = nil // 渲染收敛到本函数（Release 的内建输出会与这里重复）
	var (
		plan *relmod.Plan
		err  error
	)
	if opts.DryRun {
		plan, err = relmod.Prepare(opts)
	} else {
		plan, err = relmod.Release(opts)
	}
	if err != nil {
		if errors.Is(err, relmod.ErrNothingToRelease) {
			fmt.Fprintf(out, "✅ 模块 %s 已是最新发布版（%s），无需发布\n", opts.Name, latestReleased(opts.MarketRoot, opts.Name))
			return 0
		}
		fmt.Fprintf(out, "❌ %v\n", err)
		return 1
	}
	fmt.Fprint(out, plan.Render(opts.DryRun))
	return 0
}

// latestReleased 模块最新正式发布版（版本发现失败返回空串——文案降级不阻断）。
func latestReleased(root, name string) string {
	tags, err := modver.Tags(root, name)
	if err != nil {
		return ""
	}
	return modver.Latest(tags)
}

func init() {
	releaseModuleCmd.Flags().StringVar(&releaseModuleBump, "bump", "", "变更分级 patch|minor|major（自动推导目标版本；与 --version 互斥，必给其一）")
	releaseModuleCmd.Flags().StringVar(&releaseModuleVersion, "version", "", "显式目标版本（如 0.3.0；与 --bump 互斥；首个版本必给）")
	releaseModuleCmd.Flags().BoolVar(&releaseModuleDryRun, "dry-run", false, "预演形态：输出发布计划、零写盘")
	rootCmd.AddCommand(releaseModuleCmd)
}
