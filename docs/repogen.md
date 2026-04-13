# repogen 命令文档

## 概述

`repogen` 命令是 Mooth 工具的一个子命令，用于根据 SQL Schema 生成 Go 项目的数据库仓库代码。它支持生成实体、DAO、缓存、过滤器和类型定义文件。

## 功能特性

1. **SQL 解析**: 支持解析 CREATE TABLE 语句，提取表结构信息
2. **多数据库支持**: 支持从 SQL 中解析多个数据库
3. **USE 语句解析**: 自动解析 `USE database_name;` 语句获取默认数据库
4. **交互式模式**: 当缺少必要参数时，进入交互式模式询问参数
5. **代码生成**: 为每个表生成完整的仓库代码
6. **文件格式化**: 自动使用 `gofmt` 格式化生成的 Go 代码

## 使用方式

### 命令行参数模式

```bash
# 使用 SQL 文件
mooth repogen --db=platform --sql=./schema.sql --table=user,order --overwrite

# 使用 SQL 内容
mooth repogen --db=platform --sql-content="CREATE TABLE user (...)" --table=user --overwrite

# 简写形式
mooth repogen -d platform -s ./schema.sql -t user,order --overwrite
```

### 交互式模式

当缺少必要参数时，自动进入交互式模式：

```bash
mooth repogen
```

交互式模式会引导您完成以下步骤：
1. 选择 SQL 输入方式（文件或直接输入）
2. 解析 SQL 内容，显示从SQL解析的数据库和表
3. 扫描repository目录，显示已存在的数据库和表
4. 选择要生成代码的数据库（可选：SQL解析的数据库、repository已存在的数据库、手动输入）
5. 选择要生成代码的表：
   - 如果数据库有SQL解析的表信息：从列表中选择（支持多选）
   - 如果数据库没有表信息：手动输入表名（多个用逗号分隔）
6. 确认是否覆盖已存在的文件

## 命令行参数

| 参数 | 简写 | 描述 | 必填 |
|------|------|------|------|
| `--db` | `-d` | 数据库名称（如: platform） | 是 |
| `--table` | `-t` | 表名（多个用逗号分隔） | 是* |
| `--sql` | `-s` | SQL Schema 文件路径 | 是* |
| `--sql-content` | | SQL Schema 内容（直接输入SQL文本） | 是* |
| `--overwrite` | | 是否覆盖已存在文件 | 否 |
| `--field-naming` | | 字段名格式: `upper-abbr`(OrderID) 或 `lower-abbr`(OrderId) | 否 |

*注：`--table`、`--sql`、`--sql-content` 至少需要提供一个。

## 生成的代码结构

对于数据库 `{dbName}`，代码将生成到 `repository/{dbName}/` 目录下：

```
repository/{dbName}/
├── {prefix}model/          # 实体文件目录
│   └── {table}.go         # 实体文件
├── {prefix}dao/           # DAO 文件目录
│   └── {table}.go        # DAO 文件
├── {prefix}cache/         # 缓存文件目录
│   └── {table}.go        # 缓存文件
├── {prefix}filter/        # 过滤器文件目录
│   └── {table}.go        # 过滤器文件
└── {prefix}attr/          # 类型定义文件目录（如果有枚举字段）
    └── {table}.go        # 类型定义文件
```

其中 `{prefix}` 是数据库名的首字母小写形式（如 `platform` → `p`）。

## SQL 格式支持

### 数据库名指定方式

1. **使用数据库前缀**:
   ```sql
   CREATE TABLE `platform`.`user` (...)
   ```

2. **使用 USE 语句**:
   ```sql
   USE `platform`;
   CREATE TABLE `user` (...)
   ```

3. **不指定数据库**（默认使用 `platform`）:
   ```sql
   CREATE TABLE `user` (...)
   ```

### 支持的数据类型

- 整数类型: `INT`, `BIGINT`, `TINYINT`, `SMALLINT`, `MEDIUMINT`
- 字符串类型: `VARCHAR`, `CHAR`, `TEXT`
- 日期时间类型: `DATETIME`, `TIMESTAMP`, `DATE`, `TIME`
- 数值类型: `DECIMAL`, `FLOAT`, `DOUBLE`
- 其他类型: `JSON`, `ENUM`, `BOOLEAN`

### 字段名格式

`repogen` 支持两种字段名格式，可以通过 `--field-naming` 参数指定：

#### 1. `upper-abbr` 格式（默认）
- 缩写词保持全大写
- 示例：
  - `order_id` → `OrderID`
  - `api_key` → `APIKey`
  - `user_url` → `UserURL`
  - `user_name` → `UserName`

#### 2. `lower-abbr` 格式
- 缩写词首字母大写，其余小写
- 示例：
  - `order_id` → `OrderId`
  - `api_key` → `ApiKey`
  - `user_url` → `UserUrl`
  - `user_name` → `UserName`

#### 支持的缩写词
- **ID 相关**: id, ids, uuid, guid
- **网络相关**: url, urls, api, apis, http, https, ip, mac
- **数据格式**: json, xml, html, css, js, sql
- **数据库**: db
- **其他**: ssl, tls, pdf, csv, txt

