package schema

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseFieldTypeKeepsEnumLiteralCase 字段类型名统一成大写，但 ENUM 的
// 枚举值是字符串字面量，必须保持建表语句里的原文（'app' 不能变成 'APP'）。
func TestParseFieldTypeKeepsEnumLiteralCase(t *testing.T) {
	sql := "CREATE TABLE `menus` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `type` enum('app','h5') NOT NULL DEFAULT 'app' COMMENT '菜单类型',\n" +
		"  `name` varchar(64) NOT NULL DEFAULT '' COMMENT '名称',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='菜单表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	if len(tables) != 1 {
		t.Fatalf("应解析出 1 张表，实际 %d", len(tables))
	}

	want := map[string]string{
		"type": "ENUM('app','h5')",
		"name": "VARCHAR(64)",
	}
	for _, field := range tables[0].Fields {
		w, ok := want[field.Name]
		if !ok {
			continue
		}
		if field.Type != w {
			t.Errorf("列 %s 的类型应为 %s，实际 %s", field.Name, w, field.Type)
		}
	}
}

// TestParseIndexDefinitionForms 索引定义的几种书写形式都要认得：mysqldump 的
// KEY / UNIQUE KEY，以及 INDEX / UNIQUE INDEX / CONSTRAINT … UNIQUE。组合索引的
// 长度前缀不属于列名，单独记在 PrefixLengths 里；行尾注释里的括号不属于列清单。
func TestParseIndexDefinitionForms(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		unique  bool
		columns []string
		lengths map[string]int // 带长度前缀的列：列名 → 前缀长度
	}{
		{"KEY", "KEY `idx_a` (`a`)", false, []string{"a"}, nil},
		{"UNIQUE KEY", "UNIQUE KEY `uk_a` (`a`)", true, []string{"a"}, nil},
		{"INDEX", "INDEX `idx_a` (`a`)", false, []string{"a"}, nil},
		{"UNIQUE INDEX", "UNIQUE INDEX `uk_a` (`a`)", true, []string{"a"}, nil},
		{"无名的 KEY", "KEY (`a`)", false, []string{"a"}, nil},
		{"无名的 UNIQUE", "UNIQUE (`a`)", true, []string{"a"}, nil},
		{"CONSTRAINT 唯一约束", "CONSTRAINT `uk_ab` UNIQUE (`a`, `b`)", true, []string{"a", "b"}, nil},
		{"单列索引带长度前缀", "KEY `idx_content` (`content`(64))", false, []string{"content"}, map[string]int{"content": 64}},
		{"组合索引带长度前缀", "KEY `idx_ab` (`a`(10), `b`)", false, []string{"a", "b"}, map[string]int{"a": 10}},
		{"长度前缀与排序方向", "KEY `idx_a` (`a`(10) DESC)", false, []string{"a"}, map[string]int{"a": 10}},
		{"行尾逗号与 DESC", "UNIQUE KEY `uk_ab` (`a`, `b` DESC),", true, []string{"a", "b"}, nil},
		{"行尾注释含右括号", "KEY `idx_a` (`a`) -- note (x)", false, []string{"a"}, nil},
		{"行尾块注释含右括号", "KEY `idx_a` (`a`), /* note (x) */", false, []string{"a"}, nil},
		{"行尾 # 注释含右括号", "KEY `idx_a` (`a`) # note (x)", false, []string{"a"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !isIndexDefinition(c.line) {
				t.Fatalf("应识别为索引定义: %s", c.line)
			}
			index := parseIndexDefinition(c.line)
			if index.Unique != c.unique {
				t.Errorf("Unique 应为 %v，实际 %v", c.unique, index.Unique)
			}
			if !reflect.DeepEqual(index.Columns, c.columns) {
				t.Errorf("列应为 %v，实际 %v", c.columns, index.Columns)
			}
			if !reflect.DeepEqual(index.PrefixLengths, c.lengths) {
				t.Errorf("长度前缀应为 %v，实际 %v", c.lengths, index.PrefixLengths)
			}
		})
	}
}

