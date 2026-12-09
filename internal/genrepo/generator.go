package genrepo

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"

	"github.com/gomooth/mooth/internal/genrepo/schema"
	"github.com/gomooth/mooth/internal/importfmt"
)

// templateFS 模板资产内嵌（随二进制分发——安装产物不依赖源码磁盘路径）。
//
//go:embed templates/*.tmpl
var templateFS embed.FS

// GeneratorConfig 生成器配置
type GeneratorConfig struct {
	DBName           string   // 数据库名称
	Tables           []string // 表名列表
	SQLFile          string   // SQL文件路径
	SQLContent       string   // SQL内容
	OutputDir        string   // 输出目录
	Module           string   // 目标模块树名（modules/<m>）
	Overwrite        bool     // 是否覆盖已存在文件
	FieldNamingStyle string   // 字段名格式: upper-abbr(OrderID) 或 lower-abbr(OrderId)
}

// MultiDBGeneratorConfig 多数据库生成器配置
type MultiDBGeneratorConfig struct {
	SQLFile          string   // SQL文件路径
	SQLContent       string   // SQL内容
	SelectedDB       string   // 选择的数据库
	SelectedTables   []string // 选择的表名
	Module           string   // 目标模块树名（modules/<m>，mooth new-module 创建）
	Overwrite        bool     // 是否覆盖已存在文件
	FieldNamingStyle string   // 字段名格式: upper-abbr(OrderID) 或 lower-abbr(OrderId)
	GenerateCache    bool     // 是否生成cache文件
}

// Generator 代码生成器
type Generator struct {
	dbName           string
	module           string // 目标模块树名（modules/<m>）
	outputDir        string
	overwrite        bool
	fieldNamingStyle string // 字段名格式
	generateCache    bool   // 是否生成cache文件
	templates        map[string]*template.Template
}

// TemplateData 模板数据
type TemplateData struct {
	Database        string
	Module          string // 目标模块树名（import 路径用）
	DBPrefix        string // 数据库前缀（如 platform -> p；新结构包名已去前缀，仅供旧模板兼容）
	TableName       string
	TableComment    string
	StructName      string
	LowerStructName string
	LowerTableName  string
	Fields          []FieldData
	FilterFields    []FieldData
	HasFilter       bool
	HasCustomTypes  bool
	Imports         []string
	StdImports      []string // std 组（模板两组渲染，A1 分组口径；Imports 保留供 dao/cache 旧模板）
	ThirdImports    []string // 第三方组
	Enums           []EnumData
	TodoNotes       []string // 文件头提示：gorm 标签表达不了或需要使用者决定的事项，每项一行
}

// FieldData 字段数据
type FieldData struct {
	ColumnName    string
	FieldName     string
	GoType        string
	IsPrimaryKey  bool
	AutoIncrement bool
	NotNull       bool
	DefaultValue  string // 建表语句里的默认值原文（不写入 gorm 标签）
	Comment       string
	IsEnum        bool
	FilterCond    string // filter 零值判断条件（指针 nil / 字符串 len / 数值 0）

	Tag        string // gorm 标签内容（gormTag 生成，不含外层的 gorm:"…"）
	TagLiteral string // 写进源码的结构体标签字面量（tagLiteral 生成）

	HasDefaultValue bool   // 有需要提示的默认值（显式的 DEFAULT NULL 等于没有默认值）
	OnUpdate        string // ON UPDATE 子句的取值原文，没有则为空
	Charset         string // 列级字符集，没有则为空
	Collation       string // 列级排序规则，没有则为空
}

// EnumData 枚举数据
type EnumData struct {
	Name            string
	BaseType        string
	Comment         string
	Values          []EnumValue
	HasStringMethod bool
	TableName       string // 表名，用于生成带前缀的枚举类型名
}

// EnumValue 枚举值
type EnumValue struct {
	Name  string
	Value string
	Label string
}

