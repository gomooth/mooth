package schema

import (
	"strings"
)

// MySQLToGoType 将MySQL类型映射到Go类型
func MySQLToGoType(mysqlType string) string {
	mysqlType = strings.ToUpper(mysqlType)

	// 检查是否为unsigned类型
	isUnsigned := strings.Contains(mysqlType, "UNSIGNED")

	// 提取基础类型（去掉UNSIGNED标记）
	baseType := mysqlType
	if isUnsigned {
		baseType = strings.TrimSpace(strings.Replace(baseType, "UNSIGNED", "", 1))
	}

	// 检查是否为tinyint(1) - 应该映射为bool
	if strings.HasPrefix(baseType, "TINYINT") {
		// 检查是否有括号
		if idx := strings.Index(baseType, "("); idx != -1 {
			// 提取括号内的值
			start := idx + 1
			end := strings.Index(baseType, ")")
			if end != -1 {
				sizeStr := baseType[start:end]
				// 如果括号内是1，则映射为bool
				if sizeStr == "1" {
					return "bool"
				}
			}
		}
		// 其他tinyint映射为int8
		if isUnsigned {
			return "uint8"
		}
		return "int8"
	}

	// 处理带括号的类型（获取基础类型名）
	baseTypeName := baseType
	if idx := strings.Index(baseTypeName, "("); idx != -1 {
		baseTypeName = baseTypeName[:idx]
	}

	switch baseTypeName {
	case "SMALLINT":
		if isUnsigned {
			return "uint16"
		}
		return "int16"
	case "MEDIUMINT":
		if isUnsigned {
			return "uint32"
		}
		return "int32"
	case "INT", "INTEGER":
		if isUnsigned {
			return "uint"
		}
		return "int"
	case "BIGINT":
		if isUnsigned {
			return "uint64"
		}
		return "int64"
	case "FLOAT":
		return "float32"
	case "DOUBLE", "DECIMAL", "NUMERIC":
		return "decimal.Decimal"
	case "CHAR", "VARCHAR", "TINYTEXT", "TEXT", "MEDIUMTEXT", "LONGTEXT", "ENUM", "SET":
		return "string"
	case "DATE", "DATETIME", "TIMESTAMP", "TIME", "YEAR":
		return "time.Time"
	case "BOOLEAN", "BOOL":
		return "bool"
	case "TINYBLOB", "BLOB", "MEDIUMBLOB", "LONGBLOB":
		return "[]byte"
	case "JSON":
		return "datatypes.JSON"
	case "BINARY", "VARBINARY":
		return "[]byte"
	default:
		return "interface{}"
	}
}

// ShouldUsePointer 判断是否应该使用指针类型
func ShouldUsePointer(field Field) bool {
	// 对于可为空的字段，使用指针类型
	if !field.NotNull {
		return true
	}

	// 检查类型
	goType := MySQLToGoType(field.Type)
	switch goType {
	case "time.Time", "decimal.Decimal", "datatypes.JSON":
		// 这些类型本身可以处理NULL值
		return false
	default:
		return false
	}
}

// GetPointerType 获取指针类型
func GetPointerType(goType string) string {
	return "*" + goType
}

// ShouldIncludeInFilter 判断字段是否应该包含在过滤器中
func ShouldIncludeInFilter(field Field) bool {
	// 跳过主键和GORM标准字段
	if field.IsPrimaryKey || isGormStandardField(field.Name) {
		return false
	}

	// 检查类型
	mysqlType := strings.ToUpper(field.Type)
	if strings.Contains(mysqlType, "TEXT") || strings.Contains(mysqlType, "BLOB") {
		return false
	}

	// 检查字段名
	lowerName := strings.ToLower(field.Name)
	if strings.Contains(lowerName, "password") || strings.Contains(lowerName, "token") {
		return false
	}

	return true
}

// isGormStandardField 检查是否为GORM标准字段
func isGormStandardField(fieldName string) bool {
	standardFields := map[string]bool{
		"id":         true,
		"created_at": true,
		"updated_at": true,
		"deleted_at": true,
	}
	return standardFields[strings.ToLower(fieldName)]
}
