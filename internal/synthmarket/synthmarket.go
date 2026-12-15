// Package synthmarket 自包含合成市场仓构建器（e2e 夹具专用——非生产面，
// 无任何生产调用方）。安装/升级 e2e 共用：本地 git 仓自造模块 tag
// （rbac/v0.1.0、rbac/v0.2.0——版本化取版形态），模块声明带 version、
// 每版带 CHANGELOG——契约验证不依赖真实市场仓 tag 状态，对「仓历史
// 重整→tag 悬空」免疫。
package synthmarket

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// 合成模块源内容：最小可编译形态（fwmod.IModule 两方法 + 模型字段集 +
// service），声明标记与真实 rbac 同锚（特征闸对拍真模板锚点）。
const (
	ModuleGo = `package rbac

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

// Register 装配相位（合成模块零接线——生命周期协议最小实现）。
func (m *module) Register() {}

// Release 释放相位。
func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`

	ModelV1 = `package model

type Thing struct {
	ID   int64
	Name string
}
`

	ModelV2 = `package model

type Thing struct {
	ID     int64
	Name   string
	Remark string
}
`

	SvcV1 = "package rbac\n\nfunc Hello() string { return \"v1\" }\n"
	SvcV2 = "package rbac\n\nfunc Hello() string { return \"v2\" }\n"

	// notify 第二合成模块（静态：v1/v2 tag 间零变化——多模块共存/升级
	// 隔离夹具用）。
	NotifyModuleGo = `package notify

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

// Register 装配相位（合成模块零接线——生命周期协议最小实现）。
func (m *module) Register() {}

// Release 释放相位。
func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`

	NotifyModel = `package model

type Notice struct {
	ID    int64
	Title string
}
`

	NotifyMeta = `# 模块安装前置声明（零依赖模块——无 requires）
name = "notify"
`

	// 合成市场仓 .mooth/ 自留件（新布局形态）：布局标记、基线元数据
	// （overlay 登记市场自有件——release/cmd 发布夹具会以真 baseline
	// 重写）、目录索引、git 白名单（与 marketmod.gitignoreContent 同文
	// ——两处测试各自钉内容）。
	MoothLayoutContent = "TEMPLATE_LAYOUT_V6\n"

	MoothGitignoreContent = `*
!.gitignore
!layout
!index.toml
!market.toml
`

	MoothMarketTOML = `# 市场仓基线元数据（合成夹具——形态对拍真实市场仓）
upstream = ""
baseline = ""
overlay = [
    ".mooth/index.toml",  # 市场模块目录索引
    ".mooth/.gitignore",  # .mooth/ 自留件白名单
]
`
)

// rbacRequires rbac 模块声明的能力锚（与真实 rbac 同锚——特征闸对拍
// 真模板锚点；Declaration 按 name 注入）。
var rbacRequires = []string{
	"internal/registry/registry.go:func RegisterAdminRoleCheck",
	"internal/registry/registry.go:func RegisterAdminLoginGate",
	"internal/config/project.go:Extras map[string]interface{}",
}

// Declaration 模块安装前置声明内容：name 必带；requires 仅 rbac 注入
// （真实锚——特征闸对拍用）；version 为空则不写该键。
func Declaration(name, version string) string {
	var sb strings.Builder
	sb.WriteString("# 模块安装前置声明（安装器据此对拍目标模板仓——特征缺失即拒绝安装\n# 并给出升级指引，杜绝装完编译红）\n")
	sb.WriteString("name = \"" + name + "\"\n")
	if name == "rbac" {
		sb.WriteString("requires = [\n")
		for _, req := range rbacRequires {
			sb.WriteString("    \"" + req + "\",\n")
		}
		sb.WriteString("]\n")
	}
	if version != "" {
		sb.WriteString("version = \"" + version + "\"\n")
	}
	return sb.String()
}

// Changelog 模块变更记录的发布节文本：version 为空不生成版本节；
// unreleased 非空时在其上方生成「## 未发布」节（条目归 Changed 小节）。
// 输出不带文档标题，可多节拼接。
func Changelog(version, date string, unreleased []string) string {
	var sb strings.Builder
	if len(unreleased) > 0 {
		sb.WriteString("## 未发布\n\n### 变更\n\n")
		for _, item := range unreleased {
			sb.WriteString("- " + item + "\n")
		}
		sb.WriteString("\n")
	}
	if version != "" {
		sb.WriteString("## " + version)
		if date != "" {
			sb.WriteString("（" + date + "）")
		}
		sb.WriteString("\n\n### 变更\n\n- 版本 " + version + " 常规合成更新\n\n")
	}
	return sb.String()
}

