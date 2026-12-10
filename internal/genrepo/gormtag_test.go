package genrepo

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/genrepo/schema"
)

// TestGormTag gorm 标签的生成规则，逐项写明期望值。
func TestGormTag(t *testing.T) {
	code := schema.Field{Name: "code", Type: "VARCHAR(64)", NotNull: true, Comment: "编码"}
	amount := schema.Field{Name: "amount", Type: "DECIMAL(10,2)", NotNull: true}
	userID := schema.Field{Name: "user_id", Type: "BIGINT UNSIGNED", NotNull: true}
	content := schema.Field{Name: "content", Type: "TEXT", Comment: "正文"}
	title := schema.Field{Name: "title", Type: "VARCHAR(200)", NotNull: true, Comment: "标题"}

	table := func(fields []schema.Field, indexes ...schema.Index) schema.Table {
		return schema.Table{Name: "wallets", Fields: fields, Indexes: indexes}
	}
	singleUnique := schema.Index{Name: "uk_code", Columns: []string{"code"}, Unique: true}
	compositeUnique := schema.Index{Name: "idx_user_amount", Columns: []string{"user_id", "amount"}, Unique: true}
	composite := schema.Index{Name: "idx_user_amount", Columns: []string{"user_id", "amount"}}
	prefixedUnique := schema.Index{Name: "uk_code", Columns: []string{"code"}, Unique: true, PrefixLengths: map[string]int{"code": 16}}
	prefixedComposite := schema.Index{Name: "idx_title_user", Columns: []string{"title", "user_id"}, PrefixLengths: map[string]int{"title": 40}}

	cases := []struct {
		name       string
		field      schema.Field
		table      schema.Table
		softDelete bool
		want       string
	}{
		{
			name:  "长度、非空、注释",
			field: code,
			table: table([]schema.Field{code}),
			want:  `column:code;size:64;not null;comment:编码`,
		},
		{
			name:  "可空字段不写 not null",
			field: schema.Field{Name: "remark", Type: "VARCHAR(255)", Comment: "备注"},
			table: table(nil),
			want:  `column:remark;size:255;comment:备注`,
		},
		{
			name:  "DECIMAL 的精度与小数位写进 type，不写 size",
			field: amount,
			table: table(nil),
			want:  `column:amount;type:decimal(10,2);not null`,
		},
		{
			name:  "整数类型的显示宽度不写 size",
			field: schema.Field{Name: "sort", Type: "INT(11)"},
			table: table(nil),
			want:  `column:sort`,
		},
		{
			name:  "不带软删的单列唯一索引",
			field: code,
			table: table([]schema.Field{code}, singleUnique),
			want:  `column:code;size:64;not null;uniqueIndex;comment:编码`,
		},
		{
			name:       "带软删的单列唯一索引降为普通索引",
			field:      code,
			table:      table([]schema.Field{code}, singleUnique),
			softDelete: true,
			want:       `column:code;size:64;not null;index;comment:编码`,
		},
		{
			name:  "不带软删的组合唯一索引按组名分组，组名由表名与列名派生",
			field: amount,
			table: table([]schema.Field{userID, amount}, compositeUnique),
			want:  `column:amount;type:decimal(10,2);not null;uniqueIndex:idx_wallets_user_id_amount`,
		},
		{
			name:       "带软删的组合唯一索引降为普通索引",
			field:      amount,
			table:      table([]schema.Field{userID, amount}, compositeUnique),
			softDelete: true,
			want:       `column:amount;type:decimal(10,2);not null;index:idx_wallets_user_id_amount`,
		},
		{
			name:  "普通组合索引",
			field: userID,
			table: table([]schema.Field{userID, amount}, composite),
			want:  `column:user_id;not null;index:idx_wallets_user_id_amount`,
		},
		{
			name:  "组合索引的列顺序与字段声明顺序不一致时带 priority",
			field: userID,
			table: table([]schema.Field{userID, amount}, schema.Index{Columns: []string{"amount", "user_id"}}),
			want:  `column:user_id;not null;index:idx_wallets_amount_user_id,priority:2`,
		},
		{
			name:  "一列同属多个索引时逐个列出",
			field: userID,
			table: table([]schema.Field{userID, amount}, composite, schema.Index{Columns: []string{"user_id"}, Unique: true}),
			want:  `column:user_id;not null;index:idx_wallets_user_id_amount;uniqueIndex`,
		},
		{
			name:  "索引列是模型固定输出的字段时只保留组名",
			field: userID,
			table: table([]schema.Field{userID}, schema.Index{Columns: []string{"user_id", "created_at"}}),
			want:  `column:user_id;not null;index:idx_wallets_user_id_created_at`,
		},
		{
			name:  "注释里的分号按 gorm 的写法转义",
			field: schema.Field{Name: "state", Type: "TINYINT(2)", Comment: "状态: 0-正常; 1-锁定"},
			table: table(nil),
			want:  `column:state;comment:状态: 0-正常\; 1-锁定`,
		},
		{
			name:  "注释首尾的空白去掉",
			field: schema.Field{Name: "note", Type: "VARCHAR(64)", Comment: " 备注 "},
			table: table(nil),
			want:  `column:note;size:64;comment:备注`,
		},
		{
			name:  "带长度前缀的单列索引写出组名与 length",
			field: content,
			table: table([]schema.Field{content}, schema.Index{Name: "idx_content", Columns: []string{"content"}, PrefixLengths: map[string]int{"content": 64}}),
			want:  `column:content;index:idx_wallets_content,length:64;comment:正文`,
		},
		{
			name:  "带长度前缀的唯一索引不带软删时保留 uniqueIndex 与 length",
			field: code,
			table: table([]schema.Field{code}, prefixedUnique),
			want:  `column:code;size:64;not null;uniqueIndex:idx_wallets_code,length:16;comment:编码`,
		},
		{
			name:       "带长度前缀的唯一索引带软删时降为普通索引，length 保留",
			field:      code,
			table:      table([]schema.Field{code}, prefixedUnique),
			softDelete: true,
			want:       `column:code;size:64;not null;index:idx_wallets_code,length:16;comment:编码`,
		},
		{
			name:  "组合索引的长度前缀只写在带前缀的列上",
			field: title,
			table: table([]schema.Field{userID, title}, prefixedComposite),
			want:  `column:title;size:200;not null;index:idx_wallets_title_user_id,length:40,priority:1;comment:标题`,
		},
		{
			name:  "组合索引里不带长度前缀的列不写 length",
			field: userID,
			table: table([]schema.Field{userID, title}, prefixedComposite),
			want:  `column:user_id;not null;index:idx_wallets_title_user_id,priority:2`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := gormTag(c.field, c.table, c.softDelete); got != c.want {
				t.Errorf("gormTag 应为\n%s\n实际\n%s", c.want, got)
			}
		})
	}
}