// TestIndexDefinitionExcludesColumnLines 列定义行不得被当成索引：列名以
// key / index / unique / constraint 开头时只看行首关键字会误判。
func TestIndexDefinitionExcludesColumnLines(t *testing.T) {
	for _, line := range []string{
		"`key_flag` varchar(8) NOT NULL DEFAULT '' COMMENT '开关'",
		"`index_no` int NOT NULL DEFAULT 0",
		"`unique_no` int NOT NULL DEFAULT 0",
		"key_name varchar(32) NOT NULL DEFAULT ''",
		"unique_code varchar(32) NOT NULL DEFAULT ''",
		"checked_at datetime NOT NULL",
		"CONSTRAINT `fk_wallet_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`)",
		"CHECK (`amount` >= 0)",
	} {
		if isIndexDefinition(line) {
			t.Errorf("不应识别为索引定义: %s", line)
		}
	}
}

// TestParseTableCollectsForeignKeysAndChecks 外键与 CHECK 约束没有对应的
// gorm 标签，解析结果里要保留定义原文（表级定义与写在列定义上的两种形式），
// 供生成文件时提示；同时这些行不能被误当成字段。
func TestParseTableCollectsForeignKeysAndChecks(t *testing.T) {
	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `user_id` bigint unsigned NOT NULL COMMENT '所属用户',\n" +
		"  `amount` decimal(10,2) NOT NULL DEFAULT 0 COMMENT '金额',\n" +
		"  `owner_id` bigint unsigned NOT NULL REFERENCES `users` (`id`),\n" +
		"  `price` decimal(10,2) NOT NULL COMMENT '单价' CHECK (`price` >= 0),\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  CONSTRAINT `fk_wallet_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE,\n" +
		"  CHECK (`amount` >= 0),\n" +
		"  UNIQUE KEY `uk_owner` (`owner_id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	table := tables[0]

	wantColumns := []string{"id", "user_id", "amount", "owner_id", "price"}
	gotColumns := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		gotColumns = append(gotColumns, field.Name)
	}
	if !reflect.DeepEqual(gotColumns, wantColumns) {
		t.Errorf("字段应为 %v，实际 %v", wantColumns, gotColumns)
	}
	// 列定义上的外键 / CHECK 不影响列自身的属性
	price := table.Fields[4]
	if !price.NotNull || price.Comment != "单价" {
		t.Errorf("带 CHECK 的列应正常解析出非空与注释，实际 %+v", price)
	}
	if len(table.Indexes) != 1 || !table.Indexes[0].Unique || !reflect.DeepEqual(table.Indexes[0].Columns, []string{"owner_id"}) {
		t.Errorf("唯一索引 uk_owner 应被解析，实际 %+v", table.Indexes)
	}

	wantForeignKeys := []string{
		"`owner_id` bigint unsigned NOT NULL REFERENCES `users` (`id`)",
		"CONSTRAINT `fk_wallet_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE",
	}
	if !reflect.DeepEqual(table.ForeignKeys, wantForeignKeys) {
		t.Errorf("外键定义原文应为 %v，实际 %v", wantForeignKeys, table.ForeignKeys)
	}
	wantChecks := []string{
		"`price` decimal(10,2) NOT NULL COMMENT '单价' CHECK (`price` >= 0)",
		"CHECK (`amount` >= 0)",
	}
	if !reflect.DeepEqual(table.Checks, wantChecks) {
		t.Errorf("CHECK 定义原文应为 %v，实际 %v", wantChecks, table.Checks)
	}
}

