package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"github.com/gomooth/mooth/internal/genrepo"
	"github.com/gomooth/mooth/internal/genrepo/schema"
	"github.com/spf13/cobra"
)

var (
	dbName           string
	tableNames       string
	sqlFile          string
	sqlContent       string
	moduleName       string // 目标模块树名（modules/<m>）
	overwrite        bool
	fieldNamingStyle string // 字段名格式
	generateCache    bool   // 是否生成cache文件
)

var genRepoCmd = &cobra.Command{
	Use:   "gen-repo",
	Short: "生成数据库仓库代码",
	Long: `根据SQL Schema生成Go项目的数据库仓库代码。
支持生成实体、DAO、缓存、过滤器和类型定义文件。

示例:
  mooth gen-repo -m order -d platform -s ./schema.sql
  mooth gen-repo -m order -d platform -t user,order
  mooth gen-repo -m order -d platform -sql-content="CREATE TABLE user (...)"

五件套生成到 modules/<module>/internal/{model,dao,filter,attr,cache} 目录下（须先用 mooth new-module 创建模块）。

如果没有提供必要参数，将进入交互式模式询问参数。`,
	Run: func(cmd *cobra.Command, args []string) {
		// 前置对拍：先于一切校验与写盘——版本不匹配时模板仓零改动
		if warn, err := runPreflight(); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		} else {
			reportPreflightWarning(warn)
		}

		// 检查是否缺少必要参数，如果缺少则进入交互式模式
		if dbName == "" || (sqlFile == "" && sqlContent == "" && tableNames == "") {
			fmt.Println("🔍 检测到缺少必要参数，进入交互式模式...")
			if err := guardInteractive("-m 模块、-d 域与 -s/-t/-sql-content 其一", cmdExamples["gen-repo"]); err != nil {
				fmt.Printf("❌ %v\n", err)
				os.Exit(1)
			}
			if err := promptForMissingRepogenArgs(); err != nil {
				fmt.Printf("❌ 交互式输入失败: %v\n", err)
				os.Exit(1)
			}
		}

		if err := validateRepogenArgs(); err != nil {
			fmt.Printf("❌ 参数验证失败: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("开始生成数据库仓库代码:\n")
		fmt.Printf("  数据库: %s\n", dbName)
		if sqlFile != "" {
			fmt.Printf("  SQL文件: %s\n", sqlFile)
		} else if sqlContent != "" {
			fmt.Printf("  SQL内容: 已提供\n")
		} else if tableNames != "" {
			fmt.Printf("  表名: %s\n", tableNames)
		}
		fmt.Printf("  输出目录: %s\n", filepath.Join("modules", moduleName, "internal"))
		fmt.Printf("  覆盖模式: %v\n", overwrite)

		// 调用生成器
		if err := generateRepository(); err != nil {
			fmt.Printf("❌ 仓库代码生成失败: %v\n", err)
			os.Exit(1)
		}

		if err := finishGenRepo(moduleName); err != nil {
			fmt.Printf("❌ %v\n", err)
			os.Exit(1)
		}
	},
}

// finishGenRepo 生成成功后的收尾：补齐产物依赖（decimal 列产物引用
// shopspring/decimal，go.mod 未依赖时收尾编译必红——生成器只管 import 行），
// 跑收尾编译自检（产物保留不回滚），通过后打印一次「生成完成」——完成提示
// 只在这里打印，生成器不打印。
func finishGenRepo(module string) error {
	if err := ensureProductImports(module); err != nil {
		return err
	}
	if err := finishBuild(); err != nil {
		return err
	}
	fmt.Println("✅ 数据库仓库代码生成完成！")
	return nil
}

func init() {
	// 定义命令行参数
	genRepoCmd.Flags().StringVarP(&moduleName, "module", "m", "", "目标模块树名（modules/<m>，先用 mooth new-module 创建）")
	genRepoCmd.Flags().StringVarP(&dbName, "db", "d", "", "数据库名称（如: platform）")
	genRepoCmd.Flags().StringVarP(&tableNames, "table", "t", "", "表名（多个用逗号分隔）")
	genRepoCmd.Flags().StringVarP(&sqlFile, "sql", "s", "", "SQL Schema文件路径")
	genRepoCmd.Flags().StringVarP(&sqlContent, "sql-content", "", "", "SQL Schema内容（直接输入SQL文本）")
	genRepoCmd.Flags().BoolVar(&overwrite, "overwrite", false, "是否覆盖已存在文件")
	genRepoCmd.Flags().StringVar(&fieldNamingStyle, "field-naming", "upper-abbr", "字段名格式: upper-abbr(OrderID) 或 lower-abbr(OrderId)")
	genRepoCmd.Flags().BoolVar(&generateCache, "cache", false, "是否生成cache文件")

	// 不再标记为必填参数，因为有交互式模式
}

// validateRepogenArgs 验证命令行参数
func validateRepogenArgs() error {
	// 验证数据库名称
	if dbName == "" {
		return fmt.Errorf("数据库名称不能为空")
	}

	// 验证至少提供了一种输入方式
	if sqlFile == "" && sqlContent == "" && tableNames == "" {
		return fmt.Errorf("请至少提供以下一种输入: --sql, --sql-content, --table")
	}

	// 验证SQL文件是否存在
	if sqlFile != "" {
		if _, err := os.Stat(sqlFile); os.IsNotExist(err) {
			return fmt.Errorf("SQL文件不存在: %s", sqlFile)
		}
	}

	return nil
}

// generateRepository 生成仓库代码
func generateRepository() error {
	// 解析表名列表
	var tables []string
	if tableNames != "" {
		tables = strings.Split(tableNames, ",")
		for i := range tables {
			tables[i] = strings.TrimSpace(tables[i])
		}
	}

	// 使用新的多数据库生成逻辑
	config := genrepo.MultiDBGeneratorConfig{
		SQLFile:          sqlFile,
		SQLContent:       sqlContent,
		SelectedDB:       dbName,
		SelectedTables:   tables,
		Module:           moduleName,
		Overwrite:        overwrite,
		FieldNamingStyle: fieldNamingStyle,
		GenerateCache:    generateCache,
	}

	// 调用生成器
	return genrepo.GenerateRepositoryMultiDB(config)
}

// promptForMissingRepogenArgs 交互式询问缺失的参数
func promptForMissingRepogenArgs() error {
	// 新的交互式逻辑：
	// 0. 询问目标模块树名（新模块结构落点）
	// 1. 首先询问SQL文件路径或SQL内容
	// 2. 解析SQL内容获取数据库和表信息
	// 3. 分析repository目录获取已存在的数据库和表
	// 4. 让用户选择数据库
	// 5. 让用户选择表（支持多选，已生成的表有备注提示）

	// 步骤0: 询问目标模块树名
	if moduleName == "" {
		if err := huh.Run(huh.NewInput().
			Title("请输入目标模块树名 (modules/ 下已由 mooth new-module 创建):").
			Description("生成物落 modules/<模块>/internal/{model,dao,cache,attr,filter}").
			Value(&moduleName)); err != nil {
			return err
		}
	}

	// 步骤1: 询问SQL输入
	var sqlInput string
	if sqlFile == "" && sqlContent == "" {
		// 询问输入方式
		inputType := ""
		if err := huh.Run(huh.NewSelect[string]().
			Title("请选择SQL输入方式:").
			Description("SQL文件: 提供SQL文件路径; SQL内容: 直接输入SQL文本").
			Options(huh.NewOptions("SQL文件", "SQL内容")...).
			Value(&inputType)); err != nil {
			return err
		}

		if inputType == "SQL文件" {
			if err := askForSQLFile(); err != nil {
				return err
			}
			// 读取SQL文件内容
			content, err := os.ReadFile(sqlFile)
			if err != nil {
				return fmt.Errorf("读取SQL文件失败: %v", err)
			}
			sqlInput = string(content)
		} else {
			if err := askForSQLContent(); err != nil {
				return err
			}
			sqlInput = sqlContent
		}
	} else if sqlFile != "" {
		// 读取SQL文件内容
		content, err := os.ReadFile(sqlFile)
		if err != nil {
			return fmt.Errorf("读取SQL文件失败: %v", err)
		}
		sqlInput = string(content)
	} else {
		sqlInput = sqlContent
	}

	// 步骤2: 解析SQL内容获取数据库和表信息
	fmt.Println("🔍 正在解析SQL内容...")
	dbTables, err := schema.ParseSQLWithDatabaseInfo(sqlInput)
	if err != nil {
		return fmt.Errorf("解析SQL失败: %v", err)
	}

	if len(dbTables) == 0 {
		return fmt.Errorf("SQL中没有找到有效的CREATE TABLE语句")
	}

	fmt.Printf("✅ 从SQL中解析到 %d 个数据库\n", len(dbTables))

	// 调试：显示解析到的数据库名
	fmt.Println("📊 解析到的数据库:")
	for dbName, tables := range dbTables {
		fmt.Printf("  - %s: %d 个表\n", dbName, len(tables))
		for _, table := range tables {
			fmt.Printf("    * %s (数据库字段: %s)\n", table.Name, table.Database)
		}
	}

	// 步骤3: 兼容扫描旧 repository/ 目录（存在时才扫；新结构模板仓无此目录，来源以 SQL 解析与手动输入为主）
	existingDBTables := map[string][]string{}
	if _, statErr := os.Stat("repository"); statErr == nil {
		fmt.Println("🔍 正在扫描repository目录...")
		scanned, err := genrepo.ScanRepositoryDirectory()
		if err != nil {
			return fmt.Errorf("扫描repository目录失败: %v", err)
		}
		existingDBTables = scanned
	}

	// 步骤4: 让用户选择数据库
	var selectedDB string
	if dbName == "" {
		// 检查是否只有"platform"数据库（表示SQL中没有指定数据库名）
		hasOnlyPlatform := len(dbTables) == 1 && dbTables["platform"] != nil

		if hasOnlyPlatform {
			// SQL中没有指定数据库名，需要用户输入
			fmt.Println("📝 SQL中没有指定数据库名，请输入数据库名称:")
			if err := huh.Run(huh.NewInput().
				Title("数据库名称:").
				Description("例如: platform, user, order 等").
				Value(&selectedDB)); err != nil {
				return err
			}

			// 验证数据库名
			selectedDB = strings.TrimSpace(selectedDB)
			if selectedDB == "" {
				return fmt.Errorf("数据库名称不能为空")
			}

			// 更新dbTables，将"platform"数据库重命名为用户输入的数据库名
			tables := dbTables["platform"]
			delete(dbTables, "platform")
			dbTables[selectedDB] = tables

			// 更新表中的数据库字段
			for i := range tables {
				tables[i].Database = selectedDB
			}
		} else {
			// 有多个数据库或不是"platform"数据库，让用户选择
			// 准备数据库选项：SQL解析的数据库 + repository已存在的数据库
			dbOptions := []string{}

			// 1. 添加SQL解析的数据库
			for db := range dbTables {
				dbOptions = append(dbOptions, db)
			}

			// 2. 添加repository已存在的数据库（但不在SQL解析中的）
			for db := range existingDBTables {
				found := false
				for _, existingDB := range dbOptions {
					if existingDB == db {
						found = true
						break
					}
				}
				if !found {
					dbOptions = append(dbOptions, db)
				}
			}

			// 3. 添加"手动输入"选项
			dbOptions = append(dbOptions, "手动输入数据库名")

			// 添加备注信息
			dbOptionsWithNotes := make([]string, len(dbOptions))
			for i, db := range dbOptions {
				if db == "手动输入数据库名" {
					dbOptionsWithNotes[i] = db
					continue
				}

				// 检查是否来自SQL解析
				fromSQL := false
				for sqlDB := range dbTables {
					if sqlDB == db {
						fromSQL = true
						break
					}
				}

				// 检查是否已存在
				existingTables, exists := existingDBTables[db]
				hasExistingTables := exists && len(existingTables) > 0

				// 构建备注
				notes := []string{}
				if fromSQL {
					notes = append(notes, "SQL解析")
				}
				if hasExistingTables {
					notes = append(notes, fmt.Sprintf("已有 %d 个表", len(existingTables)))
				}

				if len(notes) > 0 {
					dbOptionsWithNotes[i] = fmt.Sprintf("%s (%s)", db, strings.Join(notes, ", "))
				} else {
					dbOptionsWithNotes[i] = db
				}
			}

			// 调试：显示可用的数据库选项
			fmt.Println("📋 可用的数据库选项:")
			for i, option := range dbOptionsWithNotes {
				fmt.Printf("  [%d] %s\n", i, option)
			}

			if err := huh.Run(huh.NewSelect[string]().
				Title("请选择要生成代码的数据库:").
				Description("选择要为其生成repository代码的数据库").
				Options(huh.NewOptions(dbOptionsWithNotes...)...).
				Value(&selectedDB)); err != nil {
				return err
			}

			// 处理选择结果
			if selectedDB == "手动输入数据库名" {
				// 用户选择手动输入
				fmt.Println("📝 请输入数据库名称:")
				if err := huh.Run(huh.NewInput().
					Title("数据库名称:").
					Description("例如: platform, user, order 等").
					Value(&selectedDB)); err != nil {
					return err
				}

				// 验证数据库名
				selectedDB = strings.TrimSpace(selectedDB)
				if selectedDB == "" {
					return fmt.Errorf("数据库名称不能为空")
				}

				// 如果用户输入的数据库名不在dbTables中，需要检查是否在existingDBTables中
				// 如果都不在，则创建一个空的表列表
				if _, exists := dbTables[selectedDB]; !exists {
					if _, exists := existingDBTables[selectedDB]; !exists {
						// 创建一个空的表列表
						dbTables[selectedDB] = []schema.Table{}
					}
				}
			} else {
				// 提取数据库名（去掉备注）
				for i, option := range dbOptionsWithNotes {
					if option == selectedDB {
						selectedDB = dbOptions[i]
						break
					}
				}
			}
		}

		dbName = selectedDB
	} else {
		selectedDB = dbName
	}

	// 检查选择的数据库是否有表信息
	tablesInDB, exists := dbTables[selectedDB]
	if !exists {
		// 数据库不在SQL解析中，可能是repository已存在的数据库或手动输入的
		// 创建一个空的表列表
		tablesInDB = []schema.Table{}
		dbTables[selectedDB] = tablesInDB
		fmt.Printf("⚠️  数据库 %s 在SQL中未找到，将使用空的表列表\n", selectedDB)
	}
	// 步骤5: 让用户选择表
	var selectedTables []string
	if tableNames == "" {
		if len(tablesInDB) == 0 {
			// 数据库没有从SQL解析到表信息，需要用户输入表名
			fmt.Println("📝 数据库中没有从SQL解析到表信息，请输入表名:")
			var tableInput string
			if err := huh.Run(huh.NewInput().
				Title("表名（多个用逗号分隔）:").
				Description("例如: user,order,product").
				Value(&tableInput)); err != nil {
				return err
			}

			// 验证表名
			tableInput = strings.TrimSpace(tableInput)
			if tableInput == "" {
				return fmt.Errorf("表名不能为空")
			}

			// 解析表名
			selectedTables = strings.Split(tableInput, ",")
			for i := range selectedTables {
				selectedTables[i] = strings.TrimSpace(selectedTables[i])
			}
		} else {
			// 有表信息，让用户从列表中选择
			// 准备表选项
			tableOptions := []string{}
			for _, table := range tablesInDB {
				tableOptions = append(tableOptions, table.Name)
			}

			// 获取该数据库已存在的表
			existingTables := existingDBTables[selectedDB]

			// 添加备注
			tableOptionsWithNotes := make([]string, len(tableOptions))
			for i, table := range tableOptions {
				// 检查表是否已存在
				exists := false
				for _, existingTable := range existingTables {
					if existingTable == table {
						exists = true
						break
					}
				}

				if exists {
					tableOptionsWithNotes[i] = fmt.Sprintf("%s (已生成)", table)
				} else {
					tableOptionsWithNotes[i] = table
				}
			}

			var selectedOptions []string
			if err := huh.Run(huh.NewMultiSelect[string]().
				Title("请选择要生成代码的表 (空格选择/取消，回车确认):").
				Description("选择要生成repository代码的表，可以多选").
				Options(huh.NewOptions(tableOptionsWithNotes...)...).
				Value(&selectedOptions)); err != nil {
				return err
			}

			// 提取表名（去掉备注）
			for _, option := range selectedOptions {
				// 去掉备注部分
				tableName := option
				if idx := strings.Index(option, " ("); idx != -1 {
					tableName = option[:idx]
				}
				selectedTables = append(selectedTables, tableName)
			}

			if len(selectedTables) == 0 {
				return fmt.Errorf("请至少选择一个表")
			}
		}

		// 更新tableNames
		tableNames = strings.Join(selectedTables, ",")
	} else {
		selectedTables = strings.Split(tableNames, ",")
		for i := range selectedTables {
			selectedTables[i] = strings.TrimSpace(selectedTables[i])
		}
	}

	// 询问是否覆盖
	if !overwrite {
		if err := huh.Run(huh.NewConfirm().
			Title("是否覆盖已存在的文件?").
			Description("如果选择是，将覆盖已存在的文件；否则跳过已存在的文件").
			Affirmative("是").
			Negative("否").
			Value(&overwrite)); err != nil {
			return err
		}
	}

	// 询问字段名格式
	if fieldNamingStyle == "" {
		fieldNamingOptions := []string{
			"upper-abbr (OrderID, APIKey)",
			"lower-abbr (OrderId, ApiKey)",
		}

		selectedFieldNaming := fieldNamingOptions[0]
		if err := huh.Run(huh.NewSelect[string]().
			Title("选择字段名格式:").
			Options(huh.NewOptions(fieldNamingOptions...)...).
			Value(&selectedFieldNaming)); err != nil {
			return fmt.Errorf("选择字段名格式失败: %v", err)
		}

		// 提取格式值
		if strings.Contains(selectedFieldNaming, "upper-abbr") {
			fieldNamingStyle = "upper-abbr"
		} else {
			fieldNamingStyle = "lower-abbr"
		}
	}

	// 询问是否生成cache文件
	if !generateCache {
		if err := huh.Run(huh.NewConfirm().
			Title("是否生成cache文件?").
			Description("cache文件用于缓存查询结果，提高性能").
			Affirmative("是").
			Negative("否").
			Value(&generateCache)); err != nil {
			return fmt.Errorf("询问是否生成cache失败: %v", err)
		}
	}

	return nil
}

// askForSQLFile 询问SQL文件路径
func askForSQLFile() error {
	return huh.Run(huh.NewInput().
		Title("请输入SQL文件路径:").
		Description("包含CREATE TABLE语句的SQL文件路径").
		Value(&sqlFile))
}

// askForSQLContent 询问SQL内容
func askForSQLContent() error {
	// 多行输入保留 huh 默认帮助条，换行键（alt+enter/ctrl+j）与编辑器键（ctrl+e）可被发现
	return huh.NewForm(huh.NewGroup(
		huh.NewText().
			Title("请输入SQL内容:").
			Description("直接输入CREATE TABLE语句，可以多行输入").
			Value(&sqlContent),
	)).Run()
}

// askForTableNames 询问表名列表
func askForTableNames() error {
	return huh.Run(huh.NewInput().
		Title("请输入表名（多个用逗号分隔）:").
		Description("例如: user,order,product").
		Value(&tableNames))
}

// ensureProductImports gen-repo 产物依赖闭环接线：扫模块 internal 产物的
// import 引用，按需补齐 go.mod（幂等——已含零动作）。
func ensureProductImports(module string) error {
	modDir := filepath.Join("modules", module, "internal")
	var deps []string
	if genrepo.UsesImport(modDir, "github.com/shopspring/decimal") {
		deps = append(deps, "github.com/shopspring/decimal")
	}
	if len(deps) == 0 {
		return nil
	}
	return genrepo.EnsureImports(".", deps)
}
