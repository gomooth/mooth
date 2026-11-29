package cmd

import (
	"fmt"

	"github.com/gomooth/mooth/internal/newmod"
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
			fmt.Printf("mooth %s\n%s\n", version, newmod.TemplateLayoutVersion)
			return
		}
		// 如果没有子命令，显示帮助信息
		cmd.Help()
	},
}

// Execute 执行根命令
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.Flags().BoolVarP(&showVersion, "version", "v", false, "显示版本（含模板结构配套版本）")

	// 添加子命令
	rootCmd.AddCommand(genAPICmd)
	rootCmd.AddCommand(genRepoCmd)
	rootCmd.AddCommand(newModuleCmd)
	rootCmd.AddCommand(addFaceCmd)
	rootCmd.AddCommand(addConsumerCmd)
	rootCmd.AddCommand(addProducerCmd)
	rootCmd.AddCommand(addJobCmd)
	rootCmd.AddCommand(addCmdCmd)
	rootCmd.AddCommand(regenManifestCmd)
	rootCmd.AddCommand(removeModuleCmd)
}
