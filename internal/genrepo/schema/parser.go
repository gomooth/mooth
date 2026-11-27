package schema

import (
	"regexp"
	"strings"
)

// ParseSQL 解析SQL建表语句
func ParseSQL(sql string) ([]Table, error) {
	// 分割SQL语句
	statements := splitSQLStatements(sql)

	var tables []Table
	for _, stmt := range statements {
		if isCreateTableStatement(stmt) {
			table, err := parseCreateTable(stmt)
			if err != nil {
				return nil, err
			}
			tables = append(tables, table)
		}
	}

	return tables, nil
}

// ParseSQLWithDatabaseInfo 解析SQL并返回按数据库分组的表信息
func ParseSQLWithDatabaseInfo(sql string) (map[string][]Table, error) {
	// 首先解析USE语句获取默认数据库
	defaultDatabase := "platform" // 默认数据库改为platform
	useDatabase := parseUseDatabase(sql)
	if useDatabase != "" {
		defaultDatabase = useDatabase
	}

	tables, err := ParseSQL(sql)
	if err != nil {
		return nil, err
	}

	// 按数据库分组
	dbTables := make(map[string][]Table)
	for _, table := range tables {
		dbName := table.Database
		if dbName == "" {
			dbName = defaultDatabase // 如果没有指定数据库，使用解析到的默认数据库
		}
		dbTables[dbName] = append(dbTables[dbName], table)
	}

	return dbTables, nil
}

// parseUseDatabase 解析USE语句获取数据库名
func parseUseDatabase(sql string) string {
	// 分割SQL语句
	statements := splitSQLStatements(sql)

	for _, stmt := range statements {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}

		// 检查是否为USE语句
		upperStmt := strings.ToUpper(stmt)
		if strings.HasPrefix(upperStmt, "USE ") {
			// 提取数据库名
			// 格式: USE database_name;
			// 可能包含反引号: USE `database_name`;
			useRegex := regexp.MustCompile(`(?i)USE\s+(?:` + "`" + `([^` + "`" + `]+)` + "`" + `|([a-zA-Z_][a-zA-Z0-9_]*))`)
			matches := useRegex.FindStringSubmatch(stmt)
			if len(matches) > 1 {
				// 检查是反引号形式还是普通形式
				if matches[1] != "" {
					return matches[1] // 反引号形式
				} else if matches[2] != "" {
					return matches[2] // 普通形式
				}
			}
		}
	}

	return ""
}

// splitSQLStatements 分割SQL语句
func splitSQLStatements(sql string) []string {
	// 简单的分割逻辑，按分号分割
	statements := strings.Split(sql, ";")
	var result []string
	for _, stmt := range statements {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}

		// 检查是否包含非注释内容
		lines := strings.Split(stmt, "\n")
		hasNonComment := false
		for _, line := range lines {
			trimmedLine := strings.TrimSpace(line)
			if trimmedLine != "" && !strings.HasPrefix(trimmedLine, "--") {
				hasNonComment = true
				break
			}
		}

		if hasNonComment {
			result = append(result, stmt)
		}
	}
	return result
}

// isCreateTableStatement 判断是否为CREATE TABLE语句
func isCreateTableStatement(stmt string) bool {
	// 移除注释行
	lines := strings.Split(stmt, "\n")
	var cleanedLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "--") {
			cleanedLines = append(cleanedLines, trimmed)
		}
	}
	cleanedStmt := strings.Join(cleanedLines, " ")

	cleanedStmt = strings.ToUpper(strings.TrimSpace(cleanedStmt))
	return strings.HasPrefix(cleanedStmt, "CREATE TABLE")
}

