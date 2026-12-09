# gen-repo - 生成数据层代码

从 SQL Schema 生成领域模块的数据层五件套（动宾命名：`gen` + `repo`）。产物落
quick-server-template 的新模块结构（`TEMPLATE_LAYOUT_V6`）：

## 通用行为（v0.2.0 起）

每条命令执行前置对拍仓根 `.mooth-layout`（版本漂移第一秒硬报错并给可粘贴重装指令
`go install github.com/gomooth/mooth@latest`，模板仓零改动）；产物写盘后收尾自动
依次执行 `go build ./...` 与 `go vet ./...`（失败不回滚、输出透传、
指路 `mooth doctor`）。静态检查会把测试文件一并编译，耗时取决于构建缓存：
缓存热时约 2 秒，构建之后的首次静态检查约 26 秒，缓存为空时可达数分钟。
缺参在非交互环境（stdin 非 TTY，如 CI/脚本/AI）直接报错并给出完整命令示例，
不进交互表单——脚本调用一律加 `--no-interactive`。排障第一步
`mooth doctor`（只读零写入，`--json` 供机器消费）。

```
modules/<m>/internal/
├── model/<table>.go     # 实体（显式 ID/CreatedAt/UpdatedAt/DeletedAt，语义 gorm tag）
├── dao/<table>.go       # DAO（dbrepo 标准模式，DBName() 连接解析，db 不可用时 panic-fast）
├── filter/<table>.go    # 列表过滤器（零值不筛选）
├── attr/<table>.go      # 枚举类型（ENUM 列，或 tinyint(2) + 注释枚举时生成）
└── cache/<table>.go     # 缓存（--cache 且表含过滤字段时生成；StringCacheManager）
```

去除了旧结构的 `repository/{db}/` 分层与 `p` 前缀包名（模块即作用域）。

## 使用

```bash
# 基本用法：SQL 文件 + 指定表（-m 必填）
mooth gen-repo -m order -d platform -s ./schema.sql -t products

# SQL 内容直接输入
mooth gen-repo -m order -d platform --sql-content="CREATE TABLE products (...)" -t products

# 生成缓存（表含过滤字段时）
mooth gen-repo -m order -d platform -s ./schema.sql -t products --cache
```

缺参数时进入交互式模式（模块树名 / SQL 输入 / 数据库 / 表逐项询问）。

## 参数

| 参数 | 简写 | 必填 | 说明 |
|------|------|------|------|
| `--module` | `-m` | 是 | 目标模块树名（`modules/<m>`，须已由 `mooth new-module` 创建） |
| `--db` | `-d` | 是 | 数据库名（SQL 多库时的分组键，如 `platform`） |
| `--table` | `-t` | 视情况 | 表名（多个逗号分隔；`--table` / `--sql` / `--sql-content` 至少提供其一代定位表） |
| `--sql` | `-s` | 视情况 | SQL Schema 文件路径 |
| `--sql-content` | | 视情况 | SQL Schema 内容（直接输入） |
| `--overwrite` | | 否 | 覆盖已存在文件 |
| `--cache` | | 否 | 生成 cache 层（仅含过滤字段的表；无过滤字段时跳过并提示） |
| `--field-naming` | | 否 | 字段名格式：`upper-abbr`（OrderID，默认）或 `lower-abbr`（OrderId） |

## 行为说明

### 模型生成（repository-standard 对齐）

- 显式 `ID/CreatedAt/UpdatedAt/DeletedAt` 四字段（不嵌 `gorm.Model`）
- 语义化 gorm tag（`not null;default:current_timestamp` 等），驱动可移植
- 建表语句里的列约束写进字段标签：
  - `NOT NULL` → `not null`（可空列不写）
  - 字符与二进制类型（`CHAR`/`VARCHAR`/`BINARY`/`VARBINARY`）的长度 → `size:N`；`INT(11)`、`TINYINT(2)` 的括号是显示宽度，不写
  - `DECIMAL(p,s)` / `NUMERIC(p,s)` → `type:decimal(p,s)` / `type:numeric(p,s)`（p、s 取建表语句原文；两者在 MySQL 里是同一种类型）；其它类型不写 `type`
  - 列注释 → `comment:<注释>`
  - 单列索引 → `index`（不写名字）
  - 组合索引 → 各列写同名的分组标签 `index:idx_<表名>_<列名拼接>`；列顺序与字段声明顺序不同时带 `priority`，以保持建表语句里的列顺序
  - 列带长度前缀的索引（如 `content(64)`）→ `index:idx_<表名>_<列名>,length:64`，组合索引的 `length` 只写在带前缀的列上。MySQL 按前缀建索引；SQLite 与 PostgreSQL 不支持索引长度前缀，驱动按整列建索引