// GenerateRepository 生成仓库代码
func GenerateRepository(config GeneratorConfig) error {
	// 创建生成器
	gen := NewGenerator(config.DBName, config.OutputDir, config.Overwrite, config.FieldNamingStyle, false)
	gen.module = config.Module

	// 解析SQL
	var parsedTables []schema.Table
	var err error

	if config.SQLFile != "" {
		fmt.Printf("正在解析SQL文件: %s\n", config.SQLFile)

		// 读取SQL文件
		content, readErr := os.ReadFile(config.SQLFile)
		if readErr != nil {
			return fmt.Errorf("读取SQL文件失败: %v", readErr)
		}

		// 解析SQL
		parsedTables, err = schema.ParseSQL(string(content))
		if err != nil {
			return fmt.Errorf("解析SQL失败: %v", err)
		}
	} else if config.SQLContent != "" {
		fmt.Println("正在解析SQL内容...")

		// 直接解析SQL内容
		parsedTables, err = schema.ParseSQL(config.SQLContent)
		if err != nil {
			return fmt.Errorf("解析SQL失败: %v", err)
		}
	}

	// 如果有解析到的表，生成代码
	generated := 0
	if len(parsedTables) > 0 {
		fmt.Printf("找到 %d 个表\n", len(parsedTables))

		// 过滤表
		filteredTables := filterTables(parsedTables, config.Tables)
		fmt.Printf("将生成 %d 个表\n", len(filteredTables))

		// 生成代码
		for _, table := range filteredTables {
			fmt.Printf("生成表: %s\n", table.Name)
			if err := gen.Generate(table); err != nil {
				return fmt.Errorf("生成表 %s 失败: %v", table.Name, err)
			}
			generated++
		}
	} else if len(config.Tables) > 0 {
		// 从数据库直接获取表结构的功能尚未实现，当前仅支持 SQL 输入形态
		fmt.Println("从数据库获取表结构功能待实现")
		fmt.Println("请使用 -sql 或 -sql-content 参数提供SQL内容")
		return fmt.Errorf("需要SQL内容来生成代码")
	}

	// 零产物显式报错：「完成」必须对应真完成了什么——无输入表时打印
	// 完成返回 nil 属于假成功（零产物被包装成成功）
	if generated == 0 {
		return fmt.Errorf("没有可生成的表：请用 -sql 或 -sql-content 提供建表语句（从数据库获取表结构功能待实现，暂不支持免 SQL 生成）；若已指定表名，请核对与建表语句中的表名一致")
	}

	fmt.Println("✅ 仓库代码生成完成！")
	return nil
}

// GenerateRepositoryMultiDB 多数据库仓库代码生成
func GenerateRepositoryMultiDB(config MultiDBGeneratorConfig) error {
	// 解析SQL
	var sqlContent string
	if config.SQLFile != "" {
		fmt.Printf("正在解析SQL文件: %s\n", config.SQLFile)
		content, err := os.ReadFile(config.SQLFile)
		if err != nil {
			return fmt.Errorf("读取SQL文件失败: %v", err)
		}
		sqlContent = string(content)
	} else if config.SQLContent != "" {
		fmt.Println("正在解析SQL内容...")
		sqlContent = config.SQLContent
	} else {
		return fmt.Errorf("需要提供SQL文件或SQL内容")
	}

	// 解析SQL获取数据库和表信息
	dbTables, err := schema.ParseSQLWithDatabaseInfo(sqlContent)
	if err != nil {
		return fmt.Errorf("解析SQL失败: %v", err)
	}

	fmt.Printf("从SQL中解析到 %d 个数据库\n", len(dbTables))

	// 扫描repository目录获取已存在的数据库和表
	existingDBTables, err := ScanRepositoryDirectory()
	if err != nil {
		return fmt.Errorf("扫描repository目录失败: %v", err)
	}

	// 显示已存在的数据库信息
	if len(existingDBTables) > 0 {
		fmt.Println("📁 已存在的数据库和表:")
		for db, tables := range existingDBTables {
			if len(tables) > 0 {
				fmt.Printf("  %s: %d 个表\n", db, len(tables))
			}
		}
	}

	// 如果没有选择数据库，需要用户选择
	if config.SelectedDB == "" {
		// 这里应该由调用者处理数据库选择
		return fmt.Errorf("需要选择数据库")
	}

	// 获取选择的数据库的表
	// 首先尝试直接匹配数据库名
	selectedTables := dbTables[config.SelectedDB]

	// 如果没有找到，检查是否是 "platform" 数据库的情况
	if len(selectedTables) == 0 && config.SelectedDB == "platform" {
		selectedTables = dbTables["platform"]
	}

	// 如果还是没有找到，检查是否所有表都在 "platform" 数据库中
	if len(selectedTables) == 0 && len(dbTables) == 1 {
		// 如果只有一个数据库（可能是 "platform"），使用那个数据库
		for db, tables := range dbTables {
			selectedTables = tables
			// 更新数据库名为实际的数据库名
			if db != "platform" {
				config.SelectedDB = db
			}
			break
		}
	}

	if len(selectedTables) == 0 {
		return fmt.Errorf("数据库 %s 中没有找到表。可用的数据库: %v", config.SelectedDB, getDatabaseNames(dbTables))
	}

	// 如果没有选择表，需要用户选择
	if len(config.SelectedTables) == 0 {
		// 这里应该由调用者处理表选择
		return fmt.Errorf("需要选择表")
	}

	// 过滤选择的表
	var tablesToGenerate []schema.Table
	for _, table := range selectedTables {
		for _, selected := range config.SelectedTables {
			if table.Name == selected {
				tablesToGenerate = append(tablesToGenerate, table)
				break
			}
		}
	}

	if len(tablesToGenerate) == 0 {
		return fmt.Errorf("没有找到匹配的表")
	}

	fmt.Printf("将为数据库 %s 生成 %d 个表\n", config.SelectedDB, len(tablesToGenerate))

	// 目标模块树校验与落点（新模块结构， ：modules/<m>/internal/{model,dao,...}）
	if config.Module == "" {
		return fmt.Errorf("缺少 --module 参数（目标模块树，modules/<m>；先用 mooth new-module 创建）")
	}
	if _, err := os.Stat(filepath.Join("modules", config.Module)); err != nil {
		return fmt.Errorf("模块 %s 不存在于 modules/ 下（先用 mooth new-module %s 创建）", config.Module, config.Module)
	}
	outputDir := filepath.Join("modules", config.Module, "internal")
	gen := NewGenerator(config.SelectedDB, outputDir, config.Overwrite, config.FieldNamingStyle, config.GenerateCache)
	gen.module = config.Module

	for _, table := range tablesToGenerate {
		fmt.Printf("生成表: %s\n", table.Name)
		if err := gen.Generate(table); err != nil {
			return fmt.Errorf("生成表 %s 失败: %v", table.Name, err)
		}
	}

	// A3：迁移自动登记（幂等；锚缺失报错给插入行文本，migrate.go 缺失报错指路）
	entries := make([]migrationEntry, 0, len(tablesToGenerate))
	for _, table := range tablesToGenerate {
		entries = append(entries, migrationEntry{
			StructName:   schema.TableNameToStructName(table.Name),
			TableComment: table.Comment,
		})
	}
	if err := registerMigrations(config.Module, entries); err != nil {
		return err
	}

	fmt.Println("✅ 仓库代码生成完成！")
	return nil
}

