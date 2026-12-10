# gen-api - 生成 API 代码

在既有领域模块的面内生成业务域代码（动宾命名：`gen` + `api`）。产物落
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

- controller/router 落 `modules/<m>/<face>/<domain>/`（域目录，域内聚）
- service/request/response 落 `modules/<m>/internal/service/<face>/<domain>/`（能力包）
- 路由分组落 `modules/<m>/<face>/<domain>/router.go`（`package <domain>`，导出 `Register(gin.IRouter)`）

## 使用

```bash
# 模块 order 的用户面生成 product 业务域（全端点）
mooth gen-api -c user -m order -d product -e all

# 业务域缺省与模块同名（单模块单域起步）
mooth gen-api -c admin -m order -e write

# 只读端点
mooth gen-api -c user -m order -d product -e read

# 重跑前预演：只看将要写入与将会冲突的文件，不写盘
mooth gen-api -c user -m order -d product -e all --dry-run

# 确认后用生成结果覆盖内容不同的已有文件（覆盖前先备份原文件）
mooth gen-api -c user -m order -d product -e all --force
```

缺参数时进入交互式模式（面端口 / 模块树 / 端点逐项询问）。

## 参数

| 参数 | 缩写 | 必填 | 说明 |
|------|------|------|------|
| `--client` | `-c` | 是 | 面端口：`user` / `admin` / `openapi` |
| `--module` | `-m` | 是 | 目标模块树名（`modules/<m>`，须已由 `mooth new-module` 创建） |
| `--domain` | `-d` | 否 | 业务域（`modules/<m>/<face>/<domain>/`；缺省与模块同名） |
| `--endpoint` | `-e` | 否 | 端点类型（默认 `all`）：`all` / `read` / `write` |
| `--public` | | 否 | 挂公开组 public（缺省挂受保护组 protected，见「面壳自动挂载」） |
| `--force` | | 否 | 用生成结果覆盖内容不同的已有文件（覆盖前原文件先备份） |
| `--dry-run` | | 否 | 只列出将要写入与将会冲突的文件，不写入任何文件或目录 |

### 面端口选择

| 端口 | 面壳 | 服务对象 |
|------|------|---------|
| `user` | `userapi`（:8000） | 登录用户（JWT + 角色） |
| `admin` | `adminapi`（:8001） | 管理后台（ToB 运营） |
| `openapi` | `openapi`（:8002） | 第三方应用（AppID + 签名） |

### 端点类型

- `all`：分页、创建、详情、修改、删除
- `read`：分页、详情
- `write`：创建、修改、删除

## 生成的文件结构

`mooth gen-api -c user -m order -d product -e all` 生成：

```
modules/order/
├── userapi/
│   └── product/                 # 域目录（域内聚）
│       ├── router.go            # Register 路由分组（package product，导出）
│       └── controller.go        # Controller（薄：参数解析与响应封装）
└── internal/service/user/product/
    ├── service.go               # Service（能力包，导出）
    ├── request.go               # PaginateRequest / CreateRequest / ModifyRequest
    └── response.go              # entity（能力包私有）
```

## 重跑与覆盖保护

生成前逐个目标文件与磁盘现状比对：

- 文件不存在 → 写入；已存在且内容与生成结果相同 → 跳过（不重写）
- 已存在但内容与生成结果不同 → 默认**不覆盖**，拒绝先于任何写盘（本次零写盘），
  命令以非零退出码结束，并列出这些文件与两条出路：确认后加 `--force` 覆盖，
  或手工合并后重跑

- `--force`：被覆盖文件先复制到项目根 `.mooth-gen-backup/<YYYYMMDD-HHMMSS>/<原相对路径>`，
  再写入。每次覆盖各占一个时间戳目录；同一秒内再次覆盖时目录名追加 `-2`、`-3`，
  先前的备份不会被覆盖。备份目录**仅供找回**：不参与 `go build ./...`，确认后可
  删除；不要提交（`git add -A` 前先删除，或把 `.mooth-gen-backup/` 加入 `.gitignore`）
- `--dry-run`：打印「将要写入的文件」与「将会冲突的文件」两类清单，不创建任何
  文件或目录（错误码、词条与面壳挂载三项联动也不执行）。与 `--force` 同时给出时，
  冲突文件按「将覆盖」列出

