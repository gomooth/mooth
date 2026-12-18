// Package cmd mooth CLI 命令层：cobra 命令树（根 --version/--no-interactive
// + 生成命令族 + doctor 体检），交互守卫与 preflight 接线的单一入口。
package cmd

import (
	"fmt"

	"github.com/gomooth/mooth/internal/newmod"
	"github.com/gomooth/mooth/internal/preflight"
	"github.com/spf13/cobra"
)

// version mooth 自身版本（发布时打 tag；与模板结构版本配套声明）。
var version = "dev"

var showVersion bool

var rootCmd = &cobra.Command{
	Use:   "mooth",
	Short: "Mooth - Go项目代码生成工具",
	Long: `Mooth 是一个用于生成Go项目代码的CLI工具。
支持生成API代码、数据库模型、配置文件等模板代码。`,
	Run: func(cmd *cobra.Command, args []string) {
		if showVersion {
			fmt.Print(formatVersion())
			return
		}
		// 如果没有子命令，显示帮助信息
		cmd.Help()
	},
}

// formatVersion --version 三行输出：mooth 版本 / module version（go install
// 产物为真实 tag、go build 为伪版本+dirty、go test/无 VCS 为 dev）/ 模板结构
// 配套版本（newmod 单源常量）。「源码构建」legend 仅在真 dev 时显示（防静态 legend 对 go build 伪版本自相矛盾）。
func formatVersion() string {
	mv := preflight.ResolveModuleVersion()
	legend := ""
	if mv == "dev" {
		legend = "（源码构建）"
	}
	return fmt.Sprintf("mooth %s\nmodule version: %s%s\n%s\n",
		version, mv, legend, newmod.TemplateLayoutVersion)
}

// Execute 执行根命令
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.Flags().BoolVarP(&showVersion, "version", "v", false, "显示版本（含模板结构配套版本）")
	// 非交互安全——显式禁止交互式询问（AI/脚本确定性，即使终端也报错）
	rootCmd.PersistentFlags().BoolVar(&noInteractive, "no-interactive", false,
		"禁止交互式询问（非交互环境缺参直接报错并给出完整命令示例）")

	// 添加子命令
	rootCmd.AddCommand(genAPICmd)
	rootCmd.AddCommand(genRepoCmd)
	rootCmd.AddCommand(newModuleCmd)
	rootCmd.AddCommand(addFaceCmd)
	rootCmd.AddCommand(addConsumerCmd)
	rootCmd.AddCommand(addProducerCmd)
	rootCmd.AddCommand(addJobCmd)
	rootCmd.AddCommand(addCmdCmd)
	rootCmd.AddCommand(addMigrationCmd)
	rootCmd.AddCommand(regenManifestCmd)
	rootCmd.AddCommand(removeModuleCmd)
	rootCmd.AddCommand(doctorCmd)
}