// parseCreateTable 解析CREATE TABLE语句
func parseCreateTable(stmt string) (Table, error) {
	table := Table{}

	// 提取表名 - 支持有反引号和无反引号，大小写不敏感
	// 匹配: CREATE TABLE `database`.`table_name` 或 CREATE TABLE database.table_name 或 CREATE TABLE `table_name`
	// 支持 database.table 格式
	tableNameRegex := regexp.MustCompile(`(?i)CREATE TABLE\s+(?:IF NOT EXISTS\s+)?(?:` + "`" + `([^` + "`" + `]+)` + "`" + `\.` + "`" + `([^` + "`" + `]+)` + "`" + `|([a-zA-Z0-9_]+)\.([a-zA-Z0-9_]+)|` + "`" + `([^` + "`" + `]+)` + "`" + `|([a-zA-Z0-9_]+))`)
	matches := tableNameRegex.FindStringSubmatch(stmt)
	if len(matches) > 1 {
		// 检查是哪种形式
		if matches[1] != "" && matches[2] != "" {
			// 形式1: `database`.`table`
			table.Database = matches[1]
			table.Name = matches[2]
		} else if matches[3] != "" && matches[4] != "" {
			// 形式2: database.table
			table.Database = matches[3]
			table.Name = matches[4]
		} else if matches[5] != "" {
			// 形式3: `table`
			table.Name = matches[5]
		} else if matches[6] != "" {
			// 形式4: table
			table.Name = matches[6]
		}
	}

	// 提取表注释 - 支持 COMMENT = 'xxx' 和 comment 'xxx' 格式
	// 需要确保匹配的是表级别的注释，而不是字段注释
	// 查找最后一个分号之后的注释
	lines := strings.Split(stmt, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}

		// 检查是否包含表注释
		tableCommentRegex := regexp.MustCompile(`(?i)COMMENT\s*(?:=\s*)?'([^']*)'`)
		matches := tableCommentRegex.FindStringSubmatch(line)
		if len(matches) > 1 {
			table.Comment = matches[1]
			break
		}

		// 如果遇到其他SQL关键字，停止搜索
		if strings.Contains(strings.ToUpper(line), "ENGINE=") ||
			strings.Contains(strings.ToUpper(line), "CHARSET=") ||
			strings.Contains(strings.ToUpper(line), "COLLATE=") ||
			strings.Contains(strings.ToUpper(line), "PRIMARY KEY") ||
			strings.Contains(strings.ToUpper(line), "UNIQUE KEY") ||
			strings.Contains(strings.ToUpper(line), "KEY ") ||
			strings.Contains(strings.ToUpper(line), "INDEX ") ||
			strings.Contains(strings.ToUpper(line), "CONSTRAINT ") {
			// 这些是表定义的一部分，继续向上搜索
			continue
		}

		// 如果遇到字段定义，停止搜索
		if strings.Contains(line, "`") || strings.Contains(line, "int") ||
			strings.Contains(line, "varchar") || strings.Contains(line, "datetime") ||
			strings.Contains(line, "timestamp") || strings.Contains(line, "decimal") ||
			strings.Contains(line, "json") {
			break
		}
	}

	// 提取字段定义部分
	fieldSectionRegex := regexp.MustCompile(`\(([\s\S]*)\)`)
	matches = fieldSectionRegex.FindStringSubmatch(stmt)
	if len(matches) > 1 {
		fieldSection := matches[1]
		parseFieldSection(fieldSection, &table)
	}

	return table, nil
}

// parseFieldSection 解析字段定义部分
func parseFieldSection(section string, table *Table) {
	// 分割字段定义
	lines := strings.Split(section, "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}

		// 检查是否为字段定义
		if isFieldDefinition(line) {
			field := parseFieldDefinition(line)
			table.Fields = append(table.Fields, field)

			// 检查是否为主键
			if field.IsPrimaryKey {
				table.PrimaryKeys = append(table.PrimaryKeys, field.Name)
			}
		} else if isPrimaryKeyDefinition(line) {
			// 解析复合主键
			pkFields := parsePrimaryKeyDefinition(line)
			table.PrimaryKeys = append(table.PrimaryKeys, pkFields...)

			// 更新字段的主键标记
			for i := range table.Fields {
				for _, pkField := range pkFields {
					if table.Fields[i].Name == pkField {
						table.Fields[i].IsPrimaryKey = true
					}
				}
			}
		} else if isIndexDefinition(line) {
			// 解析索引
			index := parseIndexDefinition(line)
			table.Indexes = append(table.Indexes, index)
		}
	}
}

// isFieldDefinition 判断是否为字段定义
func isFieldDefinition(line string) bool {
	// 判断是否为字段定义
	// 字段定义通常以字段名开头，后面跟着数据类型
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "--") {
		return false
	}

	// 检查是否为约束或索引定义
	upperLine := strings.ToUpper(line)
	if strings.HasPrefix(upperLine, "PRIMARY KEY") ||
		strings.HasPrefix(upperLine, "UNIQUE KEY") ||
		strings.HasPrefix(upperLine, "KEY") ||
		strings.HasPrefix(upperLine, "FOREIGN KEY") ||
		strings.HasPrefix(upperLine, "INDEX") ||
		strings.HasPrefix(upperLine, "CONSTRAINT") ||
		strings.HasPrefix(upperLine, ")") {
		return false
	}

	// 检查是否包含常见的数据类型
	dataTypes := []string{"INT", "VARCHAR", "CHAR", "TEXT", "DECIMAL", "FLOAT", "DOUBLE", "DATETIME", "TIMESTAMP", "DATE", "TIME", "YEAR", "BLOB", "JSON", "BOOLEAN", "TINYINT", "SMALLINT", "MEDIUMINT", "BIGINT", "ENUM", "SET"}

	// 检查是否以字段名开头（可能有反引号或没有）
	// 字段名可能是：`field_name` 或 field_name
	fieldNamePattern := `^(?:` + "`" + `[^` + "`" + `]+` + "`" + `|[a-zA-Z_][a-zA-Z0-9_]*)`
	fieldNameRegex := regexp.MustCompile(fieldNamePattern)
	if !fieldNameRegex.MatchString(line) {
		return false
	}

	// 检查是否包含数据类型
	for _, dataType := range dataTypes {
		if strings.Contains(upperLine, dataType) {
			return true
		}
	}

	return false
}

