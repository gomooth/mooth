package tmplinit

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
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

// SeedBaseline 基线四件（init 声明写盘面之一）：
//  1. 写 .mooth/origin（TEMPLATE_REF <sha> <refLabel>，tmplup 契约复用）；
//  2. 拷 storage/config/config.example.toml → config.toml（本地配置，
//     storage/.gitignore 白名单面天然不跟踪——真实凭据防入库是模板既有约定）；
//  3. 写 storage/config/.env（随机密钥与管理员密码，本地起步：config.toml
//     的 ${SECRET} 等变量引用由此取值，白名单面同样不跟踪）；
//  4. git add -A + 首提（含 .mooth/origin；不含 config.toml 与 .env；首提前
//     剥离模板的 CHANGELOG.md——那是模板仓自己的发版说明，不随项目出生，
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
	if err := writeDotenv(dir); err != nil {
		return err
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

// writeDotenv 写本地起步文件 storage/config/.env（权限 0600）：随机 JWT
// 密钥、加密密钥与管理员密码，config.toml 的 ${SECRET} 等变量引用由此取
// 值——config.toml 不带真实凭据出生，密钥也不入 git（storage/.gitignore
// 白名单不含 .env）。
func writeDotenv(dir string) error {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return fmt.Errorf("生成 SECRET 失败: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("生成 ENCRYPTION_KEY 失败: %w", err)
	}
	const charset = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	pw := make([]byte, 12)
	for i := range pw {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			return fmt.Errorf("生成 ADMIN_PASSWORD 失败: %w", err)
		}
		pw[i] = charset[n.Int64()]
	}
	content := "# 本地起步用，不入 git；管理员密码见 ADMIN_PASSWORD\n" +
		"SECRET=" + hex.EncodeToString(secret) + "\n" +
		"ENCRYPTION_KEY=" + base64.StdEncoding.EncodeToString(key) + "\n" +
		"ADMIN_PASSWORD=" + string(pw) + "\n" +
		"QST_APP_ENV=local\n"
	dst := filepath.Join(dir, "storage", "config", ".env")
	if err := os.WriteFile(dst, []byte(content), 0o600); err != nil {
		return fmt.Errorf("写 .env 失败: %w", err)
	}
	return nil
}
