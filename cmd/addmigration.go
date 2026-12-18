package cmd

import (
	"fmt"
	"os"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/newmod"
	"github.com/spf13/cobra"
)

var (
	addMigrationName          string
	addMigrationModel         string
	addMigrationComment       string
	addMigrationChecksum      string
	addMigrationAllowTemplate bool
)

var addMigrationCmd = &cobra.Command{
	Use:   "add-migration <module>",
	Short: "给既有模块追加具名版本化迁移",
	Long: `给 quick-server-template 的既有模块追加一条具名版本化迁移（forward-only）：
登记项与 Up 函数落模块 migrate.go——首条迁移把 registerMigration 改造为双轨
（基线闭包原样保留，其后追加 []registry.Migration 切片循环），第二条起只插
NOTE 追加锚前并追加 Up 函数到文件尾。

示例:
  mooth add-migration demo --name add_status_index

--name 为说明段（snake_case，如 add_status_index）：全名 NNNN_<module>_<说明>，
序号按模块内既有具名迁移的最大序号自动续；同说明已登记即拒绝（不覆盖、不续号）。
--model 提供结构体名时 Up 生成 AutoMigrate 建表体（须为模块 internal/model 已
声明的类型），缺省生成骨架并返回跳过哨兵 database.ErrMigrationSkipped（补齐
业务前不记账、每次启动重新参与——补齐业务后删除哨兵行）。
--allow-template-module 维护模板自带模块（account/audit/system）时显式放行——
其迁移由模板维护，升级会覆盖；市场模块的迁移回市场仓维护，不在本项目登记。

如果没有提供参数，将进入交互式模式询问参数。`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		module := ""
		if len(args) > 0 {
			module = args[0]
		}

		// 缺省参数进入交互式模式
		if module == "" || addMigrationName == "" {
			fmt.Println("🔍 检测到缺少必填参数，进入交互式模式...")
			if err := guardInteractive("模块名、--name", cmdExamples["add-migration"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForAddMigration(&module); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		opts := newmod.AddMigrationOptions{
			Module:              module,
			Name:                addMigrationName,
			Model:               addMigrationModel,
			Comment:             addMigrationComment,
			Checksum:            addMigrationChecksum,
			AllowTemplateModule: addMigrationAllowTemplate,
		}
		fmt.Printf("开始追加具名迁移:\n  模块: %s\n  说明段: %s\n", opts.Module, opts.Name)
		if opts.Model != "" {
			fmt.Printf("  模型: %s\n", opts.Model)
		}
		res, err := newmod.AddMigration(opts)
		if err != nil {
			fmt.Printf("❌ 追加具名迁移失败: %v\n", err)
			os.Exit(1)
		}

		// 收尾编译自检：产物保留不回滚，失败指路
		if err := finishBuild(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✅ 模块 %s 已追加具名迁移 %s\n", opts.Module, res.Name)
		fmt.Printf("  登记: %s（registerMigration 具名轨，范本 modules/audit/migrate.go）\n", res.MigratePath)
		if opts.Model != "" {
			fmt.Printf("  Up:   %s（文件尾，AutoMigrate 体）\n", res.UpFunc)
		} else {
			fmt.Printf("  Up:   %s（文件尾，骨架恒跳过——补齐业务后删除哨兵行）\n", res.UpFunc)
		}
		if res.BaselineNotice {
			fmt.Printf("⚠️  模型 %s 未在基线 tables 登记（基线登记归 gen-repo）——后续列变更需显式追加迁移\n", opts.Model)
		}
	},
}

func init() {
	addMigrationCmd.Flags().StringVar(&addMigrationName, "name", "",
		"迁移说明段（snake_case，如 add_status_index）")
	addMigrationCmd.Flags().StringVar(&addMigrationModel, "model", "",
		"结构体名（可选；Up 生成 AutoMigrate 建表体，须为模块 internal/model 已声明）")
	addMigrationCmd.Flags().StringVar(&addMigrationComment, "comment", "",
		"表注释（配合 --model，缺省用结构体名）")
	addMigrationCmd.Flags().StringVar(&addMigrationChecksum, "checksum", "",
		"迁移 checksum（缺省当日 YYYYMMDD；维护模板自带模块时显式传模板版本号）")
	addMigrationCmd.Flags().BoolVar(&addMigrationAllowTemplate, "allow-template-module", false,
		"维护模板自带模块（account/audit/system）时显式放行")
}

// promptForAddMigration 交互式补齐模块（Select 扫 modules/ 目录）、说明段（Input）。
func promptForAddMigration(module *string) error {
	var fields []huh.Field

	if *module == "" {
		if mods := listModulesDir(newmod.DefaultModulesDir); len(mods) > 0 {
			fields = append(fields, huh.NewSelect[string]().
				Title("请选择要追加具名迁移的模块:").
				Description("扫描 modules/ 目录下的既有模块").
				Options(huh.NewOptions(mods...)...).
				Value(module))
		} else {
			fields = append(fields, huh.NewInput().
				Title("请输入要追加具名迁移的模块名 (modules/ 下已存在):").
				Description("模块须已由 mooth new-module 创建").
				Value(module).
				Validate(func(s string) error {
					if strings.TrimSpace(s) == "" {
						return fmt.Errorf("模块名不能为空")
					}
					return nil
				}))
		}
	}

	if addMigrationName == "" {
		fields = append(fields, huh.NewInput().
			Title("请输入迁移说明段 (snake_case，如: add_status_index):").
			Description("全名 NNNN_<module>_<说明>，序号按模块内既有具名迁移的最大序号自动续").
			Value(&addMigrationName).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("说明段不能为空")
				}
				return nil
			}))
	}

	if len(fields) == 0 {
		return nil
	}
	return huh.NewForm(huh.NewGroup(fields...)).Run()
}