#### 使用方式
```bash
# 使用默认格式 (upper-abbr)
mooth repogen -d platform -s schema.sql --field-naming=upper-abbr

# 使用 lower-abbr 格式
mooth repogen -d platform -s schema.sql --field-naming=lower-abbr

# 交互式模式下会询问字段名格式
mooth repogen
```

## 示例

### 示例 1: 生成平台数据库代码

```bash
# 使用 SQL 文件（默认字段名格式）
mooth repogen -d platform -s ./main.sql -t user,order,product --overwrite

# 使用 SQL 内容（指定字段名格式）
mooth repogen -d platform --sql-content "CREATE TABLE \`user\` (...)" -t user --overwrite --field-naming=upper-abbr

# 使用 lower-abbr 字段名格式
mooth repogen -d platform -s ./main.sql -t user,order,product --overwrite --field-naming=lower-abbr
```

### 示例 2: 生成水费数据库代码

```bash
# main.sql 中包含 USE water_charge; 语句
mooth repogen -d water_charge -s ./main.sql -t payee_accounts,order_items --overwrite
```

### 示例 3: 交互式生成

```bash
# 进入交互式模式
mooth repogen
```

## 数据库选择功能

在交互式模式下，`repogen` 提供了灵活的数据库选择功能：

### 1. 数据库来源
- **SQL解析的数据库**: 从提供的SQL文件中解析出的数据库
- **Repository已存在的数据库**: 扫描 `repository/` 目录获取已生成的数据库
- **手动输入**: 用户可以手动输入数据库名

### 2. 选择流程
1. 系统会显示所有可用的数据库选项，并标注来源：
   - `数据库名 (SQL解析, 已有 N 个表)`
   - `数据库名 (已有 N 个表)` - 仅repository中存在
   - `数据库名` - 仅SQL解析中存在
   - `手动输入数据库名` - 手动输入选项

2. 用户可以选择：
   - 从列表中选择现有的数据库
   - 选择"手动输入数据库名"并输入新的数据库名

### 3. 表选择
根据数据库是否有SQL解析的表信息，表选择方式不同：
- **有表信息**: 从列表中选择（支持多选），已生成的表会标注"(已生成)"
- **无表信息**: 手动输入表名（多个用逗号分隔）

### 4. 使用场景
- **为新项目生成代码**: 提供SQL文件，选择SQL解析的数据库
- **为现有项目添加表**: 选择repository已存在的数据库，手动输入表名
- **创建新的数据库**: 手动输入数据库名和表名

## 错误处理

- **SQL 解析失败**: 检查 SQL 语法是否正确
- **数据库不存在**: 检查数据库名是否正确，或 SQL 中是否指定了数据库
- **表不存在**: 检查表名是否正确
- **文件已存在**: 使用 `--overwrite` 参数覆盖文件

## 注意事项

1. 生成的代码使用 `gorm.io/gorm` 作为 ORM 框架
2. `DECIMAL` 类型自动导入 `github.com/shopspring/decimal` 包
3. 枚举字段会自动生成类型定义文件
4. 默认数据库为 `platform`（当 SQL 中没有指定数据库时）
5. 建议在版本控制中忽略 `repository/` 目录，或将其作为生成代码的临时目录
6. 交互式模式下，数据库选择会合并SQL解析和repository已存在的数据库
7. 当选择repository已存在的数据库时，如果没有SQL表信息，需要手动输入表名
8. 手动输入的数据库名如果不存在于SQL或repository中，会创建空的表列表
9. `repository/shared` 目录会被自动过滤，因为它是共享数据目录而不是数据库目录
10. 字段名格式默认使用 `upper-abbr`（OrderID），符合项目规范
11. 支持常见缩写词处理，如 ID, URL, API, HTTP, JSON 等
12. 可以通过 `--field-naming` 参数指定字段名格式

## 更新日志

### v1.2.0 (2026-04-14)
- 新增字段名格式支持，解决 `order_id` 生成 `OrderId` 而不是 `OrderID` 的问题
- 添加 `--field-naming` 命令行参数，支持 `upper-abbr` 和 `lower-abbr` 两种格式
- 默认使用 `upper-abbr` 格式（OrderID），符合项目规范
- 支持常见缩写词处理：ID, URL, API, HTTP, JSON 等
- 交互式模式下添加字段名格式选择

### v1.1.1 (2026-04-14)
- 优化数据库选择过滤功能，自动过滤 `repository/shared` 目录
- 改进 repository 目录扫描逻辑，排除共享数据目录

### v1.1.0 (2026-04-14)
- 增强交互式模式数据库选择功能
- 支持从SQL解析的数据库、repository已存在的数据库、手动输入中选择
- 优化表选择逻辑：有表信息时从列表选择，无表信息时手动输入
- 改进用户界面，显示数据库来源和表状态

### v1.0.0 (2026-04-14)
- 初始版本发布
- 支持 SQL 解析和代码生成
- 支持交互式模式
- 支持 USE 语句解析
- 支持多数据库和多表生成

---

*最后更新: 2026-04-14*