// NewGenerator 创建新的生成器
func NewGenerator(dbName, outputDir string, overwrite bool, fieldNamingStyle string, generateCache bool) *Generator {
	gen := &Generator{
		dbName:           dbName,
		outputDir:        outputDir,
		overwrite:        overwrite,
		fieldNamingStyle: fieldNamingStyle,
		generateCache:    generateCache,
		templates:        make(map[string]*template.Template),
	}

	// 加载模板
	gen.loadTemplates()

	return gen
}

// Generate 生成代码
func (g *Generator) Generate(table schema.Table) error {
	// 准备模板数据
	data := g.prepareTemplateData(table)

	// 生成实体文件
	if err := g.generateEntity(data); err != nil {
		return fmt.Errorf("生成实体失败: %v", err)
	}

	// 生成DAO文件
	if err := g.generateDAO(data); err != nil {
		return fmt.Errorf("生成DAO失败: %v", err)
	}

	// 生成缓存文件（cache 能力依赖过滤字段：IDBCache 泛型以 filter 为查询键）
	if g.generateCache {
		if data.HasFilter {
			if err := g.generateCacheFile(data); err != nil {
				return fmt.Errorf("生成缓存失败: %v", err)
			}
		} else {
			fmt.Printf("跳过 cache 生成: 表 %s 无过滤字段（无索引且无 xx_id 列）\n", data.TableName)
		}
	}

	// 生成过滤器文件
	if err := g.generateFilter(data); err != nil {
		return fmt.Errorf("生成过滤器失败: %v", err)
	}

	// 生成类型文件
	if err := g.generateTypes(data); err != nil {
		return fmt.Errorf("生成类型失败: %v", err)
	}

	return nil
}

// prepareTemplateData 准备模板数据
func (g *Generator) prepareTemplateData(table schema.Table) TemplateData {
	data := TemplateData{
		Database:        g.dbName,
		Module:          g.module,
		DBPrefix:        g.getDBPrefix(),
		TableName:       table.Name,
		TableComment:    table.Comment,
		StructName:      schema.TableNameToStructName(table.Name),
		LowerStructName: strings.ToLower(schema.TableNameToStructName(table.Name)[:1]) + schema.TableNameToStructName(table.Name)[1:],
		LowerTableName:  strings.ToLower(table.Name),
		Fields:          make([]FieldData, 0, len(table.Fields)),
		FilterFields:    make([]FieldData, 0),
		HasFilter:       false,
		HasCustomTypes:  false,
		Imports:         []string{"gorm.io/gorm", "time"},
	}

	// 处理字段
	for _, field := range table.Fields {
		// 跳过GORM标准字段
		if g.isGormStandardField(field.Name) {
			continue
		}

		fieldData := g.prepareFieldData(field)
		fieldData.Tag = gormTag(field, table, modelHasSoftDelete)
		fieldData.TagLiteral = tagLiteral(fieldData.Tag)
		data.Fields = append(data.Fields, fieldData)

		// 检查是否应该包含在过滤器中
		// 只包含xx_id字段和有索引的字段
		if g.shouldIncludeInFilter(field, table.Indexes) {
			// 对于filter字段，我们需要使用指针类型
			filterFieldData := g.prepareFilterFieldData(field)
			data.FilterFields = append(data.FilterFields, filterFieldData)
			data.HasFilter = true
		}

		// 检查是否有自定义类型
		if fieldData.IsEnum {
			data.HasCustomTypes = true
		}

		// 检查是否需要导入额外的包（用于model）
		goType := schema.MySQLToGoType(field.Type)
		if goType == "decimal.Decimal" && !contains(data.Imports, "github.com/shopspring/decimal") {
			data.Imports = append(data.Imports, "github.com/shopspring/decimal")
		} else if goType == "time.Time" && !contains(data.Imports, "time") {
			data.Imports = append(data.Imports, "time")
		} else if goType == "datatypes.JSON" && !contains(data.Imports, "gorm.io/datatypes") {
			data.Imports = append(data.Imports, "gorm.io/datatypes")
		}
	}

	// 检测枚举字段
	enums := g.detectEnums(table)

	data.Enums = enums

	// 文件头提示：表达不了的约束、降级的唯一索引、默认值清单等
	data.TodoNotes = todoNotes(table, data.Fields)

	// std/第三方两组（A1：model/filter 模板分组渲染，goimports 口径）
	data.StdImports, data.ThirdImports = splitImports(data.Imports)

	return data
}

