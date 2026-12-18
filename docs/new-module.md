# new-module / add-face / 模块生命周期命令文档

给 [quick-server-template](https://github.com/gomooth/quick-server-template)（领域模块化单体结构，
`TEMPLATE_LAYOUT_V6`）生成领域模块与模块内资产，以及模块退役与装配清单修复。

## 通用行为（v0.2.0 起）

每条命令执行前置对拍仓根 `.mooth/layout`（版本漂移第一秒硬报错并给可粘贴重装指令
`go install github.com/gomooth/mooth@latest`，模板仓零改动）；产物写盘后收尾自动
依次执行 `go build ./...` 与 `go vet ./...`（失败不回滚、输出透传、
指路 `mooth doctor`）。静态检查会把测试文件一并编译，耗时取决于构建缓存：
缓存热时约 2 秒，构建之后的首次静态检查约 26 秒，缓存为空时可达数分钟。
缺参在非交互环境（stdin 非 TTY，如 CI/脚本/AI）直接报错并给出完整命令示例，
不进交互表单——脚本调用一律加 `--no-interactive`。排障第一步
`mooth doctor`（只读零写入，`--json` 供机器消费）。

## V3→V4

**TEMPLATE_LAYOUT_V3 旧形态模块**的迁移配方（模块根 `<name>.go`——现产物为 `module.go`，此节为存量模块迁移，三步纯机械）：

1. **Register/Release 方法化**：加私有 `type module struct{}`，两个函数改为它的
   接收器方法（函数体不动，`// NOTE:` 锚随方法体平移）。Release 需带 ctx 才满足
   `fwmod.IModule` 接口：

   ```go
   type module struct{}

   func (m *module) Register() {
       // ...原 Register 函数体不动...
   }

   func (m *module) Release(ctx context.Context) error {
       return nil
   }
   ```

2. **删自挂释放链行**：删掉 Register 尾部这两行——释放改由清单集中挂链
   （LIFO 语义与改造前逐模块自挂完全一致）：

   ```go
   // 模块资源释放挂进 global 释放链（LIFO）
   global.RegisterRelease(func(_ context.Context) error { return Release() })
   ```

3. **加 import 与模块实例标记**（清单唯一消费；缺任一相位方法即编译失败）：

   ```go
   fwmod "github.com/gomooth/framework/module"

   var Module fwmod.IModule = &module{}
   ```

三步之外两条连带清理（漏改会在配方自带的 `go build` 验证步编译失败）：

- **global import 孤儿**：删自挂释放链行后，模块根若无其他 `global.` 使用点（如
  account 的 dbPrecheck），连带删除该 import——先例：example 删、account 保留
- **既有测试裸调用点**：包内测试 `Register()` → `Module.Register()`；外部测试包
  `example.Register()` → `example.Module.Register()`（先例：migrate_test.go / example_test.go）

全部 V3 模块迁完后，经 `mooth new-module` / `mooth add-face`（任一触发清单重生成的
操作）重生成 `modules/modules.go`——V4 清单持有各模块 `Module` 实例，循环装配
Register、集中挂链 Release。清单为 mooth 独占维护文件，勿手改。完成后
`go build ./... && go test ./...` 验证。

**硬报错行为**：mooth 各命令（new-module / add-face / add-consumer / add-producer /
add-job / add-cmd）检测到 V3 形态模块即**拒绝操作**——检测判据：模块根包有
`Register` 函数/方法声明而无 `var Module` 标记即判 V3（含迁移半途误删标记行的情形），
报错点名模块并指向本节，**不静默清退**（静默清退会无声丢掉该模块的路由/任务/命令/
消费者登记）。非模块目录（两者皆无）不受影响。自动迁移命令 `mooth migrate` 为
对外开放前置项，现阶段配方级迁移。

## new-module：生成新领域模块

在模板仓 `modules/` 下生成整棵模块子树，并重生成模块清单 `modules/modules.go`
（清单由 mooth 独占维护，无人手工编辑）。

```bash
# 基本用法（缺省参数走交互式询问）
mooth new-module order --faces user,admin

# 指定 ecode 号段（缺省自动扫描分配下一空段）
mooth new-module approval --faces user,admin,job --ecode-start 13
```

### 参数

| 参数 | 说明 |
|------|------|
| `<name>` | 模块名：小写字母数字、字母开头（将成为包名与 `modules/<name>/` 目录名） |
| `--faces, -f` | 面集合（逗号分隔）：`user, admin, openapi, job, consumer`，至少一面 |
| `--ecode-start` | ecode 模块序号：`0`=自动分配，或显式 `11-99`（模块码五位制 11001-99999；10 段 10000-10999 为族平台码、6 位为市场模块码保留） |

### 生成物解剖

- `module.go` / `facade.go` / `migrate.go`：模块根（Register 装配、跨模块只读契约、迁移登记；`module_test.go` 随附范本测试。外部既有模块为 `<name>.go` 文件名——add* 命令双名定位兼容）
- HTTP 面（user/admin/openapi）：`<face>/`（面壳 main.go + 域子包 router/controller）+ `internal/service/<face>/`（能力包）
- job 面：定时任务与命令登记在模块根 `Register()`
- consumer 面：`consumer/` 面根包平铺（引擎无关的处理器声明）
- `internal/{core,model,dao,cache,attr,filter,ecode}`：模块私有资产
- `langs/`（zh-CN/en-US）与 `README.md`（首部 `ecode: NNxxx` 号段声明）
- `<模块>_test.go`：纯单测范本（RegisterAll 幂等 + Facade 单例；job 面断言骨架
  命令、consumer 面断言登记项）。**write-once 语义**：`add-face`/`add-consumer`
  不回写本文件——它是「教形态」的范本而非装配守护，克隆者在文件上手写扩展；
  面增量后对应断言不自动出现属预期（装配完整性由清单与 archtest 兜底）
- 重生成后的 `modules/modules.go`

### 号段自动分配

扫描 `modules/*/README.md` 的 `ecode: NNxxx` 声明取下一空段（两位模块序号 11-99）。不猜：
存在无声明模块、同段重复或号段占满时报错，提示补声明或显式 `--ecode-start`。
市场模块的六位号段声明不占自建号段、不影响本检查（六位且首位为 1 的市场段保留给
市场模块码，模块声明六位市场段时按跳过处理；其余六位声明仍报越界）。

## add-face：给既有模块补面

```bash
mooth add-face demo --face consumer
mooth add-face approval --face admin
```

补面会：渲染该面的文件（面壳 + 能力包）、在模块根 `Register()` 的 `NOTE` 锚前追加登记
（既有手改内容不重排）、同步重生成模块清单。模块不存在 / 面已存在 / 非法面名时报错退出。

## 模块内追加：add-consumer / add-producer / add-job / add-cmd / add-migration

给既有模块按 **topic / 任务 / 命令 / 迁移粒度**追加资产（不重建模块树、不动模块清单）——
五命令全量用法见 [module-additions.md](./module-additions.md)。

## 模块退役：remove-module

```bash
mooth remove-module order              # 预演后直接删（推荐先看预演）
mooth remove-module order --dry-run    # 只打印将执行的删除与引擎接线的处置，零写入
```

退役编排（每步失败即报错退出，绝不静默）：

1. **名字校验**：小写字母数字、字母开头（复用 new-module 规则，防路径穿越）
2. **存在性**：`modules/<name>` 不存在时报错列出现有模块；目录名精确匹配
   （大小写不一致即报不存在——macOS 大小写不敏感 FS 上 `os.Stat` 会误判的场景已防）
3. **引擎接线归属读取**：读 `.mooth/engines.toml`（见下文「引擎接线」）。
   文件读不懂（不是合法 TOML、含未知键）时报错退出，此时尚未删除任何东西
4. **外围依赖扫描**：AST 级解析全仓 .go 文件的 import（字符串/注释不误报；
   `modules/modules.go` 清单 import 全部模块是预期状态，不算依赖）。非零则
   **拒绝删除**并列出调用方文件——先解除引用再退役。`--dry-run` 只注明
   「实际执行将拒绝删除」并列依赖，不报错
5. **删除与重生成**：删 `modules/<name>/` 整树 → 重生成清单。rm 成功而清单
   重生成失败时如实报半途态（模块树已删除），修复入口即 `mooth regen-manifest`
6. **引擎接线处置**：见下文「引擎接线」

### 引擎接线

经 `add-consumer` / `add-producer --engine <引擎>` 连带启用的引擎接线，启用时会在
`.mooth/engines.toml` 登记「引擎 → 引入它的模块」。模块退役时据此处置：

- 退役模块是某引擎登记的**最后一个**使用方：拆除该引擎的接线，报告逐项写明拆了
  什么——`internal/server/queuer/engines.go` 里带 `// mooth:engine <引擎>` 标记的
  消费、生产两个注册块与 import 行、`storage/config/config.example.toml` 与
  `storage/config/config.toml` 的 `[consumer.<引擎>]`、`[producer.<引擎>]` 段，然后
  执行 `go mod tidy`（驱动依赖随之移除）
- 还有别的模块登记使用该引擎：接线保留，报告写明仍被哪些模块使用
- **待拆除的引擎定位不到注册块时不删模块**：`engines.go` 语法非法，或标记注释的
  下方不是该引擎的注册块（文件被手改）时，在删除模块之前报错退出，模块树、清单、
  归属与接线都不动；修正 `engines.go` 后重新执行。拆除进行到一半失败（写文件、
  `go mod tidy` 失败）时其余引擎照常处理，报告写出失败的引擎与手工步骤，命令以
  报错结束
- **没有归属记录的接线不拆**：手工接的、或旧版 mooth 启用的接线不在
  `.mooth/engines.toml` 里，mooth 无从知道还有没有模块在用，只在报告里列出这些
  引擎与手工拆除步骤。如需改为自动拆除，把使用它的模块手工登记进
  `.mooth/engines.toml`（`[<引擎>]` 表下的 `modules` 列表），并给 `engines.go` 里
  对应的注册块补上一行 `// mooth:engine <引擎>` 注释（紧贴注册块的上一行、独占
  一行）。归属表里若留有模块目录已不存在的登记（绕过 mooth 删除的残留），它们
  不算「仍被使用」——最后一个真实使用方退役时接线照常拆除，报告会提示清理
- **拆尾段的前提**：配置段删除以「启用前文件以空行收尾」为前提（启用把配置段
  追加在文件尾时，既有内容与追加段之间就是一个空行，拆除按同样的约定收尾）。
  手工改过的配置文件若不以空行收尾，拆掉末段后会多出一个空行（TOML 语义无影响）

`--dry-run` 把上述处置列为清单（将拆除的引擎、保留的引擎、不会自动拆除的接线、
定位不到注册块的引擎），不改任何文件。归属只认 `.mooth/engines.toml`，不从配置取值或模块代码推断；该文件由
mooth 独占维护，需随项目入库——归属记录丢失后，对应的接线不会再被自动拆除。

边界语义：

- **数据面不碰库**：AutoMigrate 只加不删，退役后已建表残留，自行 drop；
  ecode 号段随删除自动释放（README 声明随树消失，全扫描式分配天然支持）
- 模块自身是 V3 形态不校验（树都要删了）；剩余模块含 V3 时重生成环节报错
- 模板自带模块（account/example）无特殊保护——删不删是架构决策，真实依赖由扫描挡住

## 清单修复：regen-manifest

```bash
mooth regen-manifest
```

无参数。扫描 `modules/` 下全部 V4 模块，整文件重写 `modules/modules.go`
（幂等，任何时候可安全重跑）。适用：清单损坏、手工误编、merge 冲突、历史漂移。

- 输出前后对比：无模块增减报「清单已是最新」；有则列新增/移除模块名
- 检测到 V3 形态模块硬报错并给出迁移指引（与 new-module 同源）
- remove-module 删除后清单重生成失败时，本命令即修复入口——两命令互为救生索

## 模板仓侧配套

- 版本配套见模板仓 README「所需 mooth 版本」（`TEMPLATE_LAYOUT_V6`，两仓同步发版）
- 生成物必须过模板仓守护测试（`go test ./internal/archtest/`）——两仓漂移的兜底红线

## 与 gen-api / gen-repo 的衔接

模块创建后，用 gen-api 在面内生成业务域代码、gen-repo 从 SQL 生成五件套：

```bash
mooth gen-api -c user -m order -d product -e all      # modules/order/userapi/product/ + 能力包
mooth gen-repo -m order -s schema.sql -d platform -t products  # modules/order/internal/{model,dao,...}
```

gen-api 生成的域路由（`<domain>.Register`）需在面壳 `main.go` 的 `NOTE` 锚处 import + 手工调用挂载。
