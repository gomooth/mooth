# sync-market：市场仓基线同步

市场仓（如 [gomooth/modules](https://github.com/gomooth/modules)）是完整模板同构
clone：安装器从中抽取 `modules/<name>` 子树零重写落位，它同时兼任市场模块的
编译/测试地基。模板仓演进后，市场仓的基线会落后——`sync-market` 把基线推进
到模板仓任意提交，一条命令完成「同步 + 全量验证 + 提交」。

## 使用

```bash
# 在市场仓根目录执行（根下有 .mooth-market.toml 元数据）
mooth sync-market             # 推进至上游默认分支 HEAD
mooth sync-market --dry-run   # 预演：输出覆盖/删除/生成三类清单，零写盘
mooth sync-market --check     # 漂移守护（只读）：基线纪律对拍 + 落后报告

mooth sync-market --ref <分支或tag>    # 指定上游 ref（缺省=默认分支）
mooth sync-market --remote <url>       # 覆写上游远端（缺省取 .mooth-market.toml）
```

## 同步闭环

前置守卫（市场仓形态 + 工作树干净）→ 克隆上游 → 基线文件覆盖与删除 →
`modules/modules.go` 清单重生成 → `go mod tidy` + `go build` + `go test`
全量验证 → 锚自检（各模块 `.mooth-module` 的能力声明对拍自身树）→
**全绿才落一笔提交**（`feat(sync): 基线推进至 <短sha>`，同时推进
`.mooth-market.toml` 的 baseline）。

- 验证或锚自检失败：文件已落盘**保留现场**、不落提交——修复后重跑；或
  重置现场 `git clean -fd && git checkout -- .`（前者清未跟踪落盘、后者
  还原跟踪文件改动）后重跑
- 基线无变化：提示「已是该版本」退出，不产生空提交
- push 与打 tag 由你执行——发 tag 前先跑一次本命令，tag message 建议记
  「基线 = 模板仓@<短sha>」

## 漂移守护（--check）

双报告，只读、不要求工作树干净：

- **基线纪律对拍**（对 pin）：市场树的基线文件内容应与最近同步的基线完全
  一致——非零即市场侧手滑改了基线文件，**退出码非零**（可挂本地闸）
- **新鲜度**（对上游 HEAD）：落后提交数与变更文件清单——落后是待办不是
  违例，报告不红

## .mooth-market.toml 字段

市场仓根的元数据（本命令独占维护）。标准 TOML——**注释支持且保值**：
同步对 baseline 做行级替换（手术式重写），你写在文件里的注释与排版
原样保留：

```toml
# 市场自有路径——同步永不触碰；新增自有跟踪文件先进此清单
upstream = "https://github.com/gomooth/quick-server-template.git"
baseline = "<最近同步的模板仓完整 sha>"
overlay = [
    "README.md",
    "modules/rbac",  # 行尾注释同样保值
]
```

- `upstream`：上游模板仓远端
- `baseline`：最近一次同步的基线（同步时自动推进，勿手改）
- `overlay`：市场自有文件清单——**同步永不触碰**这些路径
- 解析为严格模式：非法 TOML、拼错的键（如 `overlays`）直接报错拒绝
  同步——键名拼错会让 overlay 保护静默失效，宁可严报

## overlay 维护纪律

市场仓新增自有跟踪文件（新模块、仓私有测试、README 改写）时，必须先把
路径（文件或目录前缀）加进 `overlay`，再提交——否则下次同步会把未声明的
基线命名空间文件视为模板仓已删除内容而清掉。`modules/` 下的模块树有硬
保护：overlay 清单损坏导致模块树落入删除集时，同步会**中止并报告**，
绝不静默删除。
