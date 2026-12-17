package tmplinit

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/tmplup"
)

// cloneFixture 把合成模板仓 v0.1.0 克隆到全新目标目录（init 前半链形态）。
func cloneFixture(t *testing.T) string {
	t.Helper()
	up := buildTemplateRepo(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := Clone(target, up, "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	return target
}

// TestResetGit 剥离 .git 重立：sha 取剥离前 HEAD、新仓零提交、分支 main、文件原样。
func TestResetGit(t *testing.T) {
	target := cloneFixture(t)
	pre := gitHeadOf(t, target)

	sha, err := ResetGit(target)
	if err != nil {
		t.Fatal(err)
	}
	if sha != pre {
		t.Fatalf("基线锚应取剥离前 HEAD %s，got %s", pre, sha)
	}
	if out := gitOut(t, target, "symbolic-ref", "HEAD"); out != "refs/heads/main" {
		t.Fatalf("重立后应在 main 分支，got %q", out)
	}
	if out, err := runGit(target, "rev-parse", "HEAD"); err == nil {
		t.Fatalf("重立后不应有提交，got HEAD=%s", strings.TrimSpace(out))
	}
	if _, err := os.Stat(filepath.Join(target, ".mooth", "layout")); err != nil {
		t.Fatalf("工作树文件应原样在盘: %v", err)
	}
}

// TestSeedBaseline 基线三件：origin 写入、config 拷贝落盘不跟踪、单提交。
func TestSeedBaseline(t *testing.T) {
	setGitIdent(t) // 首提身份（实现不注入——真实用户环境语义）
	target := cloneFixture(t)
	sha, err := ResetGit(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := SeedBaseline(target, sha, "v0.1.0"); err != nil {
		t.Fatal(err)
	}

	// 1. .mooth/origin 写入且可读回
	o, found, err := tmplup.ReadOrigin(target)
	if err != nil || !found {
		t.Fatalf("origin 应写入: found=%v err=%v", found, err)
	}
	if o.SHA != sha || o.Ref != "v0.1.0" {
		t.Fatalf("origin = %+v，期望 {SHA: %s, Ref: v0.1.0}", o, sha)
	}

	// 2. config.toml：盘上有、与 example 逐字节相等、跟踪面无
	cfg := filepath.Join(target, "storage", "config", "config.toml")
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("config.toml 应在盘: %v", err)
	}
	example, _ := os.ReadFile(filepath.Join(target, "storage", "config", "config.example.toml"))
	if string(data) != string(example) {
		t.Fatal("config.toml 应与 example 逐字节相等")
	}
	ls := gitOut(t, target, "ls-files")
	if strings.Contains(ls, "config.toml") {
		t.Fatalf("config.toml 不应被跟踪:\n%s", ls)
	}
	for _, want := range []string{"config.example.toml", ".mooth/origin"} {
		if !strings.Contains(ls, want) {
			t.Fatalf("跟踪面缺 %s:\n%s", want, ls)
		}
	}

	// 3. 单提交、文案、工作树干净、零 remote
	if got := gitOut(t, target, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("应单提交，got %s", got)
	}
	if got := gitOut(t, target, "log", "--format=%s"); got != "chore: 初始化自 quick-server-template v0.1.0" {
		t.Fatalf("首提文案: %q", got)
	}
	if out := gitOut(t, target, "status", "--porcelain"); out != "" {
		t.Fatalf("首提后工作树应干净:\n%s", out)
	}
	if out := gitOut(t, target, "remote"); out != "" {
		t.Fatalf("应零 remote，got %q", out)
	}
}

// TestSeedBaseline_WritesDotenv 基线的本地起步 .env：盘上有、权限 0600、
// 首行注释与四键齐（SECRET 64 位十六进制 / ENCRYPTION_KEY 32 字节 std
// base64 / ADMIN_PASSWORD [A-Za-z0-9] ≥6 位 / QST_APP_ENV=local）、跟踪面
// 无（storage/.gitignore 白名单天然排除）且首提后工作树干净。
func TestSeedBaseline_WritesDotenv(t *testing.T) {
	setGitIdent(t)
	target := cloneFixture(t)
	sha, err := ResetGit(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := SeedBaseline(target, sha, "v0.1.0"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(target, "storage", "config", ".env")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf(".env 应在盘: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf(".env 权限应为 0600，got %o", perm)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "# 本地起步用，不入 git；管理员密码见 ADMIN_PASSWORD" {
		t.Fatalf(".env 首行注释不符:\n%s", content)
	}
	vals := map[string]string{}
	for _, ln := range lines[1:] {
		if ln == "" {
			continue
		}
		k, v, ok := strings.Cut(ln, "=")
		if !ok {
			t.Fatalf(".env 行应为 KEY=VALUE 形态: %q", ln)
		}
		vals[k] = v
	}
	for _, key := range []string{"SECRET", "ENCRYPTION_KEY", "ADMIN_PASSWORD", "QST_APP_ENV"} {
		if vals[key] == "" {
			t.Fatalf(".env 缺键 %s 或值为空:\n%s", key, content)
		}
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(vals["SECRET"]) {
		t.Fatalf("SECRET 应为 32 字节的 hex（64 个十六进制字符）: %q", vals["SECRET"])
	}
	if !regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`).MatchString(vals["ENCRYPTION_KEY"]) {
		t.Fatalf("ENCRYPTION_KEY 应为 32 字节的 std base64（openssl rand -base64 32 同形）: %q", vals["ENCRYPTION_KEY"])
	}
	if len(vals["ADMIN_PASSWORD"]) < 6 {
		t.Fatalf("ADMIN_PASSWORD 应 ≥6 位（低于此长度种子管理员会被跳过）: %q", vals["ADMIN_PASSWORD"])
	}
	for _, ch := range vals["ADMIN_PASSWORD"] {
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) {
			t.Fatalf("ADMIN_PASSWORD 应仅含 [A-Za-z0-9]: %q", vals["ADMIN_PASSWORD"])
		}
	}
	if vals["QST_APP_ENV"] != "local" {
		t.Fatalf("QST_APP_ENV 应为 local，got %q", vals["QST_APP_ENV"])
	}

	if ls := gitOut(t, target, "ls-files"); strings.Contains(ls, ".env") {
		t.Fatalf(".env 不应被跟踪:\n%s", ls)
	}
	if out := gitOut(t, target, "status", "--porcelain"); out != "" {
		t.Fatalf("首提后工作树应干净（.env 应被忽略而非待提交）:\n%s", out)
	}
}

// TestSeedBaselineStripsChangelog 模板 CHANGELOG.md 不随项目出生：首提前
// 剥离（跟踪面与磁盘都无）；模板本就无 CHANGELOG.md 时剥离步静默放行。
func TestSeedBaselineStripsChangelog(t *testing.T) {
	setGitIdent(t)

	t.Run("夹具含CHANGELOG", func(t *testing.T) {
		target := cloneFixture(t)
		if err := os.WriteFile(filepath.Join(target, "CHANGELOG.md"), []byte("# v0.1.0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sha, err := ResetGit(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := SeedBaseline(target, sha, "v0.1.0"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(target, "CHANGELOG.md")); !os.IsNotExist(err) {
			t.Fatal("CHANGELOG.md 应在首提前从磁盘剥离")
		}
		if ls := gitOut(t, target, "ls-files"); strings.Contains(ls, "CHANGELOG.md") {
			t.Fatalf("CHANGELOG.md 不应进首提跟踪面:\n%s", ls)
		}
	})

	t.Run("夹具无CHANGELOG", func(t *testing.T) {
		target := cloneFixture(t)
		sha, err := ResetGit(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := SeedBaseline(target, sha, "v0.1.0"); err != nil {
			t.Fatalf("模板无 CHANGELOG.md 时剥离步不应报错: %v", err)
		}
	})
}

// TestSeedBaselineNoExample 模板缺 example → 结构性报错（上游异常）。
func TestSeedBaselineNoExample(t *testing.T) {
	target := cloneFixture(t)
	if err := os.Remove(filepath.Join(target, "storage", "config", "config.example.toml")); err != nil {
		t.Fatal(err)
	}
	sha, err := ResetGit(target)
	if err != nil {
		t.Fatal(err)
	}
	err = SeedBaseline(target, sha, "v0.1.0")
	if err == nil || !strings.Contains(err.Error(), "上游异常") {
		t.Fatalf("缺 example 应报上游异常，got %v", err)
	}
}
