# add-module：从市场仓安装成品模块

从市场仓（[gomooth/modules](https://github.com/gomooth/modules)，完整模板同构 clone）抽取
`modules/<name>` 子树安装到当前模板仓：子树落位（零 import 重写）→ 配置段追加 →
模块清单重生成。守卫/登录闸反转随模块 `Register` 注入位自动生效——安装器不触碰
任何既有模块文件。

安装旅程（装完配置、鉴权口径、数据权限范式）见模板仓
[docs/module-market.md](https://github.com/gomooth/quick-server-template/blob/main/docs/module-market.md)。

## 用法

```bash
# 缺省装该模块的最新发布版（在模板仓根目录执行）
mooth add-module rbac

# 指定版本（三种写法等价：0.2.0 / v0.2.0 / rbac/v0.2.0）
mooth add-module rbac --version 0.2.0

# 装市场仓主干当前内容（模块尚无发布版时的唯一取法）
mooth add-module rbac --version HEAD

# 离线/网络不稳：本地市场仓 clone 直通（装其工作区当前内容，不分版本）
mooth add-module rbac --source /path/to/modules-clone

# 预演：校验并输出变更摘要，不写入
mooth add-module rbac --dry-run
```

装后三步：

1. 重启服务（装配新模块；首次启动自动建表+种子）
2. `./main -mode=cmd -cmd.name=rbac:sync-permissions`（同步路由权限点）
3. 管理面配角色与绑定（登录超管即持 super 角色）

## 旗标

| 旗标 | 语义 |
|------|------|
| `--remote <addr>` | 市场仓远端地址（缺省 `github.com/gomooth/modules`） |
| `--source <path>` | 本地市场仓 clone 路径（优先级最高——离线/开发态逃生门；装其工作区当前内容） |
| `--version <版本>` | 指定版本取装：`0.2.0` / `v0.2.0` / `rbac/v0.2.0` 三种写法等价；`HEAD` = 主干当前内容；缺省=该模块最新发布版（模块 tag） |
| `--dry-run` | 预演形态：门校验（源校验/特征闸/三方依赖/重复安装）照跑并输出安装计划，零写盘 |
| `--no-interactive` | 禁止交互式询问（全局旗标，非交互环境缺参直接报错并给出完整命令示例） |

## 安装语义

- **特征闸**：模块根 `.mooth-module` 声明其所需能力锚（模板仓的注入位/接口），
  目标模板仓缺失即**拒绝安装**并给出升级指引——不会装出一个编译不过的工程
- **重复安装拒绝**：同模块已存在时不覆盖，先 `remove-module` 再装
- **失败回滚**：后续步骤（配置段/清单重生成）失败时回滚删除已落位子树
- **依赖检测**：模块引入的三方依赖若目标仓 go.mod 缺失，报错并指路 `go get`
  （不自动拉取）
- **配置段幂等追加**：`[modules.<name>]` 段已存在则跳过
- **缺省最新发布版**：版本化取版——缺省装该模块自己的最新发布版 tag，不随
  市场仓主干漂移；模块尚无任何发布版时，缺省安装报错并指引
  `--version HEAD` 装主干当前内容（市场侧补发首个版本后即可恢复缺省行为，
  见 [release-module](./release-module.md)）
- **预演（`--dry-run`）**：门校验（源校验/特征闸/三方依赖/重复安装/目标检查）
  与实装同一道道过，全部通过后输出安装计划（安装源与取版、模块声明、校验
  结果、将复制的文件数与字节数、基线戳记、清单接线、配置段预告）零写盘；
  任一道门不过则与实装同错，输出为空

## 排障

远端克隆失败、tag 取版 404、代理与 GOSUMDB 问题见
[INSTALL 故障排除](./INSTALL.md)。

## 相关

已装模块的升级见 [upgrade-module](./upgrade-module.md)（受守护升级：
本地修改检测、破坏性变更拒绝、失败恢复原状、配置值保留）。
