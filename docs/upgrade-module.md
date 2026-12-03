# upgrade-module：升级已装的市场成品模块

受守护的市场模块升级——树干净才自动执行，有本地修改永不静默动你的代码。
`add-module` 安装时落基线（版本 + 逐文件哈希 + 模型字段集快照，模块根
`.mooth-install`），`upgrade-module` 据此对拍。

安装旅程见 [add-module](./add-module.md)；装后配置与鉴权口径见模板仓
[docs/module-market.md](https://github.com/gomooth/quick-server-template/blob/main/docs/module-market.md)。

## 用法

```bash
# 升级到市场仓默认分支 HEAD（在模板仓根目录执行）
mooth upgrade-module rbac

# 升级到指定版本
mooth upgrade-module rbac --version v0.5.0

# 预演：只看会改什么，不写盘
mooth upgrade-module rbac --dry-run
```

## 升级流程

判脏（零网络，本地哈希对拍）→ 破坏性模型变更闸 → 特征闸与三方依赖
检测复跑 → 备份旧树 → remove+install 原子串联 → 配置段用户值回放 →
编译自检。任一步失败**恢复升级前状态**（树、配置、清单）——升级失败
不会留下半装态。

- **破坏性变更闸**：新版本若删除/改名模型字段、或改变既有字段的类型与
  tag（含 gorm 列名变更），升级拒绝——这类变更没有自动路径，须
  remove-module 后重装并自行迁移数据（宁严勿松：误报走人工路径，
  漏报会在运行时数据错位）
- **数据保全**：升级链不碰数据库文件——表数据天然保留，重启服务即
  AutoMigrate 幂等补列（旧行落零值）
- **配置值保留**：`[modules.<name>]` 里你已设置的键（如 `strict = false`）
  回放到新段；新版未声明的旧键列出警告、不写回
- **重复安装/同版**：已装版本与目标一致时报「已是该版本」幂等退出

## 本地修改的出路（工具永不静默动你的代码）

| 场景 | 出路 |
|---|---|
| 改了模块，想同时保留修改和升级 | `--merge`：git stash 桥接（stash → 干净升级 → stash pop 三方合并；冲突标记留在工作区，用你自己的 git 解决） |
| 改了模块，只要新版 | `--force`：显式放弃本地修改（已提交的修改在 git 历史里，可事后 cherry-pick 捞回） |
| 只要自己的版本 | 不升级——模块装进你的仓即归你所有 |

`--merge` 前提：装后有过 commit（stash 的合并基线才干净）；脏树拒绝的
输出会按你的 git 状态给出可照抄的命令序列。`--force` 与 `--merge`
互斥（放弃与保留不可同时成立）。

`--merge` 成功后 mooth 会把模块子树与清单暂存进 git index（stash pop
三方合并的前提条件）；不想要暂存态可 `git restore --staged <path>`
撤销——零 commit 写入，工作树内容不受影响。

## 升级后须知

1. 重启服务（AutoMigrate 补列）
2. 跑模块自举命令（如 `./main -mode=cmd -cmd.name=rbac:sync-permissions`
   ——新路由入库为权限点；新列语义回填可走自举命令扩展）
3. 建议提交一次——git 从第一天就是你的合并底座

## 旗标

| 旗标 | 语义 |
|---|---|
| `--version <tag>` | 远端 tag 取版（缺省=默认分支 HEAD） |
| `--merge` | git stash 桥接保留本地修改（与 `--force` 互斥） |
| `--force` | 显式放弃本地修改 |
| `--dry-run` | 预演：只输出变更摘要，不写盘 |
| `--remote <url>` | 市场仓远端地址（缺省=装时记录源，再缺省官方市场仓） |
| `--source <path>` | 本地市场仓 clone 路径（优先级最高——离线逃生门） |

存量安装（基线机制上线前装的）无基线——remove-module 后 add-module
重装一次即可获得。离线形态（非 git 本地目录源装出）同样无升级基线，
远端或 git clone 形态源重装即可。

## 排障

**升级中断（进程被杀）**：`modules/<name>` 缺失、仓根出现
`.mooth-upgrade-backup-<name>` 目录——把备份移回原位后重跑
`mooth regen-manifest` 修复清单，再重试升级；`upgrade-module` 入口
检测到该形态会给出同样的指引。
