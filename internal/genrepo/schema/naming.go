package schema

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// commonAbbreviations 常见缩写词列表（不区分大小写）
var commonAbbreviations = map[string]bool{
	"id":    true,
	"ids":   true,
	"url":   true,
	"urls":  true,
	"api":   true,
	"apis":  true,
	"http":  true,
	"https": true,
	"json":  true,
	"xml":   true,
	"html":  true,
	"css":   true,
	"js":    true,
	"sql":   true,
	"db":    true,
	"ip":    true,
	"mac":   true,
	"uuid":  true,
	"guid":  true,
	"ssl":   true,
	"tls":   true,
	"pdf":   true,
	"csv":   true,
	"txt":   true,
}

// TableNameToStructName 将表名转换为结构体名
func TableNameToStructName(tableName string) string {
	// 移除前缀和后缀
	name := tableName
	if strings.HasPrefix(name, "t_") {
		name = name[2:]
	}
	if strings.HasSuffix(name, "_t") {
		name = name[:len(name)-2]
	}

	// 转换为单数形式，然后转换为帕斯卡命名法
	singularName := TableNameToSingular(name)
	return ToPascalCase(singularName)
}

// ColumnNameToFieldName 将列名转换为字段名（兼容现有代码，默认使用大写缩写格式）
func ColumnNameToFieldName(columnName string) string {
	return ColumnNameToFieldNameWithStyle(columnName, "upper-abbr")
}

// ColumnNameToFieldNameWithStyle 将列名转换为字段名，支持不同的命名风格
func ColumnNameToFieldNameWithStyle(columnName, style string) string {
	// 跳过GORM标准字段
	if isGormStandardField(columnName) {
		return columnName
	}

	// 根据风格转换
	switch style {
	case "upper-abbr":
		return ToPascalCaseWithUpperAbbr(columnName)
	case "lower-abbr":
		return ToPascalCase(columnName) // 使用现有的函数
	default:
		return ToPascalCaseWithUpperAbbr(columnName) // 默认使用大写缩写
	}
}

// ToPascalCaseWithUpperAbbr 转换为帕斯卡命名法，缩写保持全大写
func ToPascalCaseWithUpperAbbr(s string) string {
	if s == "" {
		return s
	}

	// 分割单词
	words := splitWords(s)

	// 处理每个单词
	for i, word := range words {
		if len(word) > 0 {
			// 检查是否为缩写词
			if commonAbbreviations[strings.ToLower(word)] {
				// 缩写词保持全大写
				words[i] = strings.ToUpper(word)
			} else {
				// 普通单词首字母大写，其余小写
				words[i] = strings.ToUpper(word[:1]) + strings.ToLower(word[1:])
			}
		}
	}

	return strings.Join(words, "")
}

// ToPascalCase 转换为帕斯卡命名法
func ToPascalCase(s string) string {
	if s == "" {
		return s
	}

	// 分割单词
	words := splitWords(s)

	// 每个单词首字母大写（rune 安全：byte 切片会切碎多字节字符）
	for i, word := range words {
		if r, size := utf8.DecodeRuneInString(word); size > 0 {
			words[i] = string(unicode.ToUpper(r)) + strings.ToLower(word[size:])
		}
	}

	return strings.Join(words, "")
}

// splitWords 分割单词
func splitWords(s string) []string {
	var words []string
	var currentWord strings.Builder

	for i, r := range s {
		if r == '_' || r == '-' {
			if currentWord.Len() > 0 {
				words = append(words, currentWord.String())
				currentWord.Reset()
			}
		} else if i > 0 && isUpper(r) && !isUpper(rune(s[i-1])) {
			// 驼峰分割点
			if currentWord.Len() > 0 {
				words = append(words, currentWord.String())
				currentWord.Reset()
			}
			currentWord.WriteRune(r)
		} else {
			currentWord.WriteRune(r)
		}
	}

	if currentWord.Len() > 0 {
		words = append(words, currentWord.String())
	}

	return words
}

// isUpper 判断是否为大写字母
func isUpper(r rune) bool {
	return r >= 'A' && r <= 'Z'
}

// TableNameToSingular 将表名转换为单数形式
func TableNameToSingular(tableName string) string {
	lowerName := strings.ToLower(tableName)

	// 首先检查是否是不规则单复数同形单词
	irregularSingulars := map[string]string{
		"news":    "news",
		"series":  "series",
		"species": "species",
		"means":   "means",
		"fish":    "fish",
		"sheep":   "sheep",
		"deer":    "deer",
	}
	if singular, ok := irregularSingulars[lowerName]; ok {
		return singular
	}

	// 常见的复数转单数规则
	if strings.HasSuffix(lowerName, "ies") {
		// 如: categories -> category
		return tableName[:len(tableName)-3] + "y"
	} else if strings.HasSuffix(lowerName, "es") {
		// 剥 es 后词尾为 s/x/z/ch/sh 才是真 es 复数（boxes->box、dishes->dish）；
		// 其余按加 s 复数剥 s（notes->note、prices->price，勿得 not/pric）
		stem := lowerName[:len(lowerName)-2]
		for _, tail := range []string{"s", "x", "z", "ch", "sh"} {
			if strings.HasSuffix(stem, tail) {
				return tableName[:len(tableName)-2]
			}
		}
		return tableName[:len(tableName)-1]
	} else if strings.HasSuffix(lowerName, "s") {
		// 如: users -> user
		return tableName[:len(tableName)-1]
	}

	// 如果不是复数形式，直接返回原表名
	return tableName
}