// splitImports 按 goimports 分组口径切分 import 路径。std 判据：首段为纯 ASCII
// 字母——std 库路径段永远纯字母（time/context/fmt）；域名首段必含点
// （gorm.io、github.com）、本地路径首段可含连字符（server-api）皆入第三方组。
// 调用域不变量：mooth 生成物 import 仅此三类，出现新形态时此处须先扩测试。
func splitImports(paths []string) (std, third []string) {
	std, third = []string{}, []string{}
	for _, p := range paths {
		first := p
		if i := strings.Index(p, "/"); i >= 0 {
			first = p[:i]
		}
		if isASCIILetters(first) {
			std = append(std, p)
		} else {
			third = append(third, p)
		}
	}
	sort.Strings(std)
	sort.Strings(third)
	return std, third
}

// isASCIILetters 纯 ASCII 字母段判定（std 路径段形态）。
func isASCIILetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// prepareFieldData 准备字段数据
func (g *Generator) prepareFieldData(field schema.Field) FieldData {
	goType := schema.MySQLToGoType(field.Type)

	// 检查是否为枚举
	mysqlType := strings.ToUpper(field.Type)
	isEnum := strings.Contains(mysqlType, "ENUM")

	// 检查是否为tinyint(2)枚举字段
	if !isEnum && strings.HasPrefix(mysqlType, "TINYINT") {
		// 检查是否有括号
		if idx := strings.Index(mysqlType, "("); idx != -1 {
			start := idx + 1
			end := strings.Index(mysqlType, ")")
			if end != -1 {
				sizeStr := mysqlType[start:end]
				// 如果括号内是2，则可能是枚举字段
				if sizeStr == "2" {
					// 检查注释中是否有枚举定义
					if enumValues := g.parseEnumFromComment(field.Name, field.Comment); len(enumValues) > 0 {
						isEnum = true
					}
				}
			}
		}
	}

	// 处理指针类型
	if schema.ShouldUsePointer(field) {
		goType = schema.GetPointerType(goType)
	}

	// 使用指定的字段名格式
	fieldName := schema.ColumnNameToFieldNameWithStyle(field.Name, g.fieldNamingStyle)

	return FieldData{
		ColumnName:    field.Name,
		FieldName:     fieldName,
		GoType:        goType,
		IsPrimaryKey:  field.IsPrimaryKey,
		AutoIncrement: field.AutoIncrement,
		NotNull:       field.NotNull,
		DefaultValue:  field.Default,
		Comment:       field.Comment,
		IsEnum:        isEnum,
		FilterCond:    filterCond(goType),

		HasDefaultValue: hasDefaultValue(field.Default),
		OnUpdate:        field.OnUpdate,
		Charset:         field.Charset,
		Collation:       field.Collation,
	}
}

// filterCond filter 零值判断条件：指针 nil、字符串/slice len、数值 0（repository-standard）。
func filterCond(goType string) string {
	switch {
	case strings.HasPrefix(goType, "*"):
		return "v != nil"
	case goType == "string" || strings.HasPrefix(goType, "[]"):
		return "len(v) > 0"
	default:
		return "v != 0"
	}
}

// prepareFilterFieldData 准备过滤器字段数据
func (g *Generator) prepareFilterFieldData(field schema.Field) FieldData {
	// 获取Go类型（与model保持一致）
	goType := schema.MySQLToGoType(field.Type)

	// 检查是否为枚举
	mysqlType := strings.ToUpper(field.Type)
	isEnum := strings.Contains(mysqlType, "ENUM")

	// 检查是否为tinyint(2)枚举字段
	if !isEnum && strings.HasPrefix(mysqlType, "TINYINT") {
		// 检查是否有括号
		if idx := strings.Index(mysqlType, "("); idx != -1 {
			start := idx + 1
			end := strings.Index(mysqlType, ")")
			if end != -1 {
				sizeStr := mysqlType[start:end]
				// 如果括号内是2，则可能是枚举字段
				if sizeStr == "2" {
					// 检查注释中是否有枚举定义
					if enumValues := g.parseEnumFromComment(field.Name, field.Comment); len(enumValues) > 0 {
						isEnum = true
					}
				}
			}
		}
	}

	// 对于filter字段，类型应该与model保持一致
	// 如果model字段使用指针，filter字段也使用指针
	if schema.ShouldUsePointer(field) {
		goType = schema.GetPointerType(goType)
	}

	// 使用指定的字段名格式
	fieldName := schema.ColumnNameToFieldNameWithStyle(field.Name, g.fieldNamingStyle)

	return FieldData{
		ColumnName:    field.Name,
		FieldName:     fieldName,
		GoType:        goType,
		IsPrimaryKey:  field.IsPrimaryKey,
		AutoIncrement: field.AutoIncrement,
		NotNull:       field.NotNull,
		DefaultValue:  field.Default,
		Comment:       field.Comment,
		IsEnum:        isEnum,
		FilterCond:    filterCond(goType),

		HasDefaultValue: hasDefaultValue(field.Default),
		OnUpdate:        field.OnUpdate,
		Charset:         field.Charset,
		Collation:       field.Collation,
	}
}

