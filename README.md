# Mooth - Go项目代码生成工具

Mooth 是一个用于生成 [quick-server-template](https://github.com/gomooth/quick-server-template) 项目代码的CLI工具。

## 安装

```bash
# 安装mooth工具
go install github.com/gomooth/mooth@latest

# 或者从源码编译
git clone https://github.com/gomooth/mooth.git
cd mooth
go build -o mooth .
```

更详细说明，请查阅 [安装和故障排除](./docs/INSTALL.md)

## 使用方法

### 基本命令

```bash
# 显示帮助信息
mooth --help

# 显示版本（含模板结构配套版本）
mooth --version

# 显示 gen-api 子命令帮助
mooth gen-api --help
```

### 子命令

- [new-module](./docs/new-module.md) - 生成新领域模块（整棵子树 + 模块清单）
- [add-face](./docs/new-module.md) - 给既有模块补面
- [add-consumer](./docs/module-additions.md) - 给既有模块追加消费者（topic 级，`--engine` 非 redis 时连带启用引擎接线）
- [add-producer](./docs/module-additions.md) - 给既有模块追加生产者发送函数（topic 级，`--engine` 连带启用同上）
- [add-job](./docs/module-additions.md) - 给既有模块追加定时任务
- [add-cmd](./docs/module-additions.md) - 给既有模块追加一次性命令
- [gen-api](./docs/gen-api.md) - 生成API代码
- [gen-repo](./docs/gen-repo.md) - 生成数据库仓库代码
- doctor - 一键体检（模板仓识别 / layout 版本对拍 / config 完整性 / 引擎接线一致性 / 编译；`--json` 机器读）
- regen-manifest / remove-module - 模块清单重生成 / 模块退役
- [add-module](./docs/add-module.md) - 从市场仓安装成品模块（默认拉最新；`--version` 选 tag、`--source` 本地源；特征闸 + 依赖检测 + 失败回滚）

### 非交互安全

所有交互式询问的命令在**非交互环境**（stdin 非 TTY——CI / 脚本 / AI 调用）下缺参会直接
报错并给出完整可粘贴命令示例，不挂死；`--no-interactive` 全局旗标可显式禁止交互
（即使终端）。生成命令收尾自动跑 `go build ./...` 自检（产物保留不回滚，失败指路）。

### 版本配套

mooth 与 [quick-server-template](https://github.com/gomooth/quick-server-template)
**同版本配套发布**：模板仓根的 `.mooth-layout`（机器可读标记）声明其结构版本，
mooth 每条生成命令执行前对拍——**漂移在第一秒硬报错**并给出重装指令，不再依赖
人工比对或「生成物必须过守护测试」兜底。`mooth doctor` 随时体检版本配套。


## 开发

### 项目结构

```
.
├── cmd/              # CLI命令
│   ├── root.go      # 根命令（含 --version 配套声明）
│   ├── genapi.go     # gen-api子命令
│   ├── genrepo.go    # gen-repo子命令
│   ├── newmodule.go # new-module子命令
│   ├── addface.go   # add-face子命令
│   ├── addconsumer.go # add-consumer子命令
│   ├── addproducer.go # add-producer子命令
│   ├── addjob.go    # add-job子命令
│   └── addcmd.go    # add-cmd子命令
├── internal/         # 内部包
│   ├── newmod/      # 模块渲染/清单重生成/补面/四追加命令核心逻辑
│   │   ├── templates/
│   │   ├── command.go / render.go / ecode.go
│   │   ├── manifest.go / addface.go / addfeature.go
│   │   ├── addconsumer.go / addproducer.go / addjob.go / addcmd.go
│   ├── engineenable/ # 引擎连带启用（go get + engines.go 注册块 + tidy + 配置段）
│   ├── golden/      # 模板仓结构快照一致性哨兵
│   ├── genapi/      # API生成器核心逻辑
│   │   ├── templates
│   │   └── generator.go
│   └── genrepo/     # 仓库代码生成器核心逻辑
│       ├── schema/
│       ├── templates/
│       └── generator.go
├── testdata/golden/ # golden fixture（模块快照 + 渲染定稿快照 + 四命令追加快照）
├── main.go          # 程序入口
└── go.mod           # 依赖管理
```

### 添加新功能

1. 在 `cmd/` 目录下创建新的子命令文件
2. 在 `internal/` 目录下实现核心逻辑
3. 在 `cmd/root.go` 中注册新命令

