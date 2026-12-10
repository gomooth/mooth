package schema

import (
	"regexp"
	"strconv"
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

// splitSQLStatements 分割SQL语句：只在引号与注释之外按分号切分。字符串字面量
// （单引号、双引号、反引号）里的分号属于内容——列注释、默认值里常有分号，按它
// 切断建表语句会丢掉后半段的主键、索引与约束。
func splitSQLStatements(sql string) []string {
	var raw []string
	start := 0
	for i := 0; i < len(sql); {
		switch c := sql[i]; {
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(sql, i, c)
		case c == '#', isLineCommentStart(sql, i):
			i = skipLine(sql, i)
		case strings.HasPrefix(sql[i:], "/*"):
			i = skipBlockComment(sql, i)
		case c == ';':
			raw = append(raw, sql[start:i])
			start = i + 1
			i++
		default:
			i++
		}
	}
	raw = append(raw, sql[start:])

	// 只保留含非注释内容的语句
	var statements []string
	for _, stmt := range raw {
		stmt = strings.TrimSpace(stmt)
		if stmt != "" && hasNonCommentLine(stmt) {
			statements = append(statements, stmt)
		}
	}
	return statements
}

// hasNonCommentLine 语句里是否有不以 -- 开头的非空行
func hasNonCommentLine(stmt string) bool {
	for _, line := range strings.Split(stmt, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "--") {
			return true
		}
	}
	return false
}

// skipQuoted i 指向开引号，返回闭引号之后的下标。引号里连续两个相同引号表示
// 一个引号，单引号与双引号里反斜杠转义下一个字符。
func skipQuoted(sql string, i int, quote byte) int {
	for i++; i < len(sql); i++ {
		switch {
		case sql[i] == '\\' && quote != '`':
			i++
		case sql[i] == quote:
			if i+1 < len(sql) && sql[i+1] == quote {
				i++
				continue
			}
			return i + 1
		}
	}
	return i
}

// isLineCommentStart 「--」后跟空白或位于末尾才是行注释（MySQL 的写法约定）
func isLineCommentStart(sql string, i int) bool {
	if !strings.HasPrefix(sql[i:], "--") {
		return false
	}
	return i+2 == len(sql) || sql[i+2] == ' ' || sql[i+2] == '\t' || sql[i+2] == '\n' || sql[i+2] == '\r'
}

// skipLine 返回本行末尾换行符之后的下标
func skipLine(sql string, i int) int {
	if end := strings.IndexByte(sql[i:], '\n'); end >= 0 {
		return i + end + 1
	}
	return len(sql)
}

// skipBlockComment i 指向「/*」，返回「*/」之后的下标（未闭合时到末尾）
func skipBlockComment(sql string, i int) int {
	if end := strings.Index(sql[i+2:], "*/"); end >= 0 {
		return i + 2 + end + 2
	}
	return len(sql)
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

			// 写在列定义上的外键与 CHECK 约束没有对应的 gorm 标签，保留原文
			definition := stripCommentLiteral(line)
			if referencesKeyword.MatchString(definition) {
				table.ForeignKeys = append(table.ForeignKeys, trimDefinition(line))
			}
			if checkKeyword.MatchString(definition) {
				table.Checks = append(table.Checks, trimDefinition(line))
			}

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
		} else if isForeignKeyDefinition(line) {
			table.ForeignKeys = append(table.ForeignKeys, trimDefinition(line))
		} else if isCheckDefinition(line) {
			table.Checks = append(table.Checks, trimDefinition(line))
		}
	}
}

// 表级定义行的开头形态。约束名可以带反引号或双引号（ANSI_QUOTES 模式）。
var (
	// KEY / INDEX / UNIQUE（含 UNIQUE KEY、UNIQUE INDEX、无名的 UNIQUE (…)）
	indexLine = regexp.MustCompile(`(?i)^(?:KEY|INDEX|UNIQUE)\b`)
	// 表级定义的任意一种：索引（KEY / INDEX / UNIQUE [KEY|INDEX]）、全文索引
	// （FULLTEXT KEY——MySQL 专属，gorm 标签表达不了，整行不进列也不进索引），
	// 或带可选约束名的 PRIMARY KEY / FOREIGN KEY / CHECK / UNIQUE。关键字后是
	// 词边界——列名以这些关键字开头（如 unique_code、checked_at、key_name）的
	// 列定义不是表级定义。
	tableLevelLine = regexp.MustCompile("(?i)^(?:CONSTRAINT\\s+(?:`[^`]+`|\"[^\"]+\"|\\w+)\\s+)?(?:PRIMARY\\s+KEY|UNIQUE(?:\\s+(?:KEY|INDEX))?|FOREIGN\\s+KEY|CHECK|FULLTEXT\\s+KEY|KEY|INDEX)\\b")
	// CONSTRAINT <约束名> UNIQUE …
	uniqueConstraintLine = regexp.MustCompile("(?i)^CONSTRAINT\\s+(?:`[^`]+`|\"[^\"]+\"|\\w+)\\s+UNIQUE\\b")
	// FOREIGN KEY … 或 CONSTRAINT <约束名> FOREIGN KEY …
	foreignKeyLine = regexp.MustCompile("(?i)^(?:FOREIGN\\s+KEY\\b|CONSTRAINT\\s+(?:`[^`]+`|\"[^\"]+\"|\\w+)\\s+FOREIGN\\s+KEY\\b)")
	// CHECK (…) 或 CONSTRAINT <约束名> CHECK …
	checkLine = regexp.MustCompile("(?i)^(?:CHECK\\b|CONSTRAINT\\s+(?:`[^`]+`|\"[^\"]+\"|\\w+)\\s+CHECK\\b)")
	// 列定义行里的 CHECK (…)
	checkKeyword = regexp.MustCompile(`(?i)\bCHECK\s*\(`)
	// 列定义行里的 REFERENCES <表名>
	referencesKeyword = regexp.MustCompile(`(?i)\bREFERENCES\b`)
	// 列定义里的注释 '…'（判断约束前先去掉，避免注释文本被当成定义）
	commentLiteral = regexp.MustCompile(`(?i)\bCOMMENT\s+'(?:[^']|'')*'`)
)