// parseFieldDefinition 解析字段定义
func parseFieldDefinition(line string) Field {
	field := Field{}

	// 提取字段名 - 支持有反引号和无反引号
	// 匹配: `field_name` 或 field_name
	fieldNameRegex := regexp.MustCompile("`([^`]+)`|^([a-zA-Z_][a-zA-Z0-9_]*)")
	matches := fieldNameRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		// 检查是反引号形式还是普通形式
		if matches[1] != "" {
			field.Name = matches[1] // 反引号形式
		} else if matches[2] != "" {
			field.Name = matches[2] // 普通形式
		}
	}

	// 提取字段类型 - 支持有反引号和无反引号
	// 匹配: `field_name` type 或 field_name type
	// 需要捕获完整的类型定义，包括括号和UNSIGNED标记
	// 例如: TINYINT(1) UNSIGNED, INT UNSIGNED, VARCHAR(255)
	typeRegex := regexp.MustCompile("(?:`[^`]+`|[a-zA-Z_][a-zA-Z0-9_]*)\\s+([a-zA-Z]+(?:\\([^)]+\\))?(?:\\s+UNSIGNED)?)")
	matches = typeRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		field.Type = strings.ToUpper(matches[1])
	}

	// 检查是否为主键
	if strings.Contains(strings.ToUpper(line), "PRIMARY KEY") {
		field.IsPrimaryKey = true
	}

	// 检查是否自增
	if strings.Contains(strings.ToUpper(line), "AUTO_INCREMENT") {
		field.AutoIncrement = true
	}

	// 检查是否非空
	if strings.Contains(strings.ToUpper(line), "NOT NULL") {
		field.NotNull = true
	}

	// 提取默认值
	defaultRegex := regexp.MustCompile(`DEFAULT\s+('([^']*)'|([^,\s]+))`)
	matches = defaultRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		field.Default = strings.Trim(matches[1], "'")
	}

	// 提取注释 - 不区分大小写
	commentRegex := regexp.MustCompile(`(?i)COMMENT\s+'([^']*)'`)
	matches = commentRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		field.Comment = matches[1]
	}

	return field
}

// isPrimaryKeyDefinition 判断是否为主键定义
func isPrimaryKeyDefinition(line string) bool {
	line = strings.ToUpper(strings.TrimSpace(line))
	return strings.HasPrefix(line, "PRIMARY KEY")
}

// parsePrimaryKeyDefinition 解析主键定义
func parsePrimaryKeyDefinition(line string) []string {
	var fields []string

	// 提取字段名
	fieldRegex := regexp.MustCompile("`([^`]+)`")
	matches := fieldRegex.FindAllStringSubmatch(line, -1)

	for _, match := range matches {
		if len(match) > 1 {
			fields = append(fields, match[1])
		}
	}

	return fields
}

// isIndexDefinition 判断是否为索引定义
func isIndexDefinition(line string) bool {
	line = strings.ToUpper(strings.TrimSpace(line))
	return strings.HasPrefix(line, "UNIQUE KEY") || strings.HasPrefix(line, "KEY")
}

// parseIndexDefinition 解析索引定义
func parseIndexDefinition(line string) Index {
	index := Index{}

	// 提取索引名
	indexNameRegex := regexp.MustCompile("(?:UNIQUE KEY|KEY)\\s+`([^`]+)`")
	matches := indexNameRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		index.Name = matches[1]
	}

	// 检查是否唯一索引
	if strings.HasPrefix(strings.ToUpper(line), "UNIQUE KEY") {
		index.Unique = true
	}

	// 提取字段名
	fieldRegex := regexp.MustCompile("`([^`]+)`")
	fieldMatches := fieldRegex.FindAllStringSubmatch(line, -1)

	// 跳过第一个匹配（索引名）
	if len(fieldMatches) > 1 {
		for i := 1; i < len(fieldMatches); i++ {
			if len(fieldMatches[i]) > 1 {
				index.Columns = append(index.Columns, fieldMatches[i][1])
			}
		}
	}

	return index
}
