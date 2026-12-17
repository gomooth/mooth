package tmplinit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/tmplup"
)

// okVerify 编译自检替身（成功形态）。
func okVerify(string) error { return nil }

// runIn 在 work 下执行 Run（t.Chdir 两形态都以 cwd 为基准）。
func runIn(t *testing.T, work string, dirArg string, opts Options) (string, error) {
	t.Helper()
	t.Chdir(work)
	var buf bytes.Buffer
	if opts.Out == nil {
		opts.Out = &buf
	}
	err := Run(dirArg, opts)
	return buf.String(), err
}

// assertBornRepo 全链产物断言（origin / config 不跟踪 / 单提交 / 分支 / 零 remote / 干净树）。
func assertBornRepo(t *testing.T, target, ref string) {
	t.Helper()
	o, found, err := tmplup.ReadOrigin(target)
	if err != nil || !found || o.Ref != ref {
		t.Fatalf("origin 应为 %s 基线: %+v found=%v err=%v", ref, o, found, err)
	}
	ls := gitOut(t, target, "ls-files")
	if strings.Contains(ls, "config.toml") {
		t.Fatalf("config.toml 不应被跟踪:\n%s", ls)
	}
	if _, err := os.Stat(filepath.Join(target, "storage", "config", "config.toml")); err != nil {
		t.Fatalf("config.toml 应在盘: %v", err)
	}
	if got := gitOut(t, target, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("应单提交，got %s", got)
	}
	if out := gitOut(t, target, "symbolic-ref", "--short", "HEAD"); out != "main" {
		t.Fatalf("应在 main 分支，got %q", out)
	}
	if out := gitOut(t, target, "remote"); out != "" {
		t.Fatalf("应零 remote，got %q", out)
	}
	if out := gitOut(t, target, "status", "--porcelain"); out != "" {
		t.Fatalf("首提后工作树应干净:\n%s", out)
	}
}

// TestInitReportMentionsChangelogAndProjectFiles 收尾报告钉三行：管理员
// 密码落点、CHANGELOG 去向说明与项目说明/规则落点（spec §5.4）。
func TestInitReportMentionsChangelogAndProjectFiles(t *testing.T) {
	var buf bytes.Buffer
	writeReport(&buf, "server-api", "v0.1.0")

	for _, want := range []string{
		"管理员密码见 storage/config/.env 的 ADMIN_PASSWORD",
		"CHANGELOG.md 不随项目出生——模板的发版说明经 mooth upgrade-template 报告展示；本项目要自己的变更记录就自建 CHANGELOG.md，升级永不触碰",
		"请改写 CLAUDE.md 的项目说明；项目专属规则放 .claude/rules/project/",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("报告缺 %q:\n%s", want, buf.String())
		}
	}
}

// TestRunDirForm 指定目录形态全链：产物 + 报告 + 树内容对拍。
func TestRunDirForm(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()

	report, err := runIn(t, work, "app", Options{Source: up, Verify: okVerify})
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(work, "app")
	assertBornRepo(t, target, "v0.1.0")
	// 树内容与 tag 树逐文件对拍（fixture 全文件）
	for _, rel := range []string{
		".mooth/layout", "go.mod", "internal/a.go", "storage/.gitignore",
		"storage/config/config.example.toml", "modules/account/module.go",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("树缺 %s: %v", rel, err)
		}
	}
	// 报告钉串
	for _, want := range []string{"项目就绪", "docker compose up -d", "mooth new-module", "git remote add origin"} {
		if !strings.Contains(report, want) {
			t.Fatalf("报告缺 %q:\n%s", want, report)
		}
	}
}

// TestRunCwdForm 当前目录形态：产物同指定目录形态，target 即 cwd。
func TestRunCwdForm(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()

	if _, err := runIn(t, work, "", Options{Source: up, Verify: okVerify}); err != nil {
		t.Fatal(err)
	}
	assertBornRepo(t, work, "v0.1.0")
}

// TestRunCwdFormWithJunk cwd 含 OS 垃圾：放行且克隆前已清扫。
func TestRunCwdFormWithJunk(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := runIn(t, work, "", Options{Source: up, Verify: okVerify}); err != nil {
		t.Fatal(err)
	}
	assertBornRepo(t, work, "v0.1.0")
	if _, err := os.Stat(filepath.Join(work, ".DS_Store")); !os.IsNotExist(err) {
		t.Fatal("OS 垃圾应在克隆前被清扫")
	}
}

// TestRunNonEmptyRejected 目标非空 → 拒绝且零副作用。
func TestRunNonEmptyRejected(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := runIn(t, work, "", Options{Source: up, Verify: okVerify})
	if err == nil || !strings.Contains(err.Error(), "挡路条目") || !strings.Contains(err.Error(), "keep.txt") {
		t.Fatalf("非空应拒绝并点名，got %v", err)
	}
	// 零副作用：原文件原样、无 git 痕迹
	if data, err := os.ReadFile(filepath.Join(work, "keep.txt")); err != nil || string(data) != "x" {
		t.Fatalf("原文件应原样: %v %q", err, data)
	}
	if _, err := os.Stat(filepath.Join(work, ".git")); !os.IsNotExist(err) {
		t.Fatal("不应产生 .git")
	}
}