// isForeignKeyDefinition 判断是否为表级外键定义
func isForeignKeyDefinition(line string) bool {
	return foreignKeyLine.MatchString(strings.TrimSpace(line))
}

// isCheckDefinition 判断是否为表级 CHECK 约束定义
func isCheckDefinition(line string) bool {
	return checkLine.MatchString(strings.TrimSpace(line))
}

// stripCommentLiteral 去掉列定义里的注释文本
func stripCommentLiteral(line string) string {
	return commentLiteral.ReplaceAllString(line, "")
}

// stringLiteral SQL 里的单引号字符串字面量（内部连续两个单引号表示一个引号）
var stringLiteral = regexp.MustCompile(`'(?:[^']|'')*'`)

// stripStringLiterals 清空行里字符串字面量的内容（留下一对空引号）：默认值、注释
// 里的文字不能被当成列属性。
func stripStringLiterals(line string) string {
	return stringLiteral.ReplaceAllString(line, "''")
}

// stripComments 去掉行里的注释：-- 与 # 到行尾，以及 /* */；引号里的内容不算注释
func stripComments(line string) string {
	var kept strings.Builder
	for i := 0; i < len(line); {
		switch c := line[i]; {
		case c == '\'' || c == '"' || c == '`':
			end := skipQuoted(line, i, c)
			kept.WriteString(line[i:end])
			i = end
		case c == '#', isLineCommentStart(line, i):
			return kept.String()
		case strings.HasPrefix(line[i:], "/*"):
			i = skipBlockComment(line, i)
		default:
			kept.WriteByte(c)
			i++
		}
	}
	return kept.String()
}

// trimDefinition 去掉定义行首尾的空白与行尾的逗号
func trimDefinition(line string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ","))
}

// isFieldDefinition 判断是否为字段定义
func isFieldDefinition(line string) bool {
	// 判断是否为字段定义
	// 字段定义通常以字段名开头，后面跟着数据类型
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "--") {
		return false
	}

	// 表级定义（索引、主键、外键、CHECK）与建表语句收尾的括号不是列定义
	upperLine := strings.ToUpper(line)
	if tableLevelLine.MatchString(line) || strings.HasPrefix(upperLine, ")") {
		return false
	}

	// 检查是否包含常见的数据类型
	dataTypes := []string{"INT", "VARCHAR", "CHAR", "TEXT", "DECIMAL", "NUMERIC", "FLOAT", "DOUBLE", "DATETIME", "TIMESTAMP", "DATE", "TIME", "YEAR", "BLOB", "JSON", "BOOLEAN", "TINYINT", "SMALLINT", "MEDIUMINT", "BIGINT", "ENUM", "SET"}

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
		field.Type = normalizeFieldType(matches[1])
	}

	// 主键 / 自增 / 非空在去掉注释与字符串字面量后的代码行上判定（词边界匹配）：
	// 列注释或默认值里出现同样文字（如 COMMENT '主键 PRIMARY KEY 说明'）不得置位
	attrs := strings.ToUpper(stripStringLiterals(stripComments(line)))
	field.IsPrimaryKey = pkAttrRe.MatchString(attrs)
	field.AutoIncrement = autoIncrementAttrRe.MatchString(attrs)
	field.NotNull = notNullAttrRe.MatchString(attrs)

	// 提取默认值，保留原文：字符串默认值的定界符用来区分「默认值为空字符串」
	// 与「没有默认值」；字符串里连续两个单引号表示一个引号
	defaultRegex := regexp.MustCompile(`DEFAULT\s+('(?:[^']|'')*'|[^,\s]+)`)
	matches = defaultRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		field.Default = matches[1]
	}

	// 提取注释 - 不区分大小写
	commentRegex := regexp.MustCompile(`(?i)COMMENT\s+'((?:[^']|'')*)'`)
	matches = commentRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		field.Comment = strings.ReplaceAll(matches[1], "''", "'")
	}

	// ON UPDATE 子句、字符集与排序规则没有对应的 gorm 标签，保留原文供生成文件时提示
	definition := stripStringLiterals(line)
	if matches := onUpdateRegex.FindStringSubmatch(definition); matches != nil {
		field.OnUpdate = matches[1]
	}
	if matches := charsetRegex.FindStringSubmatch(definition); matches != nil {
		field.Charset = matches[1]
	}
	if matches := collateRegex.FindStringSubmatch(definition); matches != nil {
		field.Collation = matches[1]
	}

	return field
}

