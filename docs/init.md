# init：初始化模板项目

把官方模板仓（[gomooth/quick-server-template](https://github.com/gomooth/quick-server-template)）克隆成
可开发的 Go 项目，一条命令完成从零到可编译：

克隆（缺省最新 tag；结构标记 `.mooth/layout` 随模板树送达）→ 剥离模板 `.git`
并重立（分支 main）→ 写装自基线 `.mooth/origin`（首次 `upgrade-template`
直接走标准升级、无需确认）→
拷贝 `config.example.toml` 为 `config.toml`（本地配置，不入 git）→ 首次提交
→ 编译自检 → 下一步指引。

## 用法

```bash
# 指定目录：在当前目录下创建 ./server-api
mooth init server-api

# 当前目录（须为空）：cd 到空目录后执行
mkdir my-project && cd my-project && mooth init

# 钉版 / 走分支 / 离线
mooth init server-api --tag v0.4.0
mooth init server-api --branch main
mooth init server-api --source /path/to/quick-server-template
```

目标目录必须为空（容忍 `.DS_Store` 等 OS 垃圾，克隆前自动清扫）；git remote
不代设——首提后由你自己 `git remote add origin`。

## 旗标

| 旗标 | 说明 |
|---|---|
| `--source` | 上游模板源（本地路径或 git URL；缺省官方模板仓；离线/网络不稳时指向本地模板仓克隆） |
| `--tag` | 钉版 tag（缺省 = 最新 tag，语义版本序） |
| `--branch` | 走指定分支 HEAD（与 `--tag` 互斥） |

## 失败语义

- 前置失败（git 身份未配置 / 旗标互斥 / 目标目录非空）：零写盘直接报错；
- 结构性失败（克隆 / 基线写入 / 模板结构版本不配套）：自动清理 mooth 写入
  的内容（你预建的目录本体保留）；
- 编译失败（依赖拉取等环境问题）：项目保留、报错带 GOPROXY/网络指引，
  环境修复后可重跑 `go build ./...` 与 `go vet ./...`（静态检查会
  一并编译测试文件）。

模板结构版本不配套时（模板新于本 mooth）会硬报错并给重装指令——先
`go install github.com/gomooth/mooth@latest` 再重试，或 `--tag` 钉配套旧版。

## 初始化后做什么

1. `cd <目录> && docker compose up -d`（登录依赖 Redis，见模板仓 README）
2. `make build && ./main`
3. `mooth new-module <名> --faces user,admin` 起第一个业务模块（旅程见
   模板仓 docs/module-creation.md）
4. `mooth doctor` 一键体检