// TestParseTableKeepsKeywordPrefixedColumns 列名不带反引号、又以表级定义的关键字
// 开头时（如 unique_code、checked_at、key_name），列定义不能被当成表级定义丢掉；
// 真正的表级定义照旧排除，由各自的分支解析。
func TestParseTableKeepsKeywordPrefixedColumns(t *testing.T) {
	for _, line := range []string{
		"unique_code varchar(32) NOT NULL DEFAULT '' COMMENT '唯一编码'",
		"`unique_code` varchar(32) NOT NULL",
		"checked_at datetime NOT NULL COMMENT '核对时间'",
		"key_name varchar(32) NOT NULL",
		"index_no int NOT NULL",
		"constraint_id bigint NOT NULL",
	} {
		if !isFieldDefinition(line) {
			t.Errorf("应识别为列定义: %s", line)
		}
	}
	for _, line := range []string{
		"PRIMARY KEY (`id`)",
		"PRIMARY KEY (`id`, `code`)",
		"CONSTRAINT `pk_wallet` PRIMARY KEY (`id`)",
		"UNIQUE KEY `uk_code` (`code`)",
		"UNIQUE INDEX `uk_code` (`code`)",
		"UNIQUE (`code`)",
		"CONSTRAINT `uk_code` UNIQUE (`code`)",
		"KEY `idx_user` (`user_id`)",
		"INDEX idx_user (user_id)",
		"KEY (`user_id`)",
		"FOREIGN KEY (`user_id`) REFERENCES `users` (`id`)",
		"CONSTRAINT `fk_wallet_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`)",
		"CHECK (`amount` >= 0)",
		"CONSTRAINT `chk_amount` CHECK (`amount` >= 0)",
	} {
		if isFieldDefinition(line) {
			t.Errorf("表级定义不应识别为列定义: %s", line)
		}
	}

	sql := "CREATE TABLE wallets (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  unique_code varchar(32) NOT NULL DEFAULT '' COMMENT '唯一编码',\n" +
		"  checked_at datetime NOT NULL COMMENT '核对时间',\n" +
		"  key_name varchar(32) NOT NULL,\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  UNIQUE KEY uk_unique_code (`unique_code`),\n" +
		"  KEY idx_key_name (`key_name`),\n" +
		"  CHECK (`key_name` <> ''),\n" +
		"  CONSTRAINT fk_wallet_user FOREIGN KEY (`checked_at`) REFERENCES `users` (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	if len(tables) != 1 {
		t.Fatalf("应解析出 1 张表，实际 %d", len(tables))
	}
	table := tables[0]

	wantColumns := []string{"id", "unique_code", "checked_at", "key_name"}
	gotColumns := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		gotColumns = append(gotColumns, field.Name)
	}
	if !reflect.DeepEqual(gotColumns, wantColumns) {
		t.Errorf("字段应为 %v，实际 %v", wantColumns, gotColumns)
	}
	wantTypes := map[string]string{"unique_code": "VARCHAR(32)", "checked_at": "DATETIME", "key_name": "VARCHAR(32)"}
	for _, field := range table.Fields[1:] {
		if field.Type != wantTypes[field.Name] {
			t.Errorf("列 %s 的类型应为 %s，实际 %s", field.Name, wantTypes[field.Name], field.Type)
		}
	}
	if !reflect.DeepEqual(table.PrimaryKeys, []string{"id"}) {
		t.Errorf("主键应为 [id]，实际 %v", table.PrimaryKeys)
	}
	if len(table.Indexes) != 2 ||
		!reflect.DeepEqual(table.Indexes[0].Columns, []string{"unique_code"}) || !table.Indexes[0].Unique ||
		!reflect.DeepEqual(table.Indexes[1].Columns, []string{"key_name"}) || table.Indexes[1].Unique {
		t.Errorf("应有唯一索引（unique_code）与普通索引（key_name），实际 %+v", table.Indexes)
	}
	wantForeignKeys := []string{"CONSTRAINT fk_wallet_user FOREIGN KEY (`checked_at`) REFERENCES `users` (`id`)"}
	if !reflect.DeepEqual(table.ForeignKeys, wantForeignKeys) {
		t.Errorf("外键定义原文应为 %v，实际 %v", wantForeignKeys, table.ForeignKeys)
	}
	wantChecks := []string{"CHECK (`key_name` <> '')"}
	if !reflect.DeepEqual(table.Checks, wantChecks) {
		t.Errorf("CHECK 定义原文应为 %v，实际 %v", wantChecks, table.Checks)
	}
}