// detectEnums 检测枚举字段
func (g *Generator) detectEnums(table schema.Table) []EnumData {
	var enums []EnumData

	for _, field := range table.Fields {
		mysqlType := strings.ToUpper(field.Type)

		// 检测ENUM类型
		if strings.Contains(mysqlType, "ENUM") {
			// 生成基础枚举类型名
			baseTypeName := schema.ColumnNameToFieldName(field.Name)
			// 获取带表名前缀的完整类型名
			typeName := g.getEnumTypeNameWithPrefix(EnumData{
				Name:      baseTypeName,
				TableName: table.Name,
			})
			enumValues := g.parseEnumValues(field.Name, field.Type)

			// 为每个枚举值生成常量名（使用完整类型名）
			for i := range enumValues {
				enumValues[i].Name = g.generateEnumConstantName(typeName, enumValues[i].Label)
			}

			enum := EnumData{
				Name:      typeName, // 存储完整类型名
				BaseType:  "string",
				Comment:   field.Comment,
				Values:    enumValues,
				TableName: table.Name,
			}
			enum.HasStringMethod = len(enum.Values) > 0
			enums = append(enums, enum)
		}

		// 检测tinyint(2)类型，通过注释解析枚举
		if strings.HasPrefix(mysqlType, "TINYINT") {
			// 检查是否有括号
			if idx := strings.Index(mysqlType, "("); idx != -1 {
				start := idx + 1
				end := strings.Index(mysqlType, ")")
				if end != -1 {
					sizeStr := mysqlType[start:end]
					// 如果括号内是2，则可能是枚举字段
					if sizeStr == "2" {
						// 尝试从注释中解析枚举值
						if enumValues := g.parseEnumFromComment(field.Name, field.Comment); len(enumValues) > 0 {
							// 生成基础枚举类型名
							baseTypeName := schema.ColumnNameToFieldName(field.Name)
							// 获取带表名前缀的完整类型名
							typeName := g.getEnumTypeNameWithPrefix(EnumData{
								Name:      baseTypeName,
								TableName: table.Name,
							})

							// 为每个枚举值生成常量名（使用完整类型名）
							for i := range enumValues {
								enumValues[i].Name = g.generateEnumConstantName(typeName, enumValues[i].Label)
							}

							enum := EnumData{
								Name:      typeName, // 存储完整类型名
								BaseType:  "int8",
								Comment:   field.Comment,
								Values:    enumValues,
								TableName: table.Name,
							}
							enum.HasStringMethod = len(enum.Values) > 0
							enums = append(enums, enum)
						}
					}
				}
			}
		}
	}

	return enums
}

// parseEnumValues 解析枚举值
func (g *Generator) parseEnumValues(fieldName, enumType string) []EnumValue {
	var values []EnumValue

	// 提取枚举值
	start := strings.Index(enumType, "(")
	end := strings.LastIndex(enumType, ")")
	if start == -1 || end == -1 {
		return values
	}

	enumValuesStr := enumType[start+1 : end]
	enumValues := strings.Split(enumValuesStr, ",")

	for _, value := range enumValues {
		value = strings.TrimSpace(value)
		value = strings.Trim(value, "'")

		if value != "" {
			enumValue := EnumValue{
				Name:  "", // 将在创建EnumData时填充
				Value: fmt.Sprintf(`"%s"`, value),
				Label: value,
			}
			values = append(values, enumValue)
		}
	}

	return values
}

// generateEnumConstantName 生成枚举常量名
// 将中文标签转换为英文常量名，并添加枚举类型前缀
func (g *Generator) generateEnumConstantName(typeName, label string) string {
	// 简单的映射表
	mapping := map[string]string{
		"禁用":  "Disabled",
		"启用":  "Enabled",
		"待支付": "Pending",
		"已支付": "Paid",
		"已发货": "Shipped",
		"已完成": "Completed",
		"已取消": "Cancelled",
		"待处理": "Pending",
		"进行中": "Processing",
		"正常":  "Normal",
		"锁定":  "Locked",
		"异常":  "Abnormal",
		"成功":  "Success",
		"失败":  "Failed",
		"是":   "Yes",
		"否":   "No",
		"真":   "True",
		"假":   "False",
		"无效":  "Invalid",
		"未知":  "Unknown",
		"有效":  "Valid",
	}

	// 检查映射表获取基础常量名
	var baseName string
	if eng, ok := mapping[label]; ok {
		baseName = eng
	} else {
		// 如果没有映射，使用拼音或简单的英文转换
		baseName = schema.ToPascalCase(label)
	}

	// 返回带类型名前缀的常量名
	return typeName + baseName
}

