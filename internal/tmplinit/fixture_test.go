package tmplinit

// 测试基建：git 子进程、文件树、合成模板仓夹具（形态对齐 tmplup 测试先例）。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// git 在 dir 跑 git 子命令，失败即 Fatal。
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// gitOut 在 dir 跑 git 子命令并返回输出（查询形态）。
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// mkTree 按相对路径写文件树（父目录按需创建）。
func mkTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// gitHeadOf dir 的 HEAD 提交 sha。
func gitHeadOf(t *testing.T, dir string) string {
	t.Helper()
	return gitOut(t, dir, "rev-parse", "HEAD")
}

// moduleGo 合规模块源（清单重生成扫描认可的 fwmod.IModule 形态，与
// tmplup 测试夹具同款）。
func moduleGo(name string) string {
	return "package " + name + `

import (
	"context"

	fwmod "github.com/gomooth/framework/module"
)

type module struct{}

func (m *module) Register() {}

func (m *module) Release(ctx context.Context) error { return nil }

var Module fwmod.IModule = &module{}
`
}

// dotMoothGitignore 新模板布局 .mooth/.gitignore 夹具内容：整目录忽略，
// mooth 自留文件白名单放行（origin/layout/engines 与 .gitignore 自身）。
const dotMoothGitignore = "*\n!/.gitignore\n!/origin\n!/layout\n!/engines.toml\n"

// buildTemplateRepo 合成模板仓：v0.1.0 基线。结构对齐真实模板的必要面：
// layout 标记（新落点 .mooth/layout）/ server-api 模块名 / storage 配置
// 白名单面 / 模块树。
func buildTemplateRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	mkTree(t, dir, map[string]string{
		".mooth/layout":                      "TEMPLATE_LAYOUT_V6\n",
		".mooth/.gitignore":                  dotMoothGitignore,
		"go.mod":                             "module server-api\n\ngo 1.27\n",
		"internal/a.go":                      "package internal\n",
		"storage/.gitignore":                 "*\n!.gitignore\n!config\n!config/*.example.*\n",
		"storage/config/config.example.toml": "[app]\n",
		"modules/account/module.go":          moduleGo("account"),
	})
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "gen")
	git(t, dir, "tag", "v0.1.0")
	return dir
}
