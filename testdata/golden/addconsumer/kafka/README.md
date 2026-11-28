# demo 模块

ecode: 7xxx

Demo 领域模块（mooth new-module 生成，spec §8 模块解剖）。

## 消费者

- redis 引擎消费 `demo` topic（处理在 consumer/ 面根包）

## 解剖

- `internal/core` 领域引擎（被所有面与 facade 共用）
- `internal/service/<face>` 面的适配服务（能力包，互不依赖）
- `internal/{model,dao,cache,attr,filter}` 数据与查询资产（模块私有）
- `internal/ecode` 模块私有错误码（号段 7xxx）
- `langs/` 模块 i18n 文案
- `facade.go` 跨模块只读契约（唯一对外出口）