// getEnumTypeNameWithPrefix 获取带表名前缀的枚举类型名
func (g *Generator) getEnumTypeNameWithPrefix(enum EnumData) string {
	if enum.TableName == "" {
		return enum.Name
	}
	// 将表名转换为PascalCase并添加到枚举名前
	tableNamePascal := schema.TableNameToStructName(enum.TableName)
	return tableNamePascal + enum.Name
}

// parseEnumFromComment 从注释中解析枚举值
// 注释格式示例: "状态: 0-禁用, 1-启用" 或 "状态: 禁用(0), 启用(1)"
func (g *Generator) parseEnumFromComment(fieldName, comment string) []EnumValue {
	var values []EnumValue

	if comment == "" {
		return values
	}

	// 尝试解析格式1: "状态: 0-禁用, 1-启用" 或 "状态：0-禁用, 1-启用"
	// 查找冒号后的内容（支持中文和英文冒号）
	colonIndex := strings.Index(comment, ":")
	if colonIndex == -1 {
		// 尝试中文冒号
		colonIndex = strings.Index(comment, "：")
		if colonIndex == -1 {
			return values
		}
		// 中文冒号是3个字节的UTF-8字符，需要跳过整个字符
		colonIndex += 2 // 跳过完整的UTF-8字符（3个字节，索引加2）
	}

	enumStr := strings.TrimSpace(comment[colonIndex+1:])
	if enumStr == "" {
		return values
	}

	// 分割枚举项（支持中文和英文逗号）
	// 先将中文逗号替换为英文逗号
	enumStr = strings.ReplaceAll(enumStr, "，", ",")
	enumItems := strings.Split(enumStr, ",")
	for _, item := range enumItems {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		// 尝试解析格式: "0-禁用" 或 "禁用(0)"
		var value, label string

		// 尝试解析格式: "0-禁用" 或 "-1-无效" 或 "禁用(0)" 或 "禁用（0）"
		// 使用正则表达式匹配
		// 格式1: 数字-标签 (如 "0-禁用" 或 "-1-无效")
		// 格式2: 标签(数字) (如 "禁用(0)" 或 "禁用（-1）")

		// 先尝试格式2: 标签(数字)
		leftParen := strings.Index(item, "(")
		rightParen := strings.Index(item, ")")

		// 如果没有英文括号，尝试中文括号
		if leftParen == -1 || rightParen == -1 {
			leftParen = strings.Index(item, "（")
			rightParen = strings.Index(item, "）")
		}

		if leftParen != -1 && rightParen != -1 && rightParen > leftParen {
			label = strings.TrimSpace(item[:leftParen])
			value = strings.TrimSpace(item[leftParen+1 : rightParen])
		} else {
			// 尝试格式1: 数字-标签
			// 查找第一个"-"，但排除负号的情况
			dashIndex := -1
			for i := 0; i < len(item); i++ {
				if item[i] == '-' {
					// 如果是第一个字符，可能是负号，继续查找
					if i == 0 {
						continue
					}
					// 检查前面字符
					prevChar := item[i-1]
					// 如果前面是数字或空格，这可能是分隔符
					if (prevChar >= '0' && prevChar <= '9') || prevChar == ' ' {
						dashIndex = i
						break
					}
				}
			}

			if dashIndex != -1 {
				value = strings.TrimSpace(item[:dashIndex])
				label = strings.TrimSpace(item[dashIndex+1:])
			}
		}

		if value != "" && label != "" {
			// 确保值是数字
			if _, err := fmt.Sscanf(value, "%d", new(int)); err == nil {
				enumValue := EnumValue{
					Name:  "", // 将在创建EnumData时填充
					Value: value,
					Label: label,
				}
				values = append(values, enumValue)
			}
		}
	}

	return values
}

// prepareFilterTemplateData 为filter文件准备模板数据
func (g *Generator) prepareFilterTemplateData(data TemplateData) TemplateData {
	// 复制原始数据
	filterData := data

	// 为filter文件准备导入包
	filterImports := []string{}

	// 收集filter字段需要的导入包
	for _, field := range data.FilterFields {
		// 获取基础类型（去掉指针符号）
		baseType := strings.TrimPrefix(field.GoType, "*")

		// 检查是否需要导入包
		if baseType == "decimal.Decimal" && !contains(filterImports, "github.com/shopspring/decimal") {
			filterImports = append(filterImports, "github.com/shopspring/decimal")
		} else if baseType == "time.Time" && !contains(filterImports, "time") {
			filterImports = append(filterImports, "time")
		} else if baseType == "datatypes.JSON" && !contains(filterImports, "gorm.io/datatypes") {
			filterImports = append(filterImports, "gorm.io/datatypes")
		}
	}

	// 设置filter文件的导入包
	filterData.Imports = filterImports

	// std/第三方两组（A1：filter 模板分组渲染）
	filterData.StdImports, filterData.ThirdImports = splitImports(filterImports)

	return filterData
}

