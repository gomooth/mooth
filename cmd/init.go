package cmd

import (
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/preflight"
	"github.com/gomooth/mooth/internal/tmplinit"
	"github.com/spf13/cobra"
)

var (
	initSource string
	initTag    string
	initBranch string
)

// initCmd 项目初始化：把官方模板仓克隆成可开发的新项目。mooth 生命周期
// 起点（init → 生成命令族生长 → upgrade-template 升级）。仓外命令——无
// preflight（无 .mooth/layout 可对拍），目标空目录由闸保证。
var initCmd = &cobra.Command{
	Use:   "init [<目录>]",
	Short: "初始化模板项目（克隆官方模板仓并立装自基线）",
	Long: `把模板仓克隆成可开发的 Go 项目，一条命令完成：
克隆（缺省最新 tag，--tag 钉版 / --branch 走分支）→ 剥离模板 .git 并重立
（分支 main）→ 写装自基线 .mooth/origin（升级通道免自举）→ 拷贝
config.example.toml 为 config.toml 并生成本地起步 .env（随机密钥与
管理员密码，均不入 git）→ 首次提交 → 编译自检 → 下一步指引。

两种调用形态：
  mooth init server-api    在当前目录下创建 ./server-api
  cd server-api && mooth init    在当前（须为空）目录初始化

目标目录必须为空（容忍 .DS_Store 等 OS 垃圾）；remote 不代设，由你接入。
结构性失败自动清理（不删你预建的目录）；编译失败保留项目并给环境指引。

示例:
  mooth init server-api
  mooth init server-api --tag v0.5.0
  mooth init server-api --branch main
  mooth init server-api --source /path/to/quick-server-template  # 离线`,
	Args: cobra.MaximumNArgs(1), // 可选单参：缺参=当前目录形态
	Run: func(cmd *cobra.Command, args []string) {
		dirArg := ""
		if len(args) > 0 {
			dirArg = args[0]
		}
		if err := tmplinit.Run(dirArg, tmplinit.Options{
			Source: initSource,
			Tag:    initTag,
			Branch: initBranch,
			Out:    os.Stdout,
			Verify: preflight.BuildVerify,
		}); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	initCmd.Flags().StringVar(&initSource, "source", "", "上游模板源（本地路径或 git URL；缺省官方模板仓）")
	initCmd.Flags().StringVar(&initTag, "tag", "", "钉版 tag（缺省=最新 tag）")
	initCmd.Flags().StringVar(&initBranch, "branch", "", "走指定分支 HEAD（与 --tag 互斥）")
	rootCmd.AddCommand(initCmd)
}