// TestGormTagColumnType 只有 DECIMAL / NUMERIC 的括号参数写进 type 标签：gorm 按
// 结构体字段建表时取不到精度与小数位（sqlite 下 decimal.Decimal 会建成 text）。
// 其它类型的括号参数不是列类型的一部分，不写 type。
func TestGormTagColumnType(t *testing.T) {
	t.Run("DECIMAL 与 NUMERIC 的精度、小数位写进 type", func(t *testing.T) {
		cases := []struct{ name, fieldType, want string }{
			{"DECIMAL(10,2)", "DECIMAL(10,2)", `column:amount;type:decimal(10,2)`},
			{"类型名大小写不限", "decimal(10,2)", `column:amount;type:decimal(10,2)`},
			{"其它精度", "DECIMAL(12,4)", `column:amount;type:decimal(12,4)`},
			{"NUMERIC 是 DECIMAL 的同义词", "NUMERIC(8,3)", `column:amount;type:numeric(8,3)`},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				field := schema.Field{Name: "amount", Type: c.fieldType}
				got := gormTag(field, schema.Table{Name: "wallets", Fields: []schema.Field{field}}, true)
				if got != c.want {
					t.Errorf("gormTag 应为 %s，实际 %s", c.want, got)
				}
			})
		}
	})

	t.Run("其它类型不写 type", func(t *testing.T) {
		for _, fieldType := range []string{
			"INT(11)", "TINYINT(2)", "BIGINT UNSIGNED", "ENUM('app','h5')", "TEXT",
			"VARCHAR(64)", "CHAR(8)", "DOUBLE", "FLOAT", "DATETIME", "JSON",
		} {
			t.Run(fieldType, func(t *testing.T) {
				field := schema.Field{Name: "col", Type: fieldType}
				got := gormTag(field, schema.Table{Name: "wallets", Fields: []schema.Field{field}}, true)
				if strings.Contains(got, "type:") {
					t.Errorf("类型 %s 不应写 type 标签，实际 %s", fieldType, got)
				}
			})
		}
	})
}