// loadTemplates 加载模板
func (g *Generator) loadTemplates() {
	templateFiles := map[string]string{
		"model":  "templates/model.go.tmpl",
		"dao":    "templates/dao.go.tmpl",
		"cache":  "templates/cache.go.tmpl",
		"filter": "templates/filter.go.tmpl",
		"attr":   "templates/attr.go.tmpl",
	}

	for name, tmplPath := range templateFiles {
		content, err := templateFS.ReadFile(tmplPath)
		if err != nil {
			// 内嵌资产缺失属构建期问题，直接报错
			panic(fmt.Sprintf("内嵌模板 %s 缺失: %v", tmplPath, err))
		}
		tmpl, err := template.New(name).Parse(string(content))
		if err != nil {
			panic(fmt.Sprintf("解析模板 %s 失败: %v", tmplPath, err))
		}
		g.templates[name] = tmpl
	}
}

// generateEntity 生成实体文件
func (g *Generator) generateEntity(data TemplateData) error {
	// 生成文件路径 - 放在 {库名首字母}model/ 目录下
	entityDir := filepath.Join(g.outputDir, "model") // modules/<m>/internal/model（去 p 前缀）
	// 使用表的单数形式作为文件名
	singularName := schema.TableNameToSingular(data.TableName)
	entityPath := filepath.Join(entityDir, fmt.Sprintf("%s.go", strings.ToLower(singularName)))

	// 渲染模板
	var buf strings.Builder
	if err := g.templates["model"].Execute(&buf, data); err != nil {
		return fmt.Errorf("渲染实体模板失败: %v", err)
	}

	// 写入文件
	return g.writeFile(entityPath, buf.String())
}

// generateDAO 生成DAO文件
func (g *Generator) generateDAO(data TemplateData) error {
	// 生成文件路径 - 放在 {库名首字母}dao/ 目录下
	daoDir := filepath.Join(g.outputDir, "dao")
	// 使用表的单数形式作为文件名
	singularName := schema.TableNameToSingular(data.TableName)
	daoPath := filepath.Join(daoDir, fmt.Sprintf("%s.go", strings.ToLower(singularName)))

	// 渲染模板
	var buf strings.Builder
	if err := g.templates["dao"].Execute(&buf, data); err != nil {
		return fmt.Errorf("渲染DAO模板失败: %v", err)
	}

	// 写入文件
	return g.writeFile(daoPath, buf.String())
}

// generateCacheFile 生成缓存文件
func (g *Generator) generateCacheFile(data TemplateData) error {
	// 生成文件路径 - 放在 {库名首字母}cache/ 目录下
	cacheDir := filepath.Join(g.outputDir, "cache")
	// 使用表的单数形式作为文件名
	singularName := schema.TableNameToSingular(data.TableName)
	cachePath := filepath.Join(cacheDir, fmt.Sprintf("%s.go", strings.ToLower(singularName)))

	// 渲染模板
	var buf strings.Builder
	if err := g.templates["cache"].Execute(&buf, data); err != nil {
		return fmt.Errorf("渲染缓存模板失败: %v", err)
	}

	// 写入文件
	return g.writeFile(cachePath, buf.String())
}

// generateFilter 生成过滤器文件
func (g *Generator) generateFilter(data TemplateData) error {
	if !data.HasFilter {
		return nil
	}

	// 为filter文件准备专门的导入包
	filterData := g.prepareFilterTemplateData(data)

	// 生成文件路径 - 放在 {库名首字母}filter/ 目录下
	filterDir := filepath.Join(g.outputDir, "filter")
	// 使用表的单数形式作为文件名
	singularName := schema.TableNameToSingular(data.TableName)
	filterPath := filepath.Join(filterDir, fmt.Sprintf("%s.go", strings.ToLower(singularName)))

	// 渲染模板
	var buf strings.Builder
	if err := g.templates["filter"].Execute(&buf, filterData); err != nil {
		return fmt.Errorf("渲染过滤器模板失败: %v", err)
	}

	// 写入文件
	return g.writeFile(filterPath, buf.String())
}

// generateTypes 生成类型文件
func (g *Generator) generateTypes(data TemplateData) error {
	if !data.HasCustomTypes {
		return nil
	}

	// 生成文件路径 - 放在 {库名首字母}attr/ 目录下
	typesDir := filepath.Join(g.outputDir, "attr")
	// 使用表的单数形式作为文件名
	singularName := schema.TableNameToSingular(data.TableName)
	typesPath := filepath.Join(typesDir, fmt.Sprintf("%s.go", strings.ToLower(singularName)))

	// 渲染模板
	var buf strings.Builder
	if err := g.templates["attr"].Execute(&buf, data); err != nil {
		return fmt.Errorf("渲染类型模板失败: %v", err)
	}

	// 写入文件
	return g.writeFile(typesPath, buf.String())
}

// ensureDir 确保目录存在
func (g *Generator) ensureDir(dir string) error {
	return os.MkdirAll(dir, 0755)
}

