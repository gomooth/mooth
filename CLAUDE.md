# CLAUDE.md - Mooth 项目协作指南

## 项目概述

Mooth 是一个 Go 语言编写的 CLI 工具，用于生成 [quick-server-template](https://github.com/gomooth/quick-server-template) 项目的代码模板。

## 项目结构

```
mooth/
├── cmd/                 # CLI 命令（动宾命名；逐命令用法见「核心功能」清单与 docs/）
├── internal/            # 内部包（包名与命令名解耦）
│   ├── genapi/          # API 生成核心逻辑
│   ├── genrepo/         # 仓库代码生成核心逻辑（含 schema 子包）
│   ├── newmod/          # 模块渲染/清单重生成/补面/五追加/退役（依赖扫描+删树）
│   ├── addmod/          # 成品模块安装器（克隆/特征闸/依赖检测/装时基线戳记）
│   ├── upmod/           # 市场模块升级编排（判脏/破坏闸/配置回放/本地修改三方合并）
│   ├── synthmarket/     # 合成市场仓构建器（e2e 夹具，非生产面）
│   ├── marketmod/       # 市场仓基线同步（元数据/四分类/git 操作/Sync+Check）
│   ├── engineenable/    # 引擎连带启用（go get + engines.go 注册块 + tidy + 配置段；归属登记与退役拆除）
│   ├── importfmt/       # import 归一（gofmt 超集 + 三段制重排）
│   ├── anchor/          # 锚点插入原语（newmod/engineenable 共享）
│   ├── preflight/       # 前置对拍（layout 版本）与编译收尾
│   └── golden/          # 模板仓结构快照一致性哨兵
├── main.go              # 程序入口
├── go.mod               # Go 模块定义
├── testdata/golden/     # golden fixture
├── docs/                # 命令文档（逐命令一册，链接见「核心功能」）
└── LICENSE.md           # MIT 许可证
```

## 核心功能

- [new-module](./docs/new-module.md) - 生成新领域模块（整棵子树 + 模块清单）
- [add-face](./docs/new-module.md) - 给既有模块补面
- [add-consumer](./docs/new-module.md) - 给既有模块追加消费者（topic 级，`--engine` 非 redis 时连带启用引擎接线）
- [add-producer](./docs/new-module.md) - 给既有模块追加生产者发送函数（topic 级）
- [add-job](./docs/new-module.md) - 给既有模块追加定时任务
- [add-cmd](./docs/new-module.md) - 给既有模块追加一次性命令
- [add-migration](./docs/module-additions.md) - 给既有模块追加具名版本化迁移（序号自动续）
- [remove-module](./docs/new-module.md) - 退役领域模块（AST 依赖扫描 + 删树 + 清单重生成）
- [regen-manifest](./docs/new-module.md) - 重生成模块装配清单（损坏/漂移修复，幂等）
- [add-module](./docs/add-module.md) - 从市场仓安装成品模块（克隆/特征闸/依赖检测/子树落位/配置段/清单接线）
- [sync-market](./docs/sync-market.md) - 推进市场仓基线至模板仓最新提交（维护侧；`--check` 漂移守护双报告）
- doctor - 一键体检（模板仓识别 / layout 版本对拍 / config 完整性 / 引擎接线一致性 / 编译；`--json` 机器读）
- [gen-api](./docs/gen-api.md) - 用于生成 `quick-server-template` 项目生成 API 代码
- [gen-repo](./docs/gen-repo.md) - 用于根据 SQL Schema 生成 `quick-server-template` 项目的数据库仓库 repository 代码


## 开发指南

### 代码风格

1. **Go 代码规范**：
   - 遵循 Go 官方代码风格
   - 使用 `gofmt` 格式化代码
   - 错误处理使用 `if err != nil` 模式

2. **项目特定约定**：
   - GO 模块文件存放在 templates 目录，并以 .go.tmpl 命名
   - 自动将单数转换为复数用于路由路径
   - 输出日志使用相对路径显示文件位置

### 交互式体验

用户重视交互式功能的易用性：

1. **提示信息**：应该直接显示在消息中，不要隐藏在帮助中
2. **文件路径**：输出时使用相对于当前工作目录的相对路径
3. **向后兼容**：确保命令行参数和交互式模式都能正常工作


## 依赖管理

项目使用 Go Modules 进行依赖管理：

```bash
# 添加新依赖
go get github.com/example/new-package

# 更新依赖
go mod tidy
```

当前主要依赖：
- `github.com/spf13/cobra`: CLI 框架
- `charm.land/huh/v2`: 交互式提示库（charmbracelet/huh v2 的 vanity 模块路径）

## 测试和验证

### 编译测试
```bash
# 编译项目
go build -o mooth .

# 运行测试
./mooth --help
./mooth gen-api --help
```

### 功能测试
```bash
# 测试交互式模式
./mooth gen-api

# 测试命令行模式
./mooth gen-api -c admin -m test -e all
```

## 贡献指南

1. **问题反馈**：在 GitHub Issues 中报告问题
2. **功能请求**：描述使用场景和预期行为
3. **代码提交**：遵循现有的代码风格和项目结构
4. **文档更新**：同步更新相关文档文件

## 常见任务

### 添加新功能
1. 在 `cmd/` 目录中添加新的子命令
2. 在 `internal/` 目录中实现核心逻辑
3. 更新 `cmd/root.go` 注册新命令
4. 添加相应的文档

### 修改模板
1. 编辑 `internal/genapi/templates/` 中的模板文件
2. 测试生成结果是否符合预期
3. 确保向后兼容性

### 优化用户体验
1. 改进交互式提示的清晰度
2. 优化输出信息的可读性
3. 添加有用的错误提示和帮助信息

## 故障排除

### 编译错误
```bash
# 清理并重新编译
go clean
go build -o mooth .
```

### 依赖问题
```bash
# 更新依赖
go mod tidy
go mod vendor
```

### 路径问题
确保在项目根目录下运行命令，或使用绝对路径。

---

*最后更新: 2026-04-13*