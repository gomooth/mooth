package genrepo

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/genrepo/schema"
)

// modelHasSoftDelete 生成的模型固定带软删字段（模型模板写死 DeletedAt，不看
// 建表语句），gorm 标签一律按带软删的表生成。
const modelHasSoftDelete = true

// sizedTypes 括号参数表示列长度的类型（对应 gorm 的 size）。其余类型的括号参数
// 不是长度：DECIMAL(10,2) 是精度与小数位（写进 type，见 columnType），
// INT(11)、TINYINT(2) 是显示宽度，写成 size 会改变 gorm 建表时推导出的列类型。
var sizedTypes = map[string]bool{
	"CHAR":      true,
	"VARCHAR":   true,
	"BINARY":    true,
	"VARBINARY": true,
}

// gormTag 生成字段的 gorm 标签内容（不含外层的 gorm:"…"），依次为列名、长度、
// 类型、非空、索引、注释。
//
// 注释排在最后：gorm 以「段尾反斜杠」转义分号，注释里的分号写成「\;」；注释若
// 不在最后，以反斜杠结尾的注释会把后面一段并进注释。
// 默认值不写入标签：带上 default 标签后，gorm 创建记录时会略过取零值的列、
// 改由数据库填默认值，业务显式写入的零值会被替换。默认值由调用方写在行尾
// 注释与文件头清单里。
func gormTag(field schema.Field, table schema.Table, softDelete bool) string {
	parts := []string{"column:" + field.Name}
	if size, ok := columnSize(field.Type); ok {
		parts = append(parts, "size:"+strconv.Itoa(size))
	}
	if dbType, ok := columnType(field.Type); ok {
		parts = append(parts, "type:"+dbType)
	}
	if field.NotNull {
		parts = append(parts, "not null")
	}
	parts = append(parts, indexTags(field, table, softDelete)...)
	if comment := escapeComment(field.Comment); comment != "" {
		parts = append(parts, "comment:"+comment)
	}
	return strings.Join(parts, ";")
}

// tagLiteral 把 gorm 标签内容写成结构体标签字面量。gorm 读取标签时先按 Go
// 字符串字面量的规则还原值，所以标签文本里的反斜杠与双引号要先转义；还原后的
// 文本含反引号时原始字符串写不了，改用解释型字符串。
func tagLiteral(tag string) string {
	value := `gorm:"` + escapeStructTagText(tag) + `"`
	if strings.ContainsRune(value, '`') {
		return strconv.Quote(value)
	}
	return "`" + value + "`"
}