交互式终端（stdin 为 TTY 且未加 `--no-interactive`）下不要求 `--force`：内容不同的
文件**逐个询问**是否覆盖——同意的先备份再覆盖，不同意的保持原样；有文件未获同意时
命令以非零退出码结束并列出这些文件。已同意写入的文件先落盘，此后出错仍照跑收尾
编译自检（已写入的文件可能与保留的手写文件不配套，自检结果如实打印）。非交互环境
（stdin 非 TTY 或 `--no-interactive`）不询问，缺 `--force` 即拒绝。

换参数重跑走同一规则：例如先以 `-e all` 生成、再以 `-e read` 重跑，端点集合缩小后
路由等文件与生成结果不同，不会被静默改写。

没有写入任何文件时（内容全部相同，或 `--dry-run`）不执行收尾编译自检。

## 面壳自动挂载（命令内闭环）

域产物落盘后自动改写面壳 `main.go`：追加 import 与 `product.Register(protected)`
调用（NOTE 锚注释块之后插入），改写后经 goimports 规范化。幂等——重跑检测到
已挂载即跳过，面壳手改内容零丢失。**默认挂受保护组 protected**（fail-secure：
V6 面壳自带 `protected := router.Group(facepath.Prefix("<端口>", "<模块>"), account.Facade.<Guard>()...)`，
域路由整体过 JWT/AppID 链）；显式公开端点用 `--public` 旗标挂**公开组 public**
（同模块命名空间、无 guard——V6 面壳自带；域 router 内部已 `Group("/<复数>")`，
路径如 `/user/order/products`，公开端点同持模块段不落端口根）；挂载后手工
调整分组（后续重跑不触碰手改形态）。域已挂载后带 `--public` 重跑不会改挂公开组，
输出写明 `--public 未生效`；需要公开访问请手工调整面壳中的挂载。

报错不猜：模块无该面（面壳 main.go 缺失）→ 指路 `mooth add-face`，零目录残留；
面壳 NOTE 锚缺失 → 给两行手工挂载示例；同包名冲突 → 指路手工别名挂载；
**旧形态面壳（public/protected 双组声明不完整：V5 缺公开组、V4 两者俱缺）
→ 硬报错给三行升级示例**（`--public` 同样触发——门禁是面壳形态检测，绝不
静默降级）。

openapi 面新域：完整签名鉴权已随 protected 组默认生效（`account.Facade.OpenapiAuth()`）；
凭证类端点（仅 AppID）域内经 `account.Facade.OpenapiAuthWithoutSign()` 显式组合。

## 可跑骨架

产物开箱全链路可跑（无 not implement 炸点）：controller 的 create/modify 在
bind 后即调 `in.Validate()`；`Validate()` 空实现 `return nil`（无字段=无校验的
合理默认，加字段后在函数体首行 TODO 填校验逻辑）；service 的 `First` 注释含
`xerror.WithXCode(ecode.<Title>NotFound)` 业务错误示范（码与词条由联动自动登记）。

## ecode/langs 联动（命令内闭环）

域产物落盘后自动登记联动资产（产物即教程——用户看到的第一处业务代码
就是「码 + 词条 + WithXCode」三件套的正确用法）：

- `internal/ecode/ecode.go`：追加 `var <Title>NotFound =
  xcode.NewWithMessage(<next>, "记录不存在")`，码号扫既有字面量码取 max+1；
  新码落在文件内最后一条错误码声明之后（主文件没有错误码时落 NOTE 锚后），
  文件内的码号自上而下按分配顺序递增
- `langs/*.json`：插词条 `<code>: "记录不存在"`（zh-*）/ `"record not found"`
  （其他语言），按键字典序写回、2 空格缩进——**glob 驱动，有几个语言文件写
  几个**（将来加 zh-HK 自动覆盖）

幂等与报错不猜（与号段分配同一哲学）：`<Title>NotFound` 已存在跳过追加（返回
既有码号）、词条键已存在跳过（不覆盖手写文案）；`ecode.go` 缺失 / NOTE 锚被
手删 / langs 目录缺失 / 码表无字面量码 → 报错指路（手工加码或补建），绝不
静默创建。NotFound 码**无条件追加**（不按 detail 端点裁剪）——码与词条互相
一致即满足 archtest 词条对拍守护，未引用的码是域 CRUD 的自然资产。

## 校验行为

- 面端口不在白名单 → 报错并列出合法值
- `--module` / `--domain` 为非法标识符（大写、连字符、数字开头等）→ 拒绝（与小写字母数字规则一致）
- `modules/<m>` 不存在 → 拒绝并提示先 `mooth new-module`
- `modules/<m>` 存在但无该面（面壳 `main.go` 缺失）→ 拒绝并提示先 `mooth add-face`，零目录残留
