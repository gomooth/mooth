# 模块内追加命令文档（add-consumer / add-producer / add-job / add-cmd / add-migration）

给 [quick-server-template](https://github.com/gomooth/quick-server-template)（领域模块化
单体结构，`TEMPLATE_LAYOUT_V6`）的**既有模块**按 topic / 任务 / 命令 / 迁移粒度追加资产
（不重建模块树、不动模块清单）。

## 通用行为（v0.2.0 起）

每条命令执行前置对拍仓根 `.mooth/layout`（版本漂移第一秒硬报错并给可粘贴重装指令
`go install github.com/gomooth/mooth@latest`，模板仓零改动）；产物写盘后收尾自动
依次执行 `go build ./...` 与 `go vet ./...`（失败不回滚、输出透传、
指路 `mooth doctor`）。静态检查会把测试文件一并编译，耗时取决于构建缓存：
缓存热时约 2 秒，构建之后的首次静态检查约 26 秒，缓存为空时可达数分钟。
缺参在非交互环境（stdin 非 TTY，如 CI/脚本/AI）直接报错并给出完整命令示例，
不进交互表单——脚本调用一律加 `--no-interactive`。排障第一步
`mooth doctor`（只读零写入，`--json` 供机器消费）。

五命令均要求模块已由 [new-module](./new-module.md) 创建（add-migration 另要求
`migrate.go` 在位），缺省参数走交互式询问。

## add-consumer：追加消费者

```bash
mooth add-consumer demo --topic demo.events
mooth add-consumer order --topic order.created --engine kafka --kafka-group order-recorder
```

| 参数 | 说明 |
|------|------|
| `<module>` | 目标模块名（`modules/` 下已存在） |
| `--topic` | 消费 topic：小写字母数字与 `. _ -`（如 `demo.events`） |
| `--engine` | 消费引擎：`redis`（缺省）/ `kafka` / `httpsqs` / `rabbitmq` |
| `--kafka-group` | kafka 消费者组（需 `--engine kafka`——名即规则，仅 kafka 有效） |

生成物：面 `consumer/<topic_snake>.go` 引擎无关 handler、`internal/core` 词汇表
topic 常量（已存在复用）、模块根 `Register()` 的 `RegisterConsumer` 登记
（`Engine/Topic/Group/Handle`，插消费者锚之前）。清单不受影响。

**`--engine` 连带启用**（非 redis 时）：模板仓若未接线该引擎，自动执行
`go get <mq-驱动仓>@固定版本` + `internal/server/queuer/engines.go` 注册块（消费与
生产两块，锚点插入）+ `go mod tidy` + `storage/config/config{.example,}.toml`
配置段。只接线不切引擎——`[consumer].engine` / `[producer].engine` 为部署决策，
需自行修改。参数校验（引擎名 / topic 字符集 / kafka-group 规则 / 模块存在）先于
接线执行——非法参数不会改写模板仓。

**归属登记**：连带启用与「引擎已接线、只是新模块也要用」两种情况，都会把当前
模块登记为该引擎接线的使用方——`.mooth/engines.toml` 记下
`[<引擎>]` 表下的 `modules = ["<模块>", …]`（已登记不重复），`engines.go` 里写入的
每个注册块上方带一行 `// mooth:engine <引擎>` 注释。使用某引擎的模块全部退役后，
[remove-module](./new-module.md#引擎接线) 自动拆除该引擎的接线；仍有模块在用则
接线保留。手工接线、或旧版 mooth 启用的接线没有归属记录，remove-module 不会
自动拆，只在报告里列出与手工步骤。

**钉版策略**：上面的「固定版本」取自 mooth 内置的引擎钉版表（kafka、httpsqs、
rabbitmq 各一个版本），同一版本的 mooth 写入 `go.mod` 的驱动版本恒定。mooth
发版前把钉版表对齐到各引擎的最新 tag；引擎在两次 mooth 发版之间又发了新版时，
钉版不是最新，属正常。`mooth doctor` 的引擎检查会比较 `go.mod` 里的驱动版本与
当前 mooth 的钉版，不一致时给出告警——仅提示，退出码不变（已接线的驱动照常
可用）。需要比钉版更新的驱动时，自行执行
`go get <mq-驱动仓>@<版本> && go mod tidy`，此后 doctor 提示与钉版不一致属预期。

幂等语义：handler 文件已存在即报错拒绝（不覆盖）；模块文件已引用
`core.Topic<Pascal>` 则跳过登记插入（不重复）。

## add-producer：追加生产者发送函数

```bash
mooth add-producer demo --topic demo.events
mooth add-producer order --topic order.created --engine kafka
```

参数同 add-consumer（无 `--kafka-group`）。生成物：`internal/core/producer.go` 薄发送
函数（`Publish<Pascal>(ctx, data)`）与词汇表 topic 常量（已存在复用）。生产端无
Register 登记——引擎选择归 `[producer]` 配置（显式必填）。`--engine` 连带启用同上
（含校验前移）。

幂等语义：发送函数已存在则跳过（幂等零写入）；词汇表常量已存在复用不重复。

## add-job：追加定时任务

```bash
mooth add-job demo --name demo.cleanup --spec "*/10 * * * *"
```

| 参数 | 说明 |
|------|------|
| `<module>` | 目标模块名 |
| `--name` | 任务名：`模块.动作`（小写字母数字与点、至少两段，如 `demo.cleanup`） |
| `--spec` | cron 调度表达式（非空即可，语法不强校验，运行期 crontab 报错兜底） |

生成物：`internal/core/<name_snake>.go` 任务函数（`Run<Pascal>(ctx)` 骨架，
TODO 待补业务）与 `Register()` 的 `RegisterJob` 登记（`Name/Spec/Run`，插任务锚之前）。

幂等语义：任务函数文件已存在即报错拒绝（零写入）；模块已有同名
`Name: "<name>"` 登记则跳过插入——此为**孤儿路径**，命令成功输出会附提示
「注意：模块已有同名登记（本次跳过插入），新生成的 Run 函数未被接线——请核验
既有登记的 Run 字段」。

## add-cmd：追加一次性命令

```bash
mooth add-cmd demo --name demo:export
```

| 参数 | 说明 |
|------|------|
| `<module>` | 目标模块名 |
| `--name` | 命令名：`模块:动作` 或 `模块-动作`（小写字母数字与 `: - _`，如 `demo:export` / `demo-simple`） |

生成物：`internal/core/<name_snake>.go` 命令体函数
（`Run<Pascal>(ctx, args)` 骨架，`-cmd.args` 以 map 透传）与 `Register()` 的
`RegisterCommand` 登记（`Name + Run` 闭包委托 core，插命令锚之前）。

幂等语义：命令体文件已存在即报错拒绝；模块已有同名登记则跳过插入——同 add-job
的**孤儿路径**，成功输出附同款提示（新生成的 Run 函数未被接线，请核验既有
登记的 Run 字段）。

## add-migration：追加具名版本化迁移

```bash
mooth add-migration <module> --name <说明> [--model <Struct>] [--comment <表注释>] [--checksum <值>] [--allow-template-module]
```

| 参数 | 说明 |
|------|------|
| `--name` | 说明段（snake_case，如 `add_status_index`）；全名 `NNNN_<module>_<说明>`，NNNN 按模块内既有具名迁移的最大序号自动续 |
| `--model` | 结构体名（须在 `modules/<m>/internal/model/*.go` 声明）：Up 体生成 `database.AutoMigrateWithComment` 真实体并解开 model import |
| `--comment` | 配合 `--model` 的表注释，缺省用结构体名 |
| `--checksum` | 缺省当日 `YYYYMMDD`；维护模板自带模块时显式传模板版本号 |
| `--allow-template-module` | 维护者路径：放行模板自带模块（account/audit/system） |

生成物（均在 `modules/<m>/migrate.go`，与 `modules/audit/migrate.go` 范本同形）：首条迁移把
`registerMigration` 改造为双轨——基线闭包原样保留，其后追加 `[]registry.Migration` 切片循环
（`Name/Up/DBConnect/Checksum`，`// NOTE: 新迁移在此登记` 锚）并补 `log/slog`、`gorm.io/gorm`
import；Up 函数追加文件尾（缺省骨架 `return database.ErrMigrationSkipped`：补齐业务前不记账、不执行；`--model` 为 AutoMigrate 体）。第二条起只插锚前 +
追加 Up 函数。

守卫（全部先于写盘）：模块缺 `migrate.go` → 指路 new-module；模板不含具名迁移能力（registry 无
`RegisterMigrationVersioned`）→ 指路 upgrade-template；模板自带模块缺省拒绝（所有权规则，见模板仓
`.claude/rules/versioned-migrations.md`「所有权」段）；市场模块（`.mooth-install.toml` /
`.mooth-module.toml` 在位）拒绝——其迁移回市场仓维护；同说明已登记 → 拒绝不续号（forward-only）；
全名跨模块重名 → 拒绝（登记名是账本记录主键）；Up 函数名冲突 → 拒绝。形态守卫分路径：
首条转换须基线登记行在位（new-module 产物形态）；切片循环已在位——含 audit 等纯具名形态——
只须 NOTE 追加锚在位（`--allow-template-module` 对范本模块 audit 同样可用）。

幂等：同说明重跑拒绝（不续号、不覆盖）；双轨改造只做一次（切片循环已在位即跳过）。
`--model` 的结构体未在基线 `tables` 登记时输出提示（基线登记归 gen-repo，命令不动基线 map）。

## 生成后收尾与验证

追加完成后的固定闭环（模板仓根执行）：

```bash
go build ./... && go test ./...   # 生成物必须过守护测试（archtest 等）
```

五命令产物无手工收尾步骤；add-migration 缺省骨架须补齐业务并删除哨兵行（`--model` 体可直接用）。

topic 常量与发送函数落 `internal/core`（依赖方向红线：业务包不 import 面），
handler 落面 `consumer/`（引擎无关）。运行形态见模板仓
`./main -mode=consumer` / `-mode=crontab` / `-mode=cmd -cmd.name=<name>`。

启用非 redis 引擎后，模板仓 queuer / example 两个「默认形态」锚测试会如预期变红
（默认收敛 redis-only 的守护语义）——不代表接线出错，详见模板仓
`.claude/skills/mooth/references/module-additions.md` 的验证闭环说明。

## 模板仓侧配套

- 版本配套见模板仓 README「所需 mooth 版本」（`TEMPLATE_LAYOUT_V6`，两仓同步发版）
- 生成物必须过模板仓守护测试（`go test ./internal/archtest/`）——两仓漂移的兜底红线
