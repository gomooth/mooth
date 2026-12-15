package tmplinit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gomooth/mooth/internal/tmplup"
)

// ResetGit 剥离模板 .git 并重立为全新仓（分支 main）。返回值 headSHA 是
// 剥离前的上游 HEAD（tag 提交）——装自基线的权威锚，须在剥离前取。
func ResetGit(dir string) (headSHA string, err error) {
	shaOut, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("取上游 HEAD 失败: %w\n%s", err, shaOut)
	}
	headSHA = strings.TrimSpace(shaOut)
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		return "", fmt.Errorf("剥离模板 .git 失败: %w", err)
	}
	if out, err := runGit(dir, "init", "-q", "-b", "main"); err != nil {
		return "", fmt.Errorf("重立 git 仓失败: %w\n%s", err, out)
	}
	return headSHA, nil
}

// SeedBaseline 基线三件（init 声明写盘面之一）：
//  1. 写 .mooth/origin（TEMPLATE_REF <sha> <refLabel>，tmplup 契约复用）；
//  2. 拷 storage/config/config.example.toml → config.toml（本地配置，
//     storage/.gitignore 白名单面天然不跟踪——真实凭据防入库是模板既有约定）；
//  3. git add -A + 首提（含 .mooth/origin；不含 config.toml；首提前剥离
//     模板的 CHANGELOG.md——那是模板仓自己的发版说明，不随项目出生，
//     无此文件静默放行）。
func SeedBaseline(dir, headSHA, refLabel string) error {
	if err := tmplup.WriteOrigin(dir, tmplup.Origin{SHA: headSHA, Ref: refLabel}); err != nil {
		return fmt.Errorf("写装自记录失败: %w", err)
	}
	src := filepath.Join(dir, "storage", "config", "config.example.toml")
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("模板仓缺 storage/config/config.example.toml（上游异常）: %w", err)
	}
	dst := filepath.Join(dir, "storage", "config", "config.toml")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("写 config.toml 失败: %w", err)
	}
	// 模板 CHANGELOG.md 是模板仓自己的发版说明，首提前剥离（模板无此文件
	// 时静默放行；项目要自己的变更记录由使用者自建，升级永不触碰）。
	if err := os.Remove(filepath.Join(dir, "CHANGELOG.md")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("移除模板变更记录失败: %w", err)
	}
	if out, err := runGit(dir, "add", "-A"); err != nil {
		return fmt.Errorf("暂存失败: %w\n%s", err, out)
	}
	msg := fmt.Sprintf("chore: 初始化自 quick-server-template %s", refLabel)
	if out, err := runGit(dir, "commit", "-q", "-m", msg); err != nil {
		return fmt.Errorf("首次提交失败（若为身份缺位，先 git config user.name / user.email）: %w\n%s", err, out)
	}
	return nil
}
