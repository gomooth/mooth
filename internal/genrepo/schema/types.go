package schema

// Table 表示数据库表
type Table struct {
	Database    string // 数据库名
	Name        string
	Comment     string
	Fields      []Field
	PrimaryKeys []string
	Indexes     []Index

	// 没有对应 gorm 标签的约束，保留定义原文（去掉行尾逗号），供生成文件时提示
	ForeignKeys []string // 外键：表级定义整行；写在列定义上的为该列定义整行
	Checks      []string // CHECK 约束，形态同 ForeignKeys
}

// Field 表示表字段
type Field struct {
	Name          string
	Type          string
	IsPrimaryKey  bool
	AutoIncrement bool
	NotNull       bool
	Default       string // 默认值在建表语句里的原文（字符串默认值含定界符）
	Comment       string

	OnUpdate  string // ON UPDATE 子句的取值原文（如 CURRENT_TIMESTAMP），没有则为空
	Charset   string // 列级字符集（CHARACTER SET utf8mb4），没有则为空
	Collation string // 列级排序规则（COLLATE utf8mb4_bin），没有则为空
}

// Index 表示表索引
type Index struct {
	Name    string
	Columns []string
	Unique  bool
	// 带长度前缀的列：列名 → 前缀长度（如 content(64) 记为 content: 64），没有则为空
	PrefixLengths map[string]int
}
