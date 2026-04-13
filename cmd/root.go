package cmd

import (
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "mooth",
	Short: "Mooth - Go项目代码生成工具",
	Long: `Mooth 是一个用于生成Go项目代码的CLI工具。
支持生成API代码、数据库模型、配置文件等模板代码。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 如果没有子命令，显示帮助信息
		cmd.Help()
	},
}

// Execute 执行根命令
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	// 添加子命令
	rootCmd.AddCommand(apigenCmd)
	rootCmd.AddCommand(repogenCmd)
}
