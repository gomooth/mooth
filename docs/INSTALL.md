# 安装和故障排除

## 快速开始

### 1. 安装工具

```bash
# 方法1: 使用go install安装
go install github.com/gomooth/mooth@latest

# 方法2: 从源码编译
git clone https://github.com/gomooth/mooth.git
cd mooth
go build -o mooth .
```

### 2. 验证安装

```bash
# 检查是否安装成功
which mooth
# 或
mooth --help
```


## 故障排除

### 问题: 命令未找到
```bash
# 确保GOPATH/bin在PATH中
echo $PATH | grep -q "$(go env GOPATH)/bin" || export PATH="$(go env GOPATH)/bin:$PATH"
```

### 问题: 依赖缺失
```bash
# 在项目目录中运行
go mod tidy
```

### 问题: 权限不足
```bash
# 给编译后的二进制文件执行权限
chmod +x mooth
```