- 索引名一律由 gorm 自动命名，不沿用建表语句里的索引名
- 建表语句里的默认值不写入字段标签：写在字段的行尾注释里（`// 默认值: 0`），并在文件头列出清单（显式的 `DEFAULT NULL` 视为没有默认值）。带上 `default` 标签后，gorm 创建记录时会略过取零值的字段、改由数据库填默认值，业务显式写入的零值会被替换；是否添加 `default` 标签由使用者按字段决定
- 唯一索引生成为普通索引，文件头注明原因：生成的模型一律带软删字段，软删的行仍留在表里占用唯一键。唯一性由使用者在应用层或迁移里自行保证
- 外键、CHECK 等标签表达不了的约束，在生成文件的头部列出定义原文
- gorm 标签没有对应写法的列属性同样列在文件头：列级 `CHARACTER SET` / `COLLATE`、`ON UPDATE …`、`AUTO_INCREMENT`（模型的主键固定为 `id`）
- `DECIMAL` / `NUMERIC` 列 → `decimal.Decimal`（import `shopspring/decimal`）；`JSON` 列 → `datatypes.JSON`（import `gorm.io/datatypes`）。产物引用 `shopspring/decimal` 而 `go.mod` 尚未依赖时，gen-repo 收尾自动 `go get` + `go mod tidy` 补齐（幂等，已含零动作）；`gorm.io/datatypes` 不会自动补齐，缺这个依赖时收尾编译会失败，按提示手工 `go get gorm.io/datatypes`

### 过滤字段判定

仅 **`xx_id` 结尾字段与有索引的字段** 进入 filter（零值不筛选）。无任何过滤字段的表（如纯 varchar 配置表）不生成 filter，DAO 也不会引入用不到的 filter 与 dbquery import——产物保持可编译。attr 文件是否生成与过滤字段无关，取决于表里有没有枚举列（见「枚举」）。

### DAO 构造

- 连接经模块 `dao.DBName()` 解析（`[modules.<m>].db_connect`，默认 `platform`）
- db 不可用时构造即 panic-fast 报明确连接名（构造失败显性化，不潜伏到首个请求）

### 枚举

`ENUM` 列（如 `enum('app','h5')`），或 `tinyint(2)` 字段 + 注释按 `状态: 0-正常, 1-禁用` 格式声明枚举时，自动生成 `attr/<table>.go`（自定义类型 + 常量 + `String()` + `IsValid()`）。常量值取建表语句里的原文。`IsValid()` 判断取值是否为已定义的常量，请求体等外部输入里的枚举字段请在自己的 `Validate()` 里调用它校验。

## SQL 格式支持

### 数据库名指定方式

1. 库名前缀：`CREATE TABLE `platform`.`user` (...)`
2. `USE platform;` 语句
3. 不指定（默认 `platform`）

### 支持的数据类型

`INT/BIGINT/TINYINT/SMALLINT/MEDIUMINT`、`VARCHAR/CHAR/TEXT`、`DATETIME/TIMESTAMP/DATE/TIME`、`DECIMAL/NUMERIC/FLOAT/DOUBLE`、`JSON/ENUM/BOOLEAN`。

### 字段名格式

- `upper-abbr`（默认）：`order_id` → `OrderID`、`api_key` → `APIKey`
- `lower-abbr`：`order_id` → `OrderId`、`api_key` → `ApiKey`

## 交互式模式

1. 询问目标模块树名（`modules/` 下已由 `mooth new-module` 创建）
2. 选择 SQL 输入方式（文件 / 直接输入）
3. 解析 SQL，选择数据库（SQL 解析出的库名 / 手动输入）
4. 选择表（SQL 解析列表多选，已生成的表有标注；无解析信息时手动输入）
5. 确认覆盖与字段名格式

注：旧版本的「扫描 repository/ 目录」步骤仅在该目录存在时执行（兼容旧仓），新结构模板仓无此目录，交互来源以 SQL 解析与手动输入为主。

## 错误处理

- SQL 解析失败：检查语法
- 模块不存在：先 `mooth new-module <name>` 创建模块树
- 缺 `--module`：报错并提示
- 文件已存在：不覆盖并报错，报错里列出该文件与出路——确认后加 `--overwrite`
  （直接覆盖，不保留原文件；需要留存原文件请先手工备份），或手工合并

## 注意事项

1. 生成物使用 `gorm.io/gorm`；错误经 `gomooth/xerror` 包装
2. 多行 SQL（真实导出格式）逐行解析——单行紧凑 SQL 仅解析首字段
3. 生成的表名取单数（`products` → `product.go`；`boxes` → `box`）
4. 迁移自动登记（命令内闭环）：生成后自动改写 `modules/<m>/migrate.go`——解开
   model import 注释（首个表）并在 `tables` 的 NOTE 锚前追加
   `&model.<Table>{}: "<表注释>"`（取 DDL COMMENT）；`--overwrite` 重跑幂等，
   锚缺失报错给应插入行文本，migrate.go 缺失（非 new-module 产物）报错指路