// TestRunLayoutMismatch 模板高于 mooth → 硬报错 + 目录清理（指定目录形态整体消失）。
func TestRunLayoutMismatch(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	mkTree(t, up, map[string]string{".mooth/layout": "TEMPLATE_LAYOUT_V9\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "v9")
	git(t, up, "tag", "v0.2.0")
	work := t.TempDir()

	_, err := runIn(t, work, "app", Options{Source: up, Verify: okVerify})
	if err == nil || !strings.Contains(err.Error(), "go install github.com/gomooth/mooth@latest") {
		t.Fatalf("layout 高于 mooth 应硬报错指路重装，got %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "app")); !os.IsNotExist(err) {
		t.Fatal("指定目录形态失败后目录应整体清理")
	}
}

// TestRunLayoutOlderWarns 模板旧于 mooth → 警告放行（双态之降级侧）。
func TestRunLayoutOlderWarns(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	mkTree(t, up, map[string]string{".mooth/layout": "TEMPLATE_LAYOUT_V4\n"})
	git(t, up, "add", "-A")
	git(t, up, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "v4")
	git(t, up, "tag", "v0.2.0")
	work := t.TempDir()

	report, err := runIn(t, work, "app", Options{Source: up, Verify: okVerify})
	if err != nil {
		t.Fatalf("降级方向应警告放行: %v", err)
	}
	if !strings.Contains(report, "⚠️") {
		t.Fatalf("报告应含警告:\n%s", report)
	}
	// 文案指路 upgrade-template（init 出生的仓没有 remote，git pull 不适用）
	if !strings.Contains(report, "upgrade-template") || !strings.Contains(report, "git pull 不适用") {
		t.Fatalf("旧版警告应指路 upgrade-template 而非 git pull:\n%s", report)
	}
	assertBornRepo(t, filepath.Join(work, "app"), "v0.2.0")
}

// TestRunCloneFailureCleans 克隆链失败：清理回空且用户预建目录本身不删。
// 用「本地源有效 + 坏 tag」形态——克隆成功、检出失败，内容已落盘后才炸，
// 清理路径因此被真实执行（坏源形态在 ResolveRef/克隆即返，测不到清理）。
func TestRunCloneFailureCleans(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()

	// 指定目录形态：目标整体清理
	_, err := runIn(t, work, "app", Options{Source: up, Tag: "v9.9.9", Verify: okVerify})
	if err == nil || !strings.Contains(err.Error(), "克隆模板失败") {
		t.Fatalf("坏 tag 应报克隆失败，got %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "app")); !os.IsNotExist(err) {
		t.Fatal("指定目录形态失败后目录应整体清理")
	}

	// cwd 形态（用户预建目录）：目录本体保留、内容清空
	empty := t.TempDir()
	_, err = runIn(t, empty, "", Options{Source: up, Tag: "v9.9.9", Verify: okVerify})
	if err == nil {
		t.Fatal("坏 tag 应报错（cwd 形态）")
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Fatalf("用户预建目录应清空但保留本体，got %d 条目", len(entries))
	}
}

// TestRunBuildFailureKeeps 编译失败（环境性）：项目保留、非零退出、环境指引。
func TestRunBuildFailureKeeps(t *testing.T) {
	setGitIdent(t)
	up := buildTemplateRepo(t)
	work := t.TempDir()
	failVerify := func(string) error { return errors.New("依赖拉取超时") }

	_, err := runIn(t, work, "app", Options{Source: up, Verify: failVerify})
	if err == nil || !strings.Contains(err.Error(), "GOPROXY") || !strings.Contains(err.Error(), "不回滚") {
		t.Fatalf("编译失败应保留项目并给环境指引，got %v", err)
	}
	// 项目保留：origin 与文件都在
	target := filepath.Join(work, "app")
	if _, found, _ := tmplup.ReadOrigin(target); !found {
		t.Fatal("失败后项目应保留（origin 在盘）")
	}
	if _, err := os.Stat(filepath.Join(target, "go.mod")); err != nil {
		t.Fatalf("失败后项目应保留（go.mod 在盘）: %v", err)
	}
}

// TestRunIdentityMissingZeroWrite 身份缺位：零写盘（目标目录不创建）。
func TestRunIdentityMissingZeroWrite(t *testing.T) {
	if os.Getenv("GIT_COMMITTER_NAME") != "" {
		t.Skip("宿主环境已带提交身份（防干扰跳过）")
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tuseConfigOnly = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)

	up := buildTemplateRepo(t)
	work := t.TempDir()
	_, err := runIn(t, work, "app", Options{Source: up, Verify: okVerify})
	if err == nil || !strings.Contains(err.Error(), "git config --global user.name") {
		t.Fatalf("身份缺位应报指引，got %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "app")); !os.IsNotExist(err) {
		t.Fatal("身份缺位应零写盘（目标目录不创建）")
	}
}
