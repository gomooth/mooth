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

- [init](./docs/init.md) - 初始化新项目（克隆官方模板仓：git 重立 + 装自基线 + 配置拷贝 + 编译自检；指定目录或当前目录两形态，`--source` 离线）
- [new-module](./docs/new-module.md) - 生成新领域模块（整棵子树 + 模块清单）
- [add-face](./docs/new-module.md) - 给既有模块补面
- [add-consumer](./docs/module-additions.md) - 给既有模块追加消费者（topic 级，`--engine` 非 redis 时连带启用引擎接线）
- [add-producer](./docs/module-additions.md) - 给既有模块追加生产者发送函数（topic 级，`--engine` 连带启用同上）
- [add-job](./docs/module-additions.md) - 给既有模块追加定时任务
- [add-cmd](./docs/module-additions.md) - 给既有模块追加一次性命令
- [add-migration](./docs/module-additions.md) - 给既有模块追加具名版本化迁移（序号自动续，`--model` 生成 AutoMigrate 体）
- [gen-api](./docs/gen-api.md) - 生成API代码
- [gen-repo](./docs/gen-repo.md) - 生成数据库仓库代码
- doctor - 一键体检（模板仓识别 / layout 版本对拍 / config 完整性 / 引擎接线一致性 / 编译；`--json` 机器读）
- regen-manifest / remove-module - 模块清单重生成 / 模块退役
- [add-module](./docs/add-module.md) - 从市场仓安装成品模块（缺省装模块最新发布版；`--version` 选版本或 `HEAD`、`--source` 本地源；特征闸 + 依赖检测 + 失败回滚）
- [upgrade-module](./docs/upgrade-module.md) - 升级已装市场模块（缺省升到最新发布版；判脏 + 破坏性变更闸 + 失败恢复原状；本地修改出路 `--merge` / `--force`）
- [release-module](./docs/release-module.md) - 发布市场模块新版本（维护侧命令，在市场仓根执行；校验链全绿才写盘：推进声明版本 + 归档变更记录 + 提交 + 打模块 tag；`--dry-run` 预演）
- [sync-market](./docs/sync-market.md) - 推进市场仓基线至模板仓最新提交（维护侧命令，在市场仓根执行；`--check` 漂移守护、`--dry-run` 预演）
- upgrade-template - 升级模板平台至上游 tag（使用侧命令，在项目仓根执行；三方合并护本地修改、编译自检失败自动恢复；首跑对拍建基线，`--dry-run` 预演；使用指南见模板仓 docs/upgrade-template.md）

### 非交互安全

所有交互式询问的命令在**非交互环境**（stdin 非 TTY——CI / 脚本 / AI 调用）下缺参会直接
报错并给出完整可粘贴命令示例，不挂死；`--no-interactive` 全局旗标可显式禁止交互
（即使终端）。生成命令收尾自动依次跑 `go build ./...` 与 `go vet ./...` 自检
（产物保留不回滚，失败指路）。

### 版本配套

mooth 与 [quick-server-template](https://github.com/gomooth/quick-server-template)
**同版本配套发布**：模板仓的 `.mooth/layout`（机器可读标记）声明其结构版本，
mooth 每条生成命令执行前对拍——**漂移在第一秒硬报错**并给出重装指令，不再依赖
人工比对或「生成物必须过守护测试」兜底。`mooth doctor` 随时体检版本配套。

v0.8.2 起，`regen-manifest` 生成的装配清单使用 `global.RegisterModuleRelease`
（模块释放先于设施关闭的两级语义）；旧版 mooth 重新生成清单会把该行写回
`RegisterRelease`（编译兼容但语义回退）——模板仓守护测试
`TestModuleManifestUsesModuleLevelRelease` 红灯即提示升级 mooth。


## 开发

### 项目结构

```
.
├── cmd/              # CLI 命令（动宾命名；逐命令用法见「子命令」清单与 docs/）
├── internal/         # 内部包
│   ├── newmod/      # 模块渲染/清单重生成/补面/五追加/退役
│   ├── addmod/      # 成品模块安装器（克隆/特征闸/依赖检测/子树落位）
│   ├── marketmod/   # 市场仓基线同步（元数据/四分类/git 操作/Sync+Check）
│   ├── genapi/      # API 生成器核心逻辑
│   ├── genrepo/     # 仓库代码生成器核心逻辑（含 schema 子包）
│   ├── engineenable/ # 引擎连带启用（go get + engines.go 注册块 + tidy + 配置段；归属登记与退役拆除）
│   ├── importfmt/   # import 归一（gofmt 超集 + 三段制重排）
│   ├── anchor/      # 锚点插入原语（newmod/engineenable 共享）
│   ├── preflight/   # 前置对拍（layout 版本）与编译收尾
│   └── golden/      # 模板仓结构快照一致性哨兵
├── testdata/golden/ # golden fixture（模块快照 + 渲染定稿快照 + 五命令追加快照）
├── main.go          # 程序入口
└── go.mod           # 依赖管理
```

### 添加新功能

1. 在 `cmd/` 目录下创建新的子命令文件
2. 在 `internal/` 目录下实现核心逻辑
3. 在 `cmd/root.go` 中注册新命令

