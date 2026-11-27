package schema

// Table 表示数据库表
type Table struct {
	Database    string // 数据库名
	Name        string
	Comment     string
	Fields      []Field
	PrimaryKeys []string
	Indexes     []Index
}

// Field 表示表字段
type Field struct {
	Name          string
	Type          string
	IsPrimaryKey  bool
	AutoIncrement bool
	NotNull       bool
	Default       string
	Comment       string
}

// Index 表示表索引
type Index struct {
	Name    string
	Columns []string
	Unique  bool
}