// escapeStructTagText 结构体标签文本里的转义：值内部的反斜杠与双引号写成 \\ 与
// \"。不转义时 reflect.StructTag.Get 读取失败（go vet 同样报错），整个标签失效。
func escapeStructTagText(tag string) string {
	tag = strings.ReplaceAll(tag, `\`, `\\`)
	return strings.ReplaceAll(tag, `"`, `\"`)
}

// columnSize 取字符与二进制类型的列长度
func columnSize(fieldType string) (int, bool) {
	open := strings.Index(fieldType, "(")
	end := strings.Index(fieldType, ")")
	if open < 0 || end < open || !sizedTypes[strings.ToUpper(strings.TrimSpace(fieldType[:open]))] {
		return 0, false
	}
	size, err := strconv.Atoi(strings.TrimSpace(fieldType[open+1 : end]))
	if err != nil {
		return 0, false
	}
	return size, true
}

// columnType 取写进 type 标签的列类型，目前只有 DECIMAL / NUMERIC（MySQL 里两者
// 是同一种类型）：括号里的精度与小数位按建表语句原文写入。gorm 按结构体字段建表
// 时取不到精度——decimal.Decimal 在 sqlite 下会建成 text。
//
// 其它类型不写 type：INT(11)、TINYINT(2) 的括号是显示宽度；ENUM 的类型写法是
// MySQL 专属；TEXT 没有长度可写，gorm 按 Go 的字符串类型建列，在 MySQL 上建成
// longtext（列带 index 标签时为 varchar(191)）。
func columnType(fieldType string) (string, bool) {
	open := strings.Index(fieldType, "(")
	end := strings.Index(fieldType, ")")
	if open < 0 || end < open {
		return "", false
	}
	name := strings.ToLower(strings.TrimSpace(fieldType[:open]))
	switch name {
	case "decimal", "numeric":
		return name + fieldType[open:end+1], true
	}
	return "", false
}

// escapeComment 注释写进 gorm 标签前去掉首尾空白，分号按 gorm 的写法转义
func escapeComment(comment string) string {
	return strings.ReplaceAll(strings.TrimSpace(comment), ";", `\;`)
}

// indexTags 返回 field 上的索引标签段，按建表语句里的索引顺序：
//   - 单列索引写 index / uniqueIndex，不写名字，索引名由 gorm 自动生成；
//   - 组合索引的各列写同名分组标签 index:<组名> / uniqueIndex:<组名>，组名由
//     表名与各列列名派生，不沿用建表语句里的索引名；列顺序与字段声明顺序不一致
//     时带 priority，保持建表语句里的列顺序。
//   - 列带长度前缀（如 content(64)）时写分组标签并带 length:N：整列索引与建表
//     语句不等价，MySQL 对 TEXT 列不能建整列索引。
//
// softDelete 为真（模型带软删字段）时唯一索引降为普通索引：软删的行仍留在表里
// 占用唯一键。落在模型固定输出的列上的索引标签无处可写，由 indexNotes 提示。
func indexTags(field schema.Field, table schema.Table, softDelete bool) []string {
	var tags []string
	for _, index := range table.Indexes {
		columns := indexedColumns(index, table)
		position := indexOfString(columns, field.Name)
		if position == -1 {
			continue
		}

		kind := "index"
		if index.Unique && !softDelete {
			kind = "uniqueIndex"
		}
		length := index.PrefixLengths[field.Name]
		if len(index.Columns) == 1 && length == 0 {
			tags = append(tags, kind)
			continue
		}

		tag := kind + ":" + indexGroupName(table.Name, index.Columns)
		if length > 0 {
			tag += ",length:" + strconv.Itoa(length)
		}
		if len(columns) > 1 && !inDeclarationOrder(columns, table) {
			tag += ",priority:" + strconv.Itoa(position+1)
		}
		tags = append(tags, tag)
	}
	return tags
}

// indexNotes 索引相关的文件头提示：被降级的唯一索引（附原因），以及有列没能
// 生成索引标签的索引。
func indexNotes(table schema.Table) []string {
	var notes []string
	for _, index := range table.Indexes {
		allColumns := strings.Join(index.Columns, ", ")

		if index.Unique && modelHasSoftDelete {
			notes = append(notes, fmt.Sprintf("  - 唯一索引（%s）已生成为普通索引：模型带软删字段，软删的行仍留在表里占用唯一键，保留唯一索引会让这些行用过的取值无法再写入", allColumns))
		}

		if rendered := indexedColumns(index, table); len(rendered) < len(index.Columns) {
			var missing []string
			for _, column := range index.Columns {
				if indexOfString(rendered, column) == -1 {
					missing = append(missing, column)
				}
			}
			tag := "index"
			if len(index.Columns) > 1 {
				tag = "index:" + indexGroupName(table.Name, index.Columns)
			}
			notes = append(notes, fmt.Sprintf("  - 索引（%s）的 %s 是模型固定输出的列或建表语句里不存在的列，这些列上未生成索引标签；需要该索引时请给它们补上标签 %s",
				allColumns, strings.Join(missing, ", "), tag))
		}
	}
	return notes
}

// todoNotes 生成模型文件头的提示：gorm 标签表达不了的约束与列属性（外键、CHECK、
// 字符集与排序规则、ON UPDATE、AUTO_INCREMENT）、被降级的唯一索引、有列没能生成
// 标签的索引，以及未写入标签的默认值清单。每项为一行文本。
func todoNotes(table schema.Table, fields []FieldData) []string {
	notes := indexNotes(table)

	for _, foreignKey := range table.ForeignKeys {
		notes = append(notes, "  - 外键未写入模型标签，模型只保存关联列、不建外键："+foreignKey)
	}
	for _, check := range table.Checks {
		notes = append(notes, "  - CHECK 约束未写入模型标签："+check)
	}
	for _, field := range fields {
		notes = append(notes, columnAttributeNotes(field)...)
	}

	var defaults []FieldData
	for _, field := range fields {
		if field.HasDefaultValue {
			defaults = append(defaults, field)
		}
	}
	if len(defaults) > 0 {
		notes = append(notes, "  - 本表有以下默认值，未写入标签：带上 default 标签后，gorm 创建记录时会略过取零值的列、改由数据库填默认值，业务显式写入的零值会被替换。是否添加 default 标签请按字段自行决定：")
		for _, field := range defaults {
			notes = append(notes, fmt.Sprintf("      %s 默认值 %s", field.ColumnName, field.DefaultValue))
		}
	}
	return notes
}

// columnAttributeNotes 列上没有 gorm 标签可写的属性，逐项提示
func columnAttributeNotes(field FieldData) []string {
	var notes []string
	if strings.HasSuffix(field.Comment, "\\") {
		notes = append(notes, fmt.Sprintf("  - 列 %s 的注释以反斜杠结尾：gorm 生成建表语句时不转义反斜杠，注释会被 MySQL 当成转义序列，建表会失败或注释错乱；请去掉注释末尾的反斜杠后再生成，或手工调整模型的 comment 标签", field.ColumnName))
	}
	if field.Charset != "" || field.Collation != "" {
		var parts []string
		if field.Charset != "" {
			parts = append(parts, "CHARACTER SET "+field.Charset)
		}
		if field.Collation != "" {
			parts = append(parts, "COLLATE "+field.Collation)
		}
		notes = append(notes, fmt.Sprintf("  - 列 %s 的字符集与排序规则（%s）未写入模型标签：gorm 标签表达不了",
			field.ColumnName, strings.Join(parts, " ")))
	}
	if field.OnUpdate != "" {
		notes = append(notes, fmt.Sprintf("  - 列 %s 带 ON UPDATE %s，未写入模型标签：gorm 标签没有对应的建表写法，需要时可用 autoUpdateTime 标签让 gorm 在更新记录时赋值",
			field.ColumnName, field.OnUpdate))
	}
	if field.AutoIncrement {
		notes = append(notes, fmt.Sprintf("  - 列 %s 带 AUTO_INCREMENT，未写入模型标签：模型的主键固定为 id，一张表只能有一个自增列且它必须是键",
			field.ColumnName))
	}
	return notes
}

// indexedColumns 索引里会生成模型字段的列（保持索引内的列顺序）。模型固定
// 输出的列不来自建表语句的列定义，索引标签无处可写；建表语句里不存在的列同理。
func indexedColumns(index schema.Index, table schema.Table) []string {
	declared := make(map[string]bool, len(table.Fields))
	for _, field := range table.Fields {
		declared[field.Name] = true
	}

	var columns []string
	for _, column := range index.Columns {
		if declared[column] && !isFixedModelColumn(column) {
			columns = append(columns, column)
		}
	}
	return columns
}

// inDeclarationOrder 组合索引的各列是否按建表语句里的字段声明顺序排列
func inDeclarationOrder(columns []string, table schema.Table) bool {
	position := make(map[string]int, len(table.Fields))
	for i, field := range table.Fields {
		position[field.Name] = i
	}
	for i := 1; i < len(columns); i++ {
		if position[columns[i]] <= position[columns[i-1]] {
			return false
		}
	}
	return true
}

// maxMySQLIdentifierLength MySQL 标识符（索引名等）的长度上限。
const maxMySQLIdentifierLength = 64

// indexGroupName 组合索引的分组名：idx_<表名>_<各列列名>。超过 MySQL 标识符
// 64 字符上限时截断并追加原名的 FNV-1a 哈希后缀（8 位十六进制）：只截断会
// 把不同列组合挤成同名，哈希后缀可区分且可复现。
func indexGroupName(tableName string, columns []string) string {
	name := "idx_" + tableName + "_" + strings.Join(columns, "_")
	if len(name) <= maxMySQLIdentifierLength {
		return name
	}
	sum := fnv.New64a()
	_, _ = sum.Write([]byte(name))
	suffix := fmt.Sprintf("_%08x", sum.Sum64())
	return name[:maxMySQLIdentifierLength-len(suffix)] + suffix
}

// hasDefaultValue 是否有需要提示的默认值（显式的 DEFAULT NULL 等于没有默认值）
func hasDefaultValue(value string) bool {
	return value != "" && !strings.EqualFold(strings.TrimSpace(value), "NULL")
}

// indexOfString 返回 item 在 slice 里的下标（不存在时为 -1）
func indexOfString(slice []string, item string) int {
	for i, s := range slice {
		if s == item {
			return i
		}
	}
	return -1
}