// TestParseFieldDefinitionKeepsNumericColumn NUMERIC 是 DECIMAL 的同义词，这样的列
// 不能被当成不认识的行整列丢掉。
func TestParseFieldDefinitionKeepsNumericColumn(t *testing.T) {
	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `amount` decimal(10,2) NOT NULL COMMENT '金额',\n" +
		"  `rate` numeric(8,3) NOT NULL DEFAULT 0.000 COMMENT '汇率',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	wantColumns := []string{"id", "amount", "rate"}
	gotColumns := make([]string, 0, len(tables[0].Fields))
	for _, field := range tables[0].Fields {
		gotColumns = append(gotColumns, field.Name)
	}
	if !reflect.DeepEqual(gotColumns, wantColumns) {
		t.Fatalf("字段应为 %v，实际 %v", wantColumns, gotColumns)
	}
	rate := tables[0].Fields[2]
	if rate.Type != "NUMERIC(8,3)" || !rate.NotNull || rate.Default != "0.000" {
		t.Errorf("rate 应解析为 NUMERIC(8,3) NOT NULL DEFAULT 0.000，实际 %+v", rate)
	}
}

// TestParseFieldDefinitionKeepsUnexpressedAttributes ON UPDATE 子句、字符集与排序
// 规则没有 gorm 标签可写，解析结果里保留原文，供生成文件时提示；注释与默认值里的
// 同样文字不算列属性。
func TestParseFieldDefinitionKeepsUnexpressedAttributes(t *testing.T) {
	email := parseFieldDefinition("`email` varchar(190) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '邮箱'")
	if email.Charset != "utf8mb4" || email.Collation != "utf8mb4_bin" {
		t.Errorf("应解析出字符集与排序规则，实际 %+v", email)
	}

	lastLogin := parseFieldDefinition("`last_login` datetime DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '最后登录'")
	if lastLogin.OnUpdate != "CURRENT_TIMESTAMP(3)" || lastLogin.Default != "CURRENT_TIMESTAMP" {
		t.Errorf("应解析出 ON UPDATE 的取值且不影响默认值，实际 %+v", lastLogin)
	}

	plain := parseFieldDefinition("`memo` varchar(255) DEFAULT 'collate x' COMMENT 'CHARACTER SET utf8' ")
	if plain.OnUpdate != "" || plain.Charset != "" || plain.Collation != "" {
		t.Errorf("默认值与注释里的文字不应被当成列属性，实际 %+v", plain)
	}
}

// TestParseFieldDefinitionCharsetCollateKeywordBoundary 列名以 charset_ 或
// collate_ 开头时不得读出假的字符集/排序规则：关键字后面必须跟空白或等号，
// 紧跟列名（charset_type）不算；等号与空白两种真写法照常识别。
func TestParseFieldDefinitionCharsetCollateKeywordBoundary(t *testing.T) {
	col := parseFieldDefinition("charset_type varchar(32) NOT NULL COMMENT '字符集类型'")
	if col.Charset != "" || col.Collation != "" {
		t.Errorf("列名 charset_type 不得被当成字符集属性，实际 Charset=%q Collation=%q", col.Charset, col.Collation)
	}
	col = parseFieldDefinition("collate_code varchar(32) NOT NULL COMMENT '排序码'")
	if col.Charset != "" || col.Collation != "" {
		t.Errorf("列名 collate_code 不得被当成排序规则属性，实际 Charset=%q Collation=%q", col.Charset, col.Collation)
	}

	eq := parseFieldDefinition("`c1` varchar(32) CHARACTER SET=utf8mb4 COLLATE=utf8mb4_bin NOT NULL")
	if eq.Charset != "utf8mb4" || eq.Collation != "utf8mb4_bin" {
		t.Errorf("等号写法的字符集与排序规则应照常识别，实际 %+v", eq)
	}
	sp := parseFieldDefinition("`c2` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL")
	if sp.Charset != "utf8mb4" || sp.Collation != "utf8mb4_bin" {
		t.Errorf("空白写法的字符集与排序规则应照常识别，实际 %+v", sp)
	}
}

