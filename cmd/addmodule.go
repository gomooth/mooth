package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/addmod"
	"github.com/spf13/cobra"
)

var (
	addModuleSource  string
	addModuleVersion string
	addModuleRemote  string
)

// addModuleCmd 安装成品模块（市场形态：本地源先行，远端/版本后续版本）。
var addModuleCmd = &cobra.Command{
	Use:   "add-module <name>",
	Short: "从市场仓安装成品模块",
	Long: `从市场仓（完整模板同构 clone）抽取 modules/<name> 子树安装到当前模板仓：
子树落位（零 import 重写）→ 配置段追加 → 模块清单重生成。
守卫/登录闸反转随模块 Register 注入位自动生效——安装器不触碰任何既有模块文件。

示例:
  mooth add-module rbac --source /path/to/modules-clone

收尾三步（装后）:
  1. 重启服务（装配新模块）
  2. -mode=cmd -cmd.name=rbac:sync-permissions（同步路由权限点）
  3. 管理面配角色与绑定（登录超管即持 super 角色）`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		name := ""
		if len(args) > 0 {
			name = args[0]
		}
		if name == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名", cmdExamples["add-module"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddModuleArgs(&name); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		src := addModuleSource
		if src == "" {
			if addModuleVersion != "" {
				src = addModuleRemote + " @" + addModuleVersion
			} else {
				src = addModuleRemote + " @latest"
				if addModuleRemote == "" {
					src = "默认市场仓 @latest"
				}
			}
		}
		fmt.Printf("开始安装模块:\n  模块: %s\n  源: %s\n", name, src)
		if addModuleSource != "" {
			// 本地源取当前内容：把「可能含未发布改动」摆上台面（规格 §7 原句）
			hint := "取自本地源当前内容"
			if meta, merr := addmod.LoadModuleMeta(filepath.Join(addModuleSource, "modules", name)); merr == nil && meta != nil && meta.Version != "" {
				hint = fmt.Sprintf("取自本地源当前内容（声明版本 %s，可能含未发布改动）", meta.Version)
			}
			fmt.Printf("  %s\n", hint)
		}

		if err := addmod.Install(addmod.Options{
			Name:    name,
			Source:  addModuleSource,
			Remote:  addModuleRemote,
			Version: addModuleVersion,
		}); err != nil {
			fmt.Printf("❌ 模块安装失败: %v\n", err)
			os.Exit(1)
		}

		if err := finishBuild(); err != nil {
			fmt.Printf("❌ 安装完成但编译自检失败（产物已保留）: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("✅ 模块安装完成")
		fmt.Printf("🎉 收尾: 重启服务 → 跑 %s:sync-permissions 命令 → 管理面配角色\n", name)
	},
}

// promptForAddModuleArgs 交互式补参（模块名+源路径，huh 形态沿
// promptForNewModuleArgs 先例）。
func promptForAddModuleArgs(name *string) error {
	var fields []huh.Field
	if *name == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入模块名 (如: rbac):").
			Description("市场仓 modules/ 下的目录名").
			Value(name).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("模块名不能为空")
				}
				return nil
			}))
	}
	if addModuleSource == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入市场源路径 (--source):").
			Description("本地市场仓 clone 的路径（完整模板同构形态）").
			Value(&addModuleSource).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("源路径不能为空")
				}
				return nil
			}))
	}
	if len(fields) == 0 {
		return nil
	}
	return huh.NewForm(huh.NewGroup(fields...)).Run()
}

func init() {
	addModuleCmd.Flags().StringVar(&addModuleSource, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	addModuleCmd.Flags().StringVar(&addModuleVersion, "version", "", "远端 tag 取版（如 v0.4.0；缺省=默认分支 HEAD）")
	addModuleCmd.Flags().StringVar(&addModuleRemote, "remote", "", "市场仓远端地址（缺省 github.com/gomooth/modules）")
	rootCmd.AddCommand(addModuleCmd)
}