// 列定义里没有 gorm 标签可写的属性：ON UPDATE 子句的取值（可带括号参数，如
// CURRENT_TIMESTAMP(3)）、CHARACTER SET / CHARSET、COLLATE。字符集与排序规则
// 的关键字后要求空白或等号：列名以 charset_ / collate_ 开头时（如 charset_type）
// 不算字符集属性。
var (
	onUpdateRegex = regexp.MustCompile(`(?i)\bON\s+UPDATE\s+(\w+(?:\([^)]*\))?)`)
	charsetRegex  = regexp.MustCompile(`(?i)\b(?:CHARACTER\s+SET|CHARSET)(?:\s*=\s*|\s+)(\w+)`)
	collateRegex  = regexp.MustCompile(`(?i)\bCOLLATE(?:\s*=\s*|\s+)(\w+)`)
)

// 列属性词（主键 / 自增 / 非空）的词边界形态：判定只在去掉注释与字符串字面量
// 后的代码行上做，词边界防的是同名粘连（identifier 里不含空白，Contains 足够，
// 词边界是防御性收紧）。
var (
	pkAttrRe            = regexp.MustCompile(`\bPRIMARY\s+KEY\b`)
	autoIncrementAttrRe = regexp.MustCompile(`\bAUTO_INCREMENT\b`)
	notNullAttrRe       = regexp.MustCompile(`\bNOT\s+NULL\b`)
)

// normalizeFieldType 字段类型统一成大写；ENUM / SET 括号里是字符串字面量，
// 保持建表语句里的原文（'app' 不能变成 'APP'）。
func normalizeFieldType(raw string) string {
	if open := strings.Index(raw, "("); open >= 0 {
		switch strings.ToUpper(raw[:open]) {
		case "ENUM", "SET":
			return strings.ToUpper(raw[:open]) + raw[open:]
		}
	}
	return strings.ToUpper(raw)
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
	line = strings.TrimSpace(line)
	return indexLine.MatchString(line) || uniqueConstraintLine.MatchString(line)
}

// uniqueIndexLine 唯一索引的定义行：UNIQUE KEY / UNIQUE INDEX / 无名的
// UNIQUE (…)，或 CONSTRAINT <约束名> UNIQUE …（约束名可带反引号或双引号）
var uniqueIndexLine = regexp.MustCompile("(?i)^(?:UNIQUE\\b|CONSTRAINT\\s+(?:`[^`]+`|\"[^\"]+\"|\\w+)\\s+UNIQUE\\b)")

// quotedName 一对反引号包裹的名字
var quotedName = regexp.MustCompile("`([^`]+)`")

// parseIndexDefinition 解析索引定义：索引名与括号里的列。长度前缀、排序方向不
// 属于列名，长度前缀记在 PrefixLengths；行尾注释不属于定义，先去掉再找括号。
func parseIndexDefinition(line string) Index {
	line = strings.TrimSpace(line)
	index := Index{Unique: uniqueIndexLine.MatchString(line)}
	definition := stripComments(line)

	// 索引名：括号之前的第一个反引号包裹的名字（无名索引为空）
	head := definition
	if open := strings.Index(definition, "("); open >= 0 {
		head = definition[:open]
	}
	if matches := quotedName.FindStringSubmatch(head); matches != nil {
		index.Name = matches[1]
	}

	// 提取列名与长度前缀
	start := strings.Index(definition, "(")
	end := strings.LastIndex(definition, ")")
	if start == -1 || end < start {
		return index
	}
	for _, column := range strings.Split(definition[start+1:end], ",") {
		name, length := indexColumn(column)
		if name == "" {
			continue
		}
		index.Columns = append(index.Columns, name)
		if length > 0 {
			if index.PrefixLengths == nil {
				index.PrefixLengths = make(map[string]int)
			}
			index.PrefixLengths[name] = length
		}
	}

	return index
}

// indexColumnLength 索引列定义里的长度前缀：列名之后紧跟 (N)，如 content(64)
var indexColumnLength = regexp.MustCompile(`^[^(]*\(\s*(\d+)\s*\)`)

// indexColumn 索引里一列的定义：列名（去掉反引号）与长度前缀（没有则为 0）
func indexColumn(column string) (name string, length int) {
	column = strings.TrimSpace(column)
	if i := strings.IndexAny(column, "( "); i >= 0 {
		if matches := indexColumnLength.FindStringSubmatch(column); matches != nil {
			length, _ = strconv.Atoi(matches[1])
		}
		column = column[:i]
	}
	return strings.Trim(column, "`"), length
}
