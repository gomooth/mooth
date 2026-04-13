# CLAUDE.md - Mooth 项目协作指南

## 项目概述

Mooth 是一个 Go 语言编写的 CLI 工具，用于生成 Go 项目的 API 代码模板。主要功能是生成基于 Gin 框架的 RESTful API 代码，包括控制器、服务层、请求/响应结构体和路由文件。

## 项目结构

```
mooth/
├── cmd/
│   ├── root.go          # 根命令定义
│   └── apigen.go        # apigen 子命令实现
├── internal/
│   └── apigen/
│       ├── generator.go # API 生成核心逻辑
│       └── templates/   # 代码模板文件
├── main.go              # 程序入口
├── go.mod               # Go 模块定义
├── docs/
│   ├── apigen.md        # apigen 命令文档
│   └── INSTALL.md       # 安装和使用说明
└── LICENSE.md           # MIT 许可证
```

## 核心功能

### apigen 命令

生成 API 代码模板，支持以下特性：

1. **客户端类型**：
   - `admin`: 管理员端 API
   - `user`: 用户端 API

2. **端点类型**：
   - `all`: 所有端点（分页、创建、详情、修改、删除）
   - `read`: 只读端点（分页、详情）
   - `write`: 只写端点（创建、修改、删除）

3. **生成的文件**：
   - `controller.go`: 控制器层
   - `service.go`: 服务层接口和实现
   - `request.go`: 请求结构体
   - `response.go`: 响应结构体
   - `route.go`: 路由注册

### 使用方式

```bash
# 命令行参数模式
mooth apigen --client=admin --module=product --endpoint=all
mooth apigen -c user -m order -e read

# 交互式模式（当缺少必填参数时）
mooth apigen
```

## 开发指南

### 代码风格

1. **Go 代码规范**：
   - 遵循 Go 官方代码风格
   - 使用 `gofmt` 格式化代码
   - 错误处理使用 `if err != nil` 模式

2. **项目特定约定**：
   - 模块名称使用小写单数形式（如 `product`, `order`）
   - 自动将单数转换为复数用于路由路径
   - 输出日志使用相对路径显示文件位置

### 交互式体验

用户重视交互式功能的易用性：

1. **提示信息**：应该直接显示在消息中，不要隐藏在帮助中
2. **文件路径**：输出时使用相对于当前工作目录的相对路径
3. **向后兼容**：确保命令行参数和交互式模式都能正常工作

### 模板系统

模板文件位于 `internal/apigen/templates/` 目录：
- `controller.go.tmpl`: 控制器模板
- `service.go.tmpl`: 服务层模板
- `request.go.tmpl`: 请求结构体模板
- `response.go.tmpl`: 响应结构体模板
- `route.go.tmpl`: 路由模板

修改模板时注意保持与现有生成逻辑的兼容性。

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
- `github.com/AlecAivazis/survey/v2`: 交互式提示库

## 测试和验证

### 编译测试
```bash
# 编译项目
go build -o mooth .

# 运行测试
./mooth --help
./mooth apigen --help
```

### 功能测试
```bash
# 测试交互式模式
./mooth apigen

# 测试命令行模式
./mooth apigen -c admin -m test -e all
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
1. 编辑 `internal/apigen/templates/` 中的模板文件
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