// writeFile 写入文件
func (g *Generator) writeFile(path, content string) error {
	// 检查文件是否存在（不覆盖；报错里给出路，使用者在报错现场就能看到）
	if !g.overwrite {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("文件已存在: %s（未覆盖）。确认要覆盖请加 --overwrite（直接覆盖，原文件不保留），或手工合并", path)
		}
	}

	// 确保目录存在
	dir := filepath.Dir(path)
	if err := g.ensureDir(dir); err != nil {
		return err
	}

	// 写入文件
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return err
	}

	// 格式化Go代码
	return g.formatGoFile(path)
}

// formatGoFile 归一格式化 Go 文件（gofmt 超集 + import 三段归位；库内调用
// 替代原 gofmt 子进程——无 PATH 依赖，产物与仓内 make fmt 同口径）
func (g *Generator) formatGoFile(path string) error {
	// 检查是否为Go文件
	if !strings.HasSuffix(path, ".go") {
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读文件 %s 失败: %v", path, err)
	}
	processed, err := importfmt.Format(path, data)
	if err != nil {
		return fmt.Errorf("格式化文件 %s 失败: %v\n--- 文件内容 ---\n%s", path, err, data)
	}
	if err := os.WriteFile(path, processed, 0o644); err != nil {
		return fmt.Errorf("写文件 %s 失败: %v", path, err)
	}

	return nil
}

// isGormStandardField 检查是否为GORM标准字段
func (g *Generator) isGormStandardField(fieldName string) bool {
	return isFixedModelColumn(fieldName)
}

// isFixedModelColumn 判断是否为模型固定输出的列（不来自建表语句的列定义）
func isFixedModelColumn(columnName string) bool {
	switch strings.ToLower(columnName) {
	case "id", "created_at", "updated_at", "deleted_at":
		return true
	}
	return false
}

// shouldIncludeInFilter 判断字段是否应该包含在过滤器中
// 只包含xx_id字段和有索引的字段
func (g *Generator) shouldIncludeInFilter(field schema.Field, indexes []schema.Index) bool {
	// 跳过主键和GORM标准字段
	if field.IsPrimaryKey || g.isGormStandardField(field.Name) {
		return false
	}

	// 检查是否为xx_id字段（以_id结尾）
	if strings.HasSuffix(strings.ToLower(field.Name), "_id") {
		return true
	}

	// 检查字段是否有索引
	for _, index := range indexes {
		for _, column := range index.Columns {
			if column == field.Name {
				return true
			}
		}
	}

	// 检查类型，跳过不适合过滤的字段类型
	mysqlType := strings.ToUpper(field.Type)
	if strings.Contains(mysqlType, "TEXT") || strings.Contains(mysqlType, "BLOB") {
		return false
	}

	// 检查字段名，跳过敏感字段
	lowerName := strings.ToLower(field.Name)
	if strings.Contains(lowerName, "password") || strings.Contains(lowerName, "token") {
		return false
	}

	return false
}

// contains 检查切片是否包含元素
func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// getDBPrefix 获取数据库前缀（首字母小写）
func (g *Generator) getDBPrefix() string {
	if g.dbName == "" {
		return ""
	}
	return strings.ToLower(g.dbName[:1])
}

// filterTables 过滤表
func filterTables(allTables []schema.Table, selectedTables []string) []schema.Table {
	if len(selectedTables) == 0 {
		return allTables
	}

	var filtered []schema.Table
	for _, table := range allTables {
		for _, selected := range selectedTables {
			if table.Name == selected {
				filtered = append(filtered, table)
				break
			}
		}
	}
	return filtered
}

// ScanRepositoryDirectory 扫描repository目录，获取已存在的数据库和表信息
func ScanRepositoryDirectory() (map[string][]string, error) {
	// 检查repository目录是否存在
	if _, err := os.Stat("repository"); os.IsNotExist(err) {
		return make(map[string][]string), nil
	}

	dbTables := make(map[string][]string)

	// 遍历repository目录下的所有子目录
	entries, err := os.ReadDir("repository")
	if err != nil {
		return nil, fmt.Errorf("读取repository目录失败: %v", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			dbName := entry.Name()

			// 过滤掉 shared 目录，这是共享数据目录而不是数据库目录
			if dbName == "shared" {
				continue
			}

			tables := []string{}

			// 检查该数据库目录下的model目录
			modelDir := filepath.Join("repository", dbName, fmt.Sprintf("%smodel", strings.ToLower(dbName[:1])))
			if _, err := os.Stat(modelDir); err == nil {
				// 读取model目录下的所有.go文件
				files, err := os.ReadDir(modelDir)
				if err == nil {
					for _, file := range files {
						if !file.IsDir() && strings.HasSuffix(file.Name(), ".go") {
							// 提取表名（文件名去掉.go后缀）
							tableName := strings.TrimSuffix(file.Name(), ".go")
							tables = append(tables, tableName)
						}
					}
				}
			}

			dbTables[dbName] = tables
		}
	}

	return dbTables, nil
}

// getDatabaseNames 获取数据库名列表
func getDatabaseNames(dbTables map[string][]schema.Table) []string {
	names := make([]string, 0, len(dbTables))
	for name := range dbTables {
		names = append(names, name)
	}
	return names
}