// TestParseFieldDefinitionIgnoresAttributeWordsInComment 注释与默认值字符串里
// 出现 PRIMARY KEY / AUTO_INCREMENT / NOT NULL 等文字不得置位列属性（整行
// Contains 的误报面）；列定义本身的属性照常置位。
func TestParseFieldDefinitionIgnoresAttributeWordsInComment(t *testing.T) {
	col := parseFieldDefinition("`memo` varchar(255) COMMENT '备注（PRIMARY KEY、AUTO_INCREMENT、NOT NULL 字样）'")
	if col.IsPrimaryKey || col.AutoIncrement || col.NotNull {
		t.Errorf("注释里的属性字样不得置位，实际 %+v", col)
	}

	col = parseFieldDefinition("`state` varchar(16) DEFAULT 'NOT NULL' COMMENT '状态字样'")
	if col.IsPrimaryKey || col.AutoIncrement || col.NotNull {
		t.Errorf("默认值字符串里的属性字样不得置位，实际 %+v", col)
	}
	if col.Default != "'NOT NULL'" {
		t.Errorf("默认值应保留原文，实际 %q", col.Default)
	}

	real := parseFieldDefinition("`id` bigint unsigned NOT NULL AUTO_INCREMENT, PRIMARY KEY (`id`) COMMENT '主键'")
	if !real.IsPrimaryKey || !real.AutoIncrement || !real.NotNull {
		t.Errorf("列定义本身的属性应照常置位，实际 %+v", real)
	}
}

// TestParseTableDoubleQuotedConstraintNames ANSI_QUOTES 模式下约束名用双引号
// 书写：外键 / CHECK / 唯一约束照常解析（回单引号形式之外多认一种书写），这样的
// 表级定义行不得被当成列定义（此前双引号约束名整行被静默丢弃）。
func TestParseTableDoubleQuotedConstraintNames(t *testing.T) {
	for _, line := range []string{
		`CONSTRAINT "pk_wallet" PRIMARY KEY ("id")`,
		`CONSTRAINT "uk_code" UNIQUE ("code")`,
		`CONSTRAINT "fk_wallet_user" FOREIGN KEY ("user_id") REFERENCES users (id)`,
		`CONSTRAINT "chk_amount" CHECK (amount >= 0)`,
	} {
		if isFieldDefinition(line) {
			t.Errorf("双引号约束名的表级定义不应识别为列定义: %s", line)
		}
	}
	if !isForeignKeyDefinition(`CONSTRAINT "fk_wallet_user" FOREIGN KEY ("user_id") REFERENCES users (id)`) {
		t.Error("双引号约束名的外键应被解析")
	}
	if !isCheckDefinition(`CONSTRAINT "chk_amount" CHECK (amount >= 0)`) {
		t.Error("双引号约束名的 CHECK 应被解析")
	}

	sql := "CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `code` varchar(32) NOT NULL,\n" +
		"  `user_id` bigint unsigned NOT NULL,\n" +
		"  `amount` decimal(10,2) NOT NULL,\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  CONSTRAINT \"uk_code\" UNIQUE (`code`),\n" +
		"  CONSTRAINT \"fk_wallet_user\" FOREIGN KEY (`user_id`) REFERENCES `users` (`id`),\n" +
		"  CONSTRAINT \"chk_amount\" CHECK (`amount` >= 0)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	table := tables[0]
	wantColumns := []string{"id", "code", "user_id", "amount"}
	gotColumns := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		gotColumns = append(gotColumns, field.Name)
	}
	if !reflect.DeepEqual(gotColumns, wantColumns) {
		t.Errorf("字段应为 %v，实际 %v", wantColumns, gotColumns)
	}
	if len(table.Indexes) != 1 || !table.Indexes[0].Unique || !reflect.DeepEqual(table.Indexes[0].Columns, []string{"code"}) {
		t.Errorf("双引号约束名的唯一约束应被解析成索引，实际 %+v", table.Indexes)
	}
	if len(table.ForeignKeys) != 1 || !strings.Contains(table.ForeignKeys[0], "fk_wallet_user") {
		t.Errorf("双引号约束名的外键应被解析，实际 %v", table.ForeignKeys)
	}
	if len(table.Checks) != 1 || !strings.Contains(table.Checks[0], "chk_amount") {
		t.Errorf("双引号约束名的 CHECK 应被解析，实际 %v", table.Checks)
	}
}

