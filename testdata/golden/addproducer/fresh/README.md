# demo 模块

ecode: 7xxx

Demo 领域模块（mooth new-module 生成，spec §8 模块解剖）。

## 任务与命令

- 定时任务：`demo.simple`（*/10 * * * *，业务入口 internal/core）
- 命令：`demo-simple`（-mode=cmd -cmd.name=demo-simple）

## 解剖

- `internal/core` 领域引擎（被所有面与 facade 共用）
- `internal/service/<face>` 面的适配服务（能力包，互不依赖）
- `internal/{model,dao,cache,attr,filter}` 数据与查询资产（模块私有）
- `internal/ecode` 模块私有错误码（号段 7xxx）
- `langs/` 模块 i18n 文案
- `facade.go` 跨模块只读契约（唯一对外出口）
