package tmplinit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/gomooth/mooth/internal/preflight"
	"github.com/gomooth/mooth/internal/tmplup"
)

// Options init 选项。
type Options struct {
	Source string // 上游源（本地路径或 git URL；缺省官方模板仓）
	Tag    string // 钉版 tag（与 Branch 互斥）
	Branch string // 分支 HEAD（与 Tag 互斥）
	Out    io.Writer
	// Verify 编译自检钩子（cmd 层注入 preflight.BuildVerify；nil 跳过——
	// 测试替身形态）。失败属环境性：项目保留不清理。
	Verify func(repoRoot string) error
}

// Run init 总编排。失败二分：
//   - 结构性失败（克隆/仓重立/基线写入/layout 不配套）——清理 mooth 写入
//     内容后返回（不删用户预建目录本身）；
//   - 环境性失败（编译自检）——项目保留、错误带环境指引；
//   - 前置失败（身份/旗标/空目录闸）——零写盘即返。
func Run(dirArg string, opts Options) error {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Source == "" {
		opts.Source = tmplup.DefaultSource
	}

	// 1-2. 前置检查（零写盘）：git 身份 → 目标解析 → 空目录闸
	if err := CheckGitEnv(); err != nil {
		return err
	}
	target, needCreate, err := ResolveTarget(dirArg)
	if err != nil {
		return err
	}
	if !needCreate {
		if err := EmptyGate(target); err != nil {
			return err
		}
	}

	// 3. 版本锚解析
	ref, refLabel, err := ResolveRef(opts.Source, opts.Tag, opts.Branch)
	if err != nil {
		return err
	}

	// 4. 目标就绪（needCreate 建目录）+ 垃圾清扫（git clone 拒绝非空目录）
	if needCreate {
		if err := os.Mkdir(target, 0o755); err != nil {
			return fmt.Errorf("创建目标目录失败: %w", err)
		}
	}
	if err := SweepJunk(target); err != nil {
		return err
	}

	// 5-8. 克隆 → 仓重立 → layout 对拍 → 基线三件（结构性失败即清理）
	if err := Clone(target, opts.Source, ref); err != nil {
		cleanupTarget(target, needCreate)
		return err
	}
	sha, err := ResetGit(target)
	if err != nil {
		cleanupTarget(target, needCreate)
		return err
	}
	if warning, err := preflight.EnsureLayoutCompatible(target); err != nil {
		cleanupTarget(target, needCreate)
		return err
	} else if warning != "" {
		// 旧版方向：preflight 文案面向模板仓内场景（建议 git pull）——init
		// 出生的仓没有 remote，补 upgrade-template 跟进指引。
		fmt.Fprintf(opts.Out, "⚠️  %s\n   旧版模板可用 mooth upgrade-template 升级跟进（此仓尚未配置 remote，git pull 不适用）\n", warning)
	}
	if err := SeedBaseline(target, sha, refLabel); err != nil {
		cleanupTarget(target, needCreate)
		return err
	}

	// 9. 编译自检（环境性失败：项目保留）
	if opts.Verify != nil {
		if err := opts.Verify(target); err != nil {
			return fmt.Errorf("编译自检未过（项目已保留在 %s，不回滚）：若为依赖拉取失败，检查本机 GOPROXY/网络环境后可重跑 go build ./... 与 go vet ./...（静态检查）：%w", target, err)
		}
	}

	// 10. 收尾报告
	writeReport(opts.Out, target, refLabel)
	return nil
}

// cleanupTarget 结构性失败清理：只回收 mooth 写入的内容。needCreate（mooth
// 自建目录）整体删除；用户预建目录（cwd 形态 / 预建空目录）仅清空子条目、
// 目录本体保留。
func cleanupTarget(target string, needCreate bool) {
	if needCreate {
		_ = os.RemoveAll(target)
		return
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(target, e.Name()))
	}
}

// writeReport 收尾报告：就绪声明 + 下一步指引（remote 留白由使用者接入），
// 并说明管理员密码的落点、模板 CHANGELOG 的去向与项目说明/规则落点。
func writeReport(w io.Writer, target, refLabel string) {
	fmt.Fprintf(w, `✅ 项目就绪：%s（装自 quick-server-template %s）

下一步：
  cd %s
  docker compose up -d                       # 登录依赖 Redis（127.0.0.1:6379）
  make build && ./main
  管理员密码见 storage/config/.env 的 ADMIN_PASSWORD
  mooth new-module <名> --faces user,admin   # 第一个业务模块
  mooth doctor                               # 一键体检
  git remote add origin <你的仓库地址>       # remote 留白，由你接入
  CHANGELOG.md 不随项目出生——模板的发版说明经 mooth upgrade-template 报告展示；本项目要自己的变更记录就自建 CHANGELOG.md，升级永不触碰
  请改写 CLAUDE.md 的项目说明；项目专属规则放 .claude/rules/project/
`, target, refLabel, target)
}
