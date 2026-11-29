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

### 问题: 新 tag 推送后 go install 失败（sumdb/goproxy 索引延迟）

刚推送的 tag 在 goproxy.io / sumdb 的索引可能延迟数分钟，`go install ...@latest`
报 404 或校验失败属预期：

```bash
# 单次拉取绕过 sumdb 校验（仅本次，之后恢复正常）
GOSUMDB=off go install github.com/gomooth/mooth@latest
```

稍候重试常规安装即可。

### 问题: 版本漂移（模板仓与 mooth 不配套）

症状任一：生成命令**第一秒硬报错**「模板仓结构 TEMPLATE_LAYOUT_Vx 高于本 mooth
支持的 TEMPLATE_LAYOUT_Vy」；生成命令收尾报「产物已生成但未过编译」；模板仓守护
测试（archtest/门禁）红。

定位与处置：
```bash
# 在模板仓根执行体检（版本配套/config/引擎接线/编译一次看清）
mooth doctor

# mooth 旧于模板仓 → 重装
go install github.com/gomooth/mooth@latest

# 模板仓旧于 mooth → 更新模板
git pull
```

### 问题: 脚本/CI 里跑 mooth 挂死

交互式询问（huh 表单）需要终端应答，非交互环境（stdin 非 TTY）缺参会直接报错
并给出完整命令示例，不会挂死。脚本与 AI 调用建议显式加旗标（确定性）：

```bash
mooth new-module order --faces user,admin --no-interactive
```