// TestTodoNotesColumnAttributes gorm 标签表达不了的列属性（字符集与排序规则、
// ON UPDATE、非主键列上的 AUTO_INCREMENT）在文件头逐条提示；显式 DEFAULT NULL
// 等于没有默认值，不进默认值清单。
func TestTodoNotesColumnAttributes(t *testing.T) {
	table := schema.Table{Name: "accounts", Fields: []schema.Field{
		{Name: "email"}, {Name: "last_login"}, {Name: "seq"}, {Name: "memo"},
	}}
	fields := []FieldData{
		{ColumnName: "email", Charset: "utf8mb4", Collation: "utf8mb4_bin"},
		{ColumnName: "last_login", OnUpdate: "CURRENT_TIMESTAMP", DefaultValue: "NULL"},
		{ColumnName: "seq", AutoIncrement: true},
		{ColumnName: "memo", DefaultValue: "NULL"},
	}
	want := []string{
		"  - 列 email 的字符集与排序规则（CHARACTER SET utf8mb4 COLLATE utf8mb4_bin）未写入模型标签：gorm 标签表达不了",
		"  - 列 last_login 带 ON UPDATE CURRENT_TIMESTAMP，未写入模型标签：gorm 标签没有对应的建表写法，需要时可用 autoUpdateTime 标签让 gorm 在更新记录时赋值",
		"  - 列 seq 带 AUTO_INCREMENT，未写入模型标签：模型的主键固定为 id，一张表只能有一个自增列且它必须是键",
	}
	if got := todoNotes(table, fields); !reflect.DeepEqual(got, want) {
		t.Errorf("提示应为\n%s\n实际\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// TestTodoNotesTrailingBackslashComment 注释以反斜杠结尾：gorm 生成建表语句时
// 不转义反斜杠，注释会被 MySQL 当成转义序列，建表失败或注释错乱（手写模型的
// comment 标签同样会踩）——文件头逐条提示，文案由使用者自行调整。
func TestTodoNotesTrailingBackslashComment(t *testing.T) {
	table := schema.Table{Name: "wallets", Fields: []schema.Field{{Name: "code"}}}
	fields := []FieldData{{ColumnName: "code", Comment: "编码\\"}}
	got := todoNotes(table, fields)
	if len(got) != 1 || !strings.Contains(got[0], "code") || !strings.Contains(got[0], "反斜杠") {
		t.Errorf("应以文件头提示反斜杠结尾的注释，实际:\n%s", strings.Join(got, "\n"))
	}
}

// TestIndexGroupNameCappedAtMySQLLimit 组合索引组名超过 MySQL 标识符 64 字符
// 上限时截断并追加原名的哈希后缀：长度回到上限内、可复现；不同列组合不会
// 挤成同名；未超限的短名不加后缀。
func TestIndexGroupNameCappedAtMySQLLimit(t *testing.T) {
	cols := []string{"merchant_id", "settlement_batch_no", "refund_request_id", "adjustment_direction"}
	raw := "idx_wallet_transaction_refund_adjustments_" + strings.Join(cols, "_")
	if len(raw) <= 64 {
		t.Fatalf("夹具失效：组合索引组名未超 64 字符，实际 %d", len(raw))
	}

	capped := indexGroupName("wallet_transaction_refund_adjustments", cols)
	if capped == raw {
		t.Errorf("超限的组名应截断加哈希后缀，实际保持原名: %q", capped)
	}
	if again := indexGroupName("wallet_transaction_refund_adjustments", cols); again != capped {
		t.Errorf("同一输入的截断名应可复现: %q vs %q", again, capped)
	}
	if len(capped) > 64 {
		t.Errorf("截断后的组名不应超过 64 字符，实际 %d: %q", len(capped), capped)
	}

	other := indexGroupName("wallet_transaction_refund_adjustments", []string{
		"merchant_id", "settlement_batch_no", "refund_request_id", "adjustment_type",
	})
	if other == capped {
		t.Errorf("不同列组合的截断名不应相同: %q", capped)
	}

	if got := indexGroupName("wallet", []string{"merchant_id"}); got != "idx_wallet_merchant_id" {
		t.Errorf("未超限的组名不应加后缀，实际 %q", got)
	}
}

// TestTagLiteral 标签字面量写进源码后，gorm 读到的必须与标签内容一致（gorm
// 与 reflect.StructTag.Get 一样，先按 Go 字符串字面量的规则还原标签值）。
func TestTagLiteral(t *testing.T) {
	cases := []struct {
		name string
		tag  string
		want string // 期望的字面量形态
	}{
		{"常规写原始字符串", `column:a;comment:金额`, "`" + `gorm:"column:a;comment:金额"` + "`"},
		{"转义后的分号", `column:a;comment:a\;b`, "`" + `gorm:"column:a;comment:a\\;b"` + "`"},
		{"注释含双引号", "column:a;comment:说\"明\"", "`" + `gorm:"column:a;comment:说\"明\""` + "`"},
		{"注释含反引号写解释型字符串", "column:a;comment:含`反引号", strconv.Quote("gorm:\"column:a;comment:含`反引号\"")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			literal := tagLiteral(c.tag)
			if literal != c.want {
				t.Errorf("字面量应为 %s，实际 %s", c.want, literal)
			}
			value, err := strconv.Unquote(literal)
			if err != nil {
				t.Fatalf("字面量不是合法的 Go 字符串: %v", err)
			}
			if got := reflect.StructTag(value).Get("gorm"); got != c.tag {
				t.Errorf("从字面量读回的 gorm 标签应为 %q，实际 %q", c.tag, got)
			}
		})
	}
}

// TestGormTagWritesCommentLast 注释必须排在标签最后：gorm 用「段尾反斜杠」
// 转义分号，注释若不在最后，以反斜杠结尾的注释会把后面一段并进注释。
func TestGormTagWritesCommentLast(t *testing.T) {
	field := schema.Field{Name: "code", Type: "VARCHAR(64)", NotNull: true, Comment: "编码\\"}
	table := schema.Table{Name: "wallets", Fields: []schema.Field{field}, Indexes: []schema.Index{
		{Name: "idx_code", Columns: []string{"code"}},
	}}
	tag := gormTag(field, table, false)
	if !strings.HasSuffix(tag, ";comment:编码\\") {
		t.Fatalf("注释应在标签最后，实际 %q", tag)
	}
}