// TestParseTableSkipsFulltextKey FULLTEXT KEY 是 MySQL 全文索引：gorm 标签表达
// 不了全文索引，整行不得被当成名为 FULLTEXT 的列，也不生成普通索引标签。
func TestParseTableSkipsFulltextKey(t *testing.T) {
	sql := "CREATE TABLE `articles` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `title` varchar(255) NOT NULL,\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  FULLTEXT KEY `ft_title` (`title`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='文章表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	table := tables[0]
	wantColumns := []string{"id", "title"}
	gotColumns := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		gotColumns = append(gotColumns, field.Name)
	}
	if !reflect.DeepEqual(gotColumns, wantColumns) {
		t.Errorf("FULLTEXT KEY 行不应被当成列，字段应为 %v，实际 %v", wantColumns, gotColumns)
	}
	if len(table.Indexes) != 0 {
		t.Errorf("FULLTEXT 索引不应生成普通索引标签，实际 %+v", table.Indexes)
	}
}

// TestParseFieldDefinitionKeepsRawDefault 默认值保留建表语句里的原文（含字符串
// 定界符），空字符串默认值才能与「没有默认值」区分开。例如：
//
//	remark varchar(255) DEFAULT ''
//
// 的默认值是两个单引号，而不写 DEFAULT 的列没有默认值。
func TestParseFieldDefinitionKeepsRawDefault(t *testing.T) {
	cases := []struct {
		line   string
		column string
		want   string
	}{
		{"`amount` decimal(10,2) NOT NULL DEFAULT 0 COMMENT '金额'", "amount", "0"},
		{"`remark` varchar(255) DEFAULT '' COMMENT '备注'", "remark", "''"},
		{"`state` tinyint(2) NOT NULL DEFAULT '1' COMMENT '状态'", "state", "'1'"},
		{"`name` varchar(64) NOT NULL COMMENT '名称'", "name", ""},
		{"`memo` varchar(255) DEFAULT NULL COMMENT '附言'", "memo", "NULL"},
	}
	for _, c := range cases {
		field := parseFieldDefinition(c.line)
		if field.Name != c.column {
			t.Errorf("列名应为 %s，实际 %s", c.column, field.Name)
		}
		if field.Default != c.want {
			t.Errorf("列 %s 的默认值应为 %q，实际 %q", c.column, c.want, field.Default)
		}
	}
}

// TestParseIndexDefinitionKeepsName 索引名照旧解析出来（生成的模型不沿用它，
// 解析结果仍保留，便于核对建表语句）。
func TestParseIndexDefinitionKeepsName(t *testing.T) {
	for line, want := range map[string]string{
		"KEY `idx_a` (`a`)":              "idx_a",
		"UNIQUE INDEX `uk_a` (`a`)":      "uk_a",
		"CONSTRAINT `uk_a` UNIQUE (`a`)": "uk_a",
		"KEY (`a`)":                      "",
	} {
		if got := parseIndexDefinition(line).Name; got != want {
			t.Errorf("%s 的索引名应为 %q，实际 %q", strings.TrimSpace(line), want, got)
		}
	}
}

