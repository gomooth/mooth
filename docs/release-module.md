# release-module：发布市场模块新版本

把市场仓（如 [gomooth/modules](https://github.com/gomooth/modules)）里某模块的
当前内容发布为新版本：推进模块声明的 version、把变更记录的「未发布」节归档为
版本节、落一笔发布提交并打模块 tag（`rbac/v0.3.0` 形态）。发布后其他项目
`mooth add-module <name>` 缺省即装到这个新版本。

## 用法

```bash
# 在市场仓根目录执行（根下有 .mooth-market.toml 元数据）
mooth release-module rbac --bump minor           # 自动推导：patch/minor/major
mooth release-module rbac --version 1.0.0        # 显式目标版本
mooth release-module rbac --version 0.1.0 --dry-run   # 预演：只输出发布计划，零写盘
```

`--bump` 与 `--version` 必须且只能给其一；首个版本（模块还没有任何版本 tag）
必须用 `--version`。

## 旗标

| 旗标 | 语义 |
|------|------|
| `--bump patch\|minor\|major` | 变更分级，自动推导目标版本（与 `--version` 互斥） |
| `--version <X.Y.Z>` | 显式目标版本（须大于该模块已有全部版本；与 `--bump` 互斥） |
| `--dry-run` | 预演形态：跑完整校验链并输出发布计划，零写盘 |

tag 命名为 `<模块>/v<版本>`（如 `rbac/v0.1.0`），附注 message 自动留痕
「基线 = 模板仓@<短sha>」——记录这一版建立在哪份模板基线上。
**mooth 不代推送**：发布提交与 tag 都只落在本地，push 由你执行：

```bash
git push origin <分支名> && git push origin rbac/v0.3.0
```

## 校验清单

以下全部通过才写盘（预演同样跑完整条链），任一步失败即报错退出、零写盘：

1. 市场仓形态（根下有 `.mooth-market.toml`）且工作树干净
2. 模块在 `.mooth-index.toml` 目录索引中、且非出厂模块
3. 版本合法：目标版本大于已有全部版本；`--bump` 按变更分级推导
4. 子树自上一版 tag 以来确有变更（无变更报「已是最新发布版」，退出码 0）
5. 变更记录 `CHANGELOG.md` 的「未发布」节有至少一条条目
6. 模块声明的 version 未被手改（必须等于最新正式版，发布时由本命令推进）
7. 快照对拍：模型/枚举/错误码/路由四维破坏判定，破坏性变更须按分级规则升版（0.x 时代拒 patch、允许 minor/major；1.0 起只允许 major）
8. 锚自检 + `go mod tidy` + `go build` + `go test` 全绿
9. 新鲜度：市场仓落后上游时给出警告（不阻断），建议先 `sync-market`

## 变更记录纪律

发布要求模块 `CHANGELOG.md` 顶部有 `## 未发布` 节且至少一条条目，日常开发
先把变更写进「未发布」，发布时由命令归档为版本节：

```markdown
# 变更记录

## 未发布

### 变更

- 模型 Thing 新增 Extra 字段

## 0.2.0（2026-01-02）

### 变更

- ……
```

- 版本节格式 `## <版本>（<YYYY-MM-DD>）`，日期由发布命令自动写入
- 小节（`### 变更` 等）可选，按需增删
- **破坏性变更（删字段/改字段类型或 tag 等）必须显式标注**：在「未发布」
  节里加「### 破坏性变更」小节说明迁移方式；快照对拍发现破坏性变更而
  记录缺失该小节时，命令会提示补写
- 破坏性变更会强制升 major（0.x 时代至少升 minor）

## 与基线同步的配合

市场仓的模板基线落后上游时，发布出的模块 tag 会建立旧基线上。所以
**发布模块前先跑一次 `mooth sync-market`** 对齐基线，再发布；发布也会
在落后时给出警告提醒。

## 失败处置

- **写盘前任何一步失败**（校验链、写声明、归档变更记录、提交）：两文件
  自动写回原文并退出暂存区，报「未发布，已恢复原状」——现场干净，修复后
  重跑即可
- **提交成功而打 tag 失败**（如 tag 已存在、gpg 签名问题）：提交**不回退**，
  报错给出新提交短 sha 与两条补救命令（补打 `git tag -a <tag> <sha>` 或
  撤回 `git reset --hard HEAD~1`），由你裁决
- 预演形态（`--dry-run`）任何情况都不写盘

## 相关

- 发布前对齐基线：[sync-market](./sync-market.md)
- 使用侧安装/升级：[add-module](./add-module.md)、[upgrade-module](./upgrade-module.md)
