# add-module：从市场仓安装成品模块

从市场仓（[gomooth/modules](https://github.com/gomooth/modules)，完整模板同构 clone）抽取
`modules/<name>` 子树安装到当前模板仓：子树落位（零 import 重写）→ 配置段追加 →
模块清单重生成。守卫/登录闸反转随模块 `Register` 注入位自动生效——安装器不触碰
任何既有模块文件。

安装旅程（装完配置、鉴权口径、数据权限范式）见模板仓
[docs/module-market.md](https://github.com/gomooth/quick-server-template/blob/main/docs/module-market.md)。

## 用法

```bash
# 默认拉市场仓最新（在模板仓根目录执行）
mooth add-module rbac

# 指定版本
mooth add-module rbac --version v0.4.0

# 离线/网络不稳：本地市场仓 clone 直通
mooth add-module rbac --source /path/to/modules-clone
```

装后三步：

1. 重启服务（装配新模块；首次启动自动建表+种子）
2. `./main -mode=cmd -cmd.name=rbac:sync-permissions`（同步路由权限点）
3. 管理面配角色与绑定（登录超管即持 super 角色）

## 旗标

| 旗标 | 语义 |
|------|------|
| `--remote <addr>` | 市场仓远端地址（缺省 `github.com/gomooth/modules`） |
| `--source <path>` | 本地市场仓 clone 路径（优先级最高——离线/开发态逃生门） |
| `--version <tag>` | 远端 tag 取版（如 `v0.4.0`；缺省=默认分支 HEAD） |
| `--no-interactive` | 禁止交互式询问（全局旗标，非交互环境缺参直接报错并给出完整命令示例） |

## 安装语义

- **特征闸**：模块根 `.mooth-module` 声明其所需能力锚（模板仓的注入位/接口），
  目标模板仓缺失即**拒绝安装**并给出升级指引——不会装出一个编译不过的工程
- **重复安装拒绝**：同模块已存在时不覆盖，先 `remove-module` 再装
- **失败回滚**：后续步骤（配置段/清单重生成）失败时回滚删除已落位子树
- **依赖检测**：模块引入的三方依赖若目标仓 go.mod 缺失，报错并指路 `go get`
  （不自动拉取）
- **配置段幂等追加**：`[modules.<name>]` 段已存在则跳过

## 排障

远端克隆失败、tag 取版 404、代理与 GOSUMDB 问题见
[INSTALL 故障排除](./INSTALL.md)。

## 相关

已装模块的升级见 [upgrade-module](./upgrade-module.md)（受守护升级：
本地修改检测、破坏性变更拒绝、失败恢复原状、配置值保留）。