// TestSplitSQLStatements 按分号切分语句时，字符串字面量与注释里的分号不是
// 语句分隔符。
func TestSplitSQLStatements(t *testing.T) {
	cases := []struct {
		name  string
		sql   string
		count int
	}{
		{"引号外的分号切分", "a;b;", 2},
		{"单引号里的分号不切分", "a 'x;y' b;c", 2},
		{"双引号里的分号不切分", `a "x;y" b;c`, 2},
		{"反引号里的分号不切分", "a `x;y` b;c", 2},
		{"反斜杠转义的引号", `a 'it\'s; ok' b;c`, 2},
		{"连续两个单引号", "a 'it''s; ok' b;c", 2},
		{"行注释里的分号与引号", "a; -- don't; care\nb", 2},
		{"# 注释里的分号与引号", "a; # don't;c\nb", 2},
		{"块注释里的分号与引号", "a; /* don't; */ b", 2},
		{"只有注释不产生语句", "-- 仅注释\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := splitSQLStatements(c.sql); len(got) != c.count {
				t.Errorf("应切出 %d 条语句，实际 %d 条: %q", c.count, len(got), got)
			}
		})
	}
}

// TestParseSQLKeepsQuotedSemicolon 列注释、默认值里的分号不得把建表语句切断：
// 切断后后半段的主键、索引与约束都会丢失。
func TestParseSQLKeepsQuotedSemicolon(t *testing.T) {
	sql := "USE platform;\n" +
		"CREATE TABLE `wallets` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `hint` varchar(255) DEFAULT '' COMMENT '提示: 甲; 乙',\n" +
		"  `memo` varchar(255) DEFAULT 'a;b' COMMENT '备注',\n" +
		"  PRIMARY KEY (`id`),\n" +
		"  UNIQUE KEY `uk_hint` (`hint`),\n" +
		"  CHECK (`memo` <> '')\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='钱包表';\n" +
		"-- 说明; 这里的分号与引号 ' 不影响语句切分\n" +
		"CREATE TABLE `notes` (\n" +
		"  `id` bigint unsigned NOT NULL AUTO_INCREMENT,\n" +
		"  `content` text COMMENT '内容''引号',\n" +
		"  PRIMARY KEY (`id`)\n" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='备注表';"

	tables, err := ParseSQL(sql)
	if err != nil {
		t.Fatalf("ParseSQL 失败: %v", err)
	}
	if len(tables) != 2 || tables[0].Name != "wallets" || tables[1].Name != "notes" {
		t.Fatalf("应解析出 wallets 与 notes 两张表，实际 %+v", tables)
	}

	wallet := tables[0]
	if len(wallet.PrimaryKeys) != 1 || wallet.PrimaryKeys[0] != "id" {
		t.Errorf("wallets 的主键应为 id，实际 %v", wallet.PrimaryKeys)
	}
	if len(wallet.Indexes) != 1 || !wallet.Indexes[0].Unique || !reflect.DeepEqual(wallet.Indexes[0].Columns, []string{"hint"}) {
		t.Errorf("wallets 的唯一索引应被解析，实际 %+v", wallet.Indexes)
	}
	if len(wallet.Checks) != 1 {
		t.Errorf("wallets 的 CHECK 约束应被解析，实际 %v", wallet.Checks)
	}
	for _, field := range wallet.Fields {
		switch field.Name {
		case "hint":
			if field.Comment != "提示: 甲; 乙" {
				t.Errorf("hint 的注释应保留分号，实际 %q", field.Comment)
			}
		case "memo":
			if field.Default != "'a;b'" {
				t.Errorf("memo 的默认值应保留分号，实际 %q", field.Default)
			}
		}
	}
	if content := tables[1].Fields[1]; content.Comment != "内容'引号" {
		t.Errorf("'' 应解析为一个引号，实际 %q", content.Comment)
	}
}
