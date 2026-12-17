package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/addmod"
	"github.com/gomooth/mooth/internal/modver"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

// addModuleSourceLabel 安装源展示行：远端缺省=默认市场仓；版本缺省=@latest。
func addModuleSourceLabel(remote, version string) string {
	r := remote
	if r == "" {
		r = "默认市场仓"
	}
	v := version
	if v == "" {
		v = "latest"
	}
	return r + " @" + v
}

// installedLabel 装后模块的版本标签三形态：nil 基线或 local: 形态=本地源当前
// 内容；ref 非版本 tag（HEAD/提交）=<版本>+head（未发布内容）；其余=发布版本串。
func installedLabel(b *addmod.Baseline, name string) string {
	if b == nil || strings.HasPrefix(b.Version, "local:") {
		return "本地源当前内容"
	}
	if modver.IsHead(modver.Installed{Name: name, Version: b.Version, Ref: b.Ref, Format: b.Format}) {
		return b.Version + "+head（未发布内容）"
	}
	return b.Version
}

var (
	addModuleSource  string
	addModuleVersion string
	addModuleRemote  string
	addModuleDryRun  bool
)

// addModuleCmd 安装成品模块（缺省取市场源最新发布版；--source 本地源取当前
// 内容，远端与模块版本同样可用；--dry-run 预演校验与变更摘要零写入）。
var addModuleCmd = &cobra.Command{
	Use:   "add-module <name>",
	Short: "从市场仓安装成品模块",
	Long: `从市场仓（完整模板同构 clone）抽取 modules/<name> 子树安装到当前模板仓：
子树落位（零 import 重写）→ 配置段追加 → 模块清单重生成。
守卫/登录闸反转随模块 Register 注入位自动生效——安装器不触碰任何既有模块文件。

示例:
  mooth add-module rbac --source /path/to/modules-clone
  mooth add-module rbac --dry-run  # 预演：校验并输出变更摘要，不写入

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
			src = addModuleSourceLabel(addModuleRemote, addModuleVersion)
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
			DryRun:  addModuleDryRun,
			Out:     os.Stdout,
		}); err != nil {
			fmt.Printf("❌ 模块安装失败: %v\n", err)
			os.Exit(1)
		}

		// 预演零写盘：报告末行已交代（零写盘），编译自检与装后信息一并跳过
		if addModuleDryRun {
			return
		}

		if err := finishBuild(); err != nil {
			fmt.Printf("❌ 安装完成但编译自检失败（产物已保留）: %v\n", err)
			os.Exit(1)
		}

		// 装后基线取版本标签；读失败按空标签处理——安装本身成功了
		base, _ := addmod.LoadBaseline(filepath.Join(newmod.DefaultModulesDir, name))
		fmt.Printf("✅ 模块 %s %s 安装完成\n", name, installedLabel(base, name))
		fmt.Printf("🎉 收尾: 重启服务 → 跑 %s:sync-permissions 命令 → 管理面配角色\n", name)
	},
}

// promptForAddModuleArgs 交互式补参（只问模块名——默认从市场仓按模块版本装；
// 本地源走命令行 --source，huh 形态沿 promptForNewModuleArgs 先例）。
func promptForAddModuleArgs(name *string) error {
	if *name != "" {
		return nil
	}
	return huh.NewForm(huh.NewGroup(huh.NewInput().
		Title("请输入模块名 (如: rbac):").
		Description("市场仓 modules/ 下的目录名").
		Value(name).
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("模块名不能为空")
			}
			return nil
		}))).Run()
}

func init() {
	addModuleCmd.Flags().StringVar(&addModuleSource, "source", "", "本地市场仓 clone 路径（优先级最高——离线/开发态逃生门）")
	addModuleCmd.Flags().StringVar(&addModuleVersion, "version", "", "按模块版本取版（0.4.0 / v0.4.0 / rbac/v0.4.0 三种写法等价；HEAD=主干当前内容；缺省=该模块最新发布版）")
	addModuleCmd.Flags().StringVar(&addModuleRemote, "remote", "", "市场仓远端地址（缺省 github.com/gomooth/modules）")
	addModuleCmd.Flags().BoolVar(&addModuleDryRun, "dry-run", false, "预演：只输出变更摘要，不写入")
	rootCmd.AddCommand(addModuleCmd)
}