// Commit dir 仓暂存全部并提交（免全局 git 配置）。
func Commit(dir, msg string) error {
	if err := git(dir, "add", "-A"); err != nil {
		return err
	}
	return git(dir, "-c", "user.name=mooth-e2e", "-c", "user.email=e2e@mooth.invalid",
		"commit", "-q", "-m", msg)
}

// Tag dir 仓打模块附注 tag：<name>/v<version>（版本号不带 v）。
func Tag(dir, name, version string) error {
	tag := name + "/v" + version
	return git(dir, "-c", "user.name=mooth-e2e", "-c", "user.email=e2e@mooth.invalid",
		"tag", "-a", tag, "-m", name+" "+version)
}

// git dir 仓内执行 git 命令（禁终端提示——夹具仓无远端鉴权形态）。
func git(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w\n%s", args, err, out)
	}
	return nil
}

// changelogFile 合成 rbac 的变更记录全文（标题 + 两版发布节）。
func changelogFile() string {
	return "# 变更记录\n\n" +
		Changelog("0.2.0", "2026-01-02", nil) +
		Changelog("0.1.0", "2026-01-01", nil)
}

// indexTOML 合成市场仓目录索引（与双模块树全等——list 对拍零漂移基态；
// 版本事实由各模块自己的 tag 承载，索引不带 version 键）。
const indexTOML = `# 市场模块目录索引
[[module]]
name = "rbac"
description = "合成：权限模型演进模块"
ecode_segment = "101000-101999"
factory = false

[[module]]
name = "notify"
description = "合成：零依赖静态模块"
ecode_segment = "102000-102999"
factory = false
`

// Build 在 dir 下构建合成市场仓（新布局：.mooth/ 自留四件 layout/
// index.toml/market.toml/.gitignore）：0.1.0 提交（rbac+notify 声明带
// version = "0.1.0"）打模块 tag rbac/v0.1.0、notify/v0.1.0；0.2.0 变更
// （模型加字段 + service 改行 + 声明与 CHANGELOG 演进）提交打 tag
// rbac/v0.2.0。HEAD 停在 0.2.0 提交。返回仓路径。
func Build(dir string) (string, error) {
	write := func(rel, content string) error {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(content), 0o644)
	}

	for rel, content := range map[string]string{
		"modules/rbac/module.go":                  ModuleGo,
		"modules/rbac/.mooth-module.toml":         Declaration("rbac", "0.1.0"),
		"modules/rbac/internal/model/thing.go":    ModelV1,
		"modules/rbac/service.go":                 SvcV1,
		"modules/rbac/CHANGELOG.md":               "# 变更记录\n\n" + Changelog("0.1.0", "2026-01-01", nil),
		"modules/notify/module.go":                NotifyModuleGo,
		"modules/notify/.mooth-module.toml":       Declaration("notify", "0.1.0"),
		"modules/notify/internal/model/notice.go": NotifyModel,
		"modules/modules.go":                      "package modules\n",
		".mooth/layout":                           MoothLayoutContent,
		".mooth/index.toml":                       indexTOML,
		".mooth/market.toml":                      MoothMarketTOML,
		".mooth/.gitignore":                       MoothGitignoreContent,
	} {
		if err := write(rel, content); err != nil {
			return "", err
		}
	}
	if err := git(dir, "init", "-q"); err != nil {
		return "", err
	}
	// 关闭 git 自动维护（后台 gc / commit-graph）：命令进程都同步 Wait，
	// 唯一的异步写者是 commit 内部触发的后台维护——它会在用例返回、临时
	// 目录清理之后仍写 .git/objects，偶发 "directory not empty" 清理竞态。
	for _, cfg := range [][2]string{{"gc.auto", "0"}, {"maintenance.auto", "false"}} {
		if err := git(dir, "config", cfg[0], cfg[1]); err != nil {
			return "", err
		}
	}
	if err := Commit(dir, "0.1.0"); err != nil {
		return "", err
	}
	if err := Tag(dir, "rbac", "0.1.0"); err != nil {
		return "", err
	}
	if err := Tag(dir, "notify", "0.1.0"); err != nil {
		return "", err
	}

	// 0.2.0：模型加字段 + service 改行 + 声明与变更记录演进（notify 静态不动）
	if err := write("modules/rbac/internal/model/thing.go", ModelV2); err != nil {
		return "", err
	}
	if err := write("modules/rbac/service.go", SvcV2); err != nil {
		return "", err
	}
	if err := write("modules/rbac/.mooth-module.toml", Declaration("rbac", "0.2.0")); err != nil {
		return "", err
	}
	if err := write("modules/rbac/CHANGELOG.md", changelogFile()); err != nil {
		return "", err
	}
	if err := Commit(dir, "0.2.0"); err != nil {
		return "", err
	}
	if err := Tag(dir, "rbac", "0.2.0"); err != nil {
		return "", err
	}
	return dir, nil
}
