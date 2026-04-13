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

# 显示 apigen 子命令帮助
mooth apigen --help
```

### 子命令

- [apigen](./docs/apigen.md) - 生成API代码
- [repogen](./docs/repogen.md) - 生成数据库仓库代码 


## 开发

### 项目结构

```
.
├── cmd/              # CLI命令
│   ├── root.go      # 根命令
│   ├── apigen.go    # apigen子命令
│   └── repogen.go   # repogen子命令
├── internal/         # 内部包
│   ├── apigen/      # API生成器核心逻辑
│   │   ├── templates
│   │   └── generator.go
│   └── repogen/     # 仓库代码生成器核心逻辑
│       ├── schema/
│       ├── templates/
│       └── generator.go
├── main.go          # 程序入口
└── go.mod           # 依赖管理
```

### 添加新功能

1. 在 `cmd/` 目录下创建新的子命令文件
2. 在 `internal/` 目录下实现核心逻辑
3. 在 `cmd/root.go` 中注册新命令

