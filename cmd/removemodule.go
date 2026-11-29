package cmd

import (
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var removeModuleDryRun bool

var removeModuleCmd = &cobra.Command{
	Use:   "remove-module <name>",
	Short: "退役领域模块（删树 + 重生成清单）",
	Long: `删除 modules/<name> 整棵模块子树并重生成装配清单。

编排：名字校验 → 存在性 → 外围依赖扫描（AST 级 import）→ 删除 → 清单重生成。
依赖非零将拒绝删除并列出调用方（先解除引用再退役）。
数据面不碰库：已建表残留，自行 drop；ecode 号段随删除自动释放。

示例:
  mooth remove-module order
  mooth remove-module order --dry-run

缺参不进交互模式（破坏性命令，参数必须显式）。`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍（E 波甲）：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		name := args[0]
		if err := validateRemoveArgs(name); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}

		if err := newmod.RemoveModule(newmod.RemoveOptions{
			Name:   name,
			DryRun: removeModuleDryRun,
		}); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		// 收尾编译自检（E 波乙）：dry-run 不写盘无验证对象，实际删除须验证删得干净
		if shouldFinishBuild(removeModuleDryRun) {
			if err := finishBuild(); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
		}
	},
}

// validateRemoveArgs 缺名防线：报用法错误（不进 huh 交互——E 波已认定
// 缺参交互挂死 AI 与非交互脚本；remove 是破坏性命令，参数必须显式）。
func validateRemoveArgs(name string) error {
	if name == "" {
		return fmt.Errorf("缺少模块名, 用法: mooth remove-module <模块名> [--dry-run]")
	}
	return nil
}

func init() {
	removeModuleCmd.Flags().BoolVar(&removeModuleDryRun, "dry-run", false,
		"预演：只打印将执行的删除，不写入")
}
