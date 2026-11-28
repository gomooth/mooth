# new-module / add-face 命令文档

给 [quick-server-template](https://github.com/gomooth/quick-server-template)（领域模块化单体结构，
`TEMPLATE_LAYOUT_V3`）生成领域模块与模块内资产。

## new-module：生成新领域模块

在模板仓 `modules/` 下生成整棵模块子树，并重生成模块清单 `modules/modules.go`
（清单由 mooth 独占维护，无人手工编辑）。

```bash
# 基本用法（缺省参数走交互式询问）
mooth new-module order --faces user,admin

# 指定 ecode 号段（缺省自动扫描分配下一空段）
mooth new-module approval --faces user,admin,job --ecode-start 7
```

### 参数

| 参数 | 说明 |
|------|------|
| `<name>` | 模块名：小写字母数字、字母开头（将成为包名与 `modules/<name>/` 目录名） |
| `--faces, -f` | 面集合（逗号分隔）：`user, admin, openapi, job, consumer`，至少一面 |
| `--ecode-start` | ecode 号段（千位）：`0`=自动分配，或显式 `5-9`（1xxx/3xxx/4xxx 为平台与通用码保留段） |

### 生成物解剖（spec §8）

- `<name>.go` / `facade.go` / `migrate.go`：模块根（Register 装配、跨模块只读契约、迁移登记）
- HTTP 面（user/admin/openapi）：`<face>/`（面壳 main.go + 域子包 router/controller）+ `internal/service/<face>/`（能力包）
- job 面：定时任务与命令登记在模块根 `Register()`
- consumer 面：`consumer/` 面根包平铺（引擎无关的处理器声明）
- `internal/{core,model,dao,cache,attr,filter,ecode}`：模块私有资产
- `langs/`（zh-CN/en-US）与 `README.md`（首部 `ecode: Nxxx` 号段声明）
- 重生成后的 `modules/modules.go`

### 号段自动分配

扫描 `modules/*/README.md` 的 `ecode: Nxxx` 声明取下一空段（5-9）。不猜：
存在无声明模块、同段重复或号段占满时报错，提示补声明或显式 `--ecode-start`。

## add-face：给既有模块补面

```bash
mooth add-face demo --face consumer
mooth add-face approval --face admin
```

补面会：渲染该面的文件（面壳 + 能力包）、在模块根 `Register()` 的 `NOTE` 锚前追加登记
（既有手改内容不重排）、同步重生成模块清单。模块不存在 / 面已存在 / 非法面名时报错退出。

## 模块内追加：add-consumer / add-producer / add-job / add-cmd

给既有模块按 **topic / 任务 / 命令粒度**追加资产（不重建模块树、不动模块清单）——
四命令全量用法见 [module-additions.md](./module-additions.md)。

## 模板仓侧配套

- 版本配套见模板仓 README「所需 mooth 版本」（`TEMPLATE_LAYOUT_V3`，两仓同步发版）
- 生成物必须过模板仓守护测试（`go test ./internal/archtest/`）——两仓漂移的兜底红线

## 与 gen-api / gen-repo 的衔接

模块创建后，用 gen-api 在面内生成业务域代码、gen-repo 从 SQL 生成五件套：

```bash
mooth gen-api -c user -m order -d product -e all      # modules/order/userapi/product/ + 能力包
mooth gen-repo -m order -s schema.sql -d platform -t products  # modules/order/internal/{model,dao,...}
```

gen-api 生成的域路由（`<domain>.Register`）需在面壳 `main.go` 的 `NOTE` 锚处 import + 手工调用挂载。
