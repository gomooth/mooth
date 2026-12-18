package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestE2EConsumerTemplateCompiles consumer 形态范本测试的产物级编译验证
// （改自 4：module_test.go.tmpl 的 11 个 golden 全是文本对拍，consumer
// 块从未被编译执行——「E2E 必含产物编译」教训）。
//
// 真实链路：浅 clone 兄弟目录的 quick-server-template → mooth 二进制
// new-module --faces user,consumer → go build + go test ./modules/<m>/...。
// 跳过档：-short（日常快跑/CI）或兄弟目录不存在（独立 clone 场景）时 skip。
func TestE2EConsumerTemplateCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E 编译验证")
	}

	// 定位兄弟目录的模板仓（mooth 与 quick-server-template 同在 gomooth/ 下：
	// cmd/ → mooth/ → gomooth/ 两级 up）
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	tmplRepo := filepath.Join(filepath.Dir(thisFile), "..", "..", "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmplRepo, "go.mod")); err != nil {
		t.Skipf("兄弟目录无 quick-server-template（%s），跳过（独立环境正常形态）", tmplRepo)
	}

	// 模板仓开发中间态（本地 replace 指向未发布依赖）无法在临时目录
	// 解析：跳过，发布态（replace 撤除后）自动恢复运行
	gomodBytes, err := os.ReadFile(filepath.Join(tmplRepo, "go.mod"))
	if err != nil {
		t.Skipf("读模板仓 go.mod 失败: %v", err)
	}
	if strings.Contains(string(gomodBytes), "=> ../mq") {
		t.Skip("模板仓处于开发中间态（本地 replace + 未发布依赖），跳过——发布态自动恢复")
	}

	work := t.TempDir()
	app := filepath.Join(work, "app")
	clone := exec.Command("git", "clone", "-q", "--depth", "1", tmplRepo, app)
	if out, err := clone.CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	// 本仓 mooth 二进制（main 在仓根：cmd/ 上一级）
	moothRoot := filepath.Join(filepath.Dir(thisFile), "..")
	moothBin := filepath.Join(work, "mooth")
	if out, err := exec.Command("go", "build", "-o", moothBin, moothRoot).CombinedOutput(); err != nil {
		t.Fatalf("构建 mooth 失败: %v\n%s", err, out)
	}

	// new-module：consumer 面（范本测试 consumer 块 + registry import 条件路径）。
	// 必须在 clone 内执行（new-module 以 os.Getwd 为 projectRoot）
	newMod := exec.Command(moothBin, "new-module", "demo", "--faces", "user,consumer")
	newMod.Dir = app
	if out, err := newMod.CombinedOutput(); err != nil {
		t.Fatalf("new-module 失败: %v\n%s", err, out)
	}

	// 配置文件（bootstrap 依赖；example 配置即可，测试为纯单测档不碰基础设施）
	if err := copyFile(filepath.Join(app, "storage", "config", "config.example.toml"),
		filepath.Join(app, "storage", "config", "config.toml")); err != nil {
		t.Fatal(err)
	}

	// 产物编译 + 范本测试执行（TestModuleRegisteredViaManifest 含 consumer 断言）
	build := exec.Command("go", "build", "./...")
	build.Dir = app
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("consumer 形态产物编译失败: %v\n%s", err, out)
	}
	test := exec.Command("go", "test", "./modules/demo/...")
	test.Dir = app
	if out, err := test.CombinedOutput(); err != nil {
		t.Fatalf("consumer 形态范本测试执行失败: %v\n%s", err, out)
	}
}

// TestE2EInitRejectsBrokenTestFile init 的收尾自检拒绝坏测试文件：上游模板的
// 测试文件引用不存在的符号时编译不受影响（编译不看测试文件），只有静态检查
// 能发现——init 须报失败，不得报「项目就绪」。
//
// 真实链路：克隆兄弟目录的 quick-server-template 为上游副本 → 副本放入坏
// 测试文件并提交 → mooth init（--branch 取副本 HEAD，不依赖 tag）→ 断言报错，
// 且项目保留（自检失败不回滚：装自记录 .mooth/origin 在盘）。
// 跳过档：-short 或兄弟目录不存在。
func TestE2EInitRejectsBrokenTestFile(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E 编译验证")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	tmplRepo := filepath.Join(filepath.Dir(thisFile), "..", "..", "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmplRepo, "go.mod")); err != nil {
		t.Skipf("兄弟目录无 quick-server-template（%s），跳过（独立环境正常形态）", tmplRepo)
	}

	work := t.TempDir()
	up := filepath.Join(work, "upstream")
	if out, err := exec.Command("git", "clone", "-q", tmplRepo, up).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}

	// 上游副本：入口包的测试文件引用不存在的符号，提交到 HEAD
	badFile := filepath.Join(up, "cmd", "server", "zz_probe_test.go")
	badSrc := "package main\n\nimport \"testing\"\n\nfunc TestProbeBroken(t *testing.T) {\n\tinitProbeUndefinedSymbol()\n}\n"
	if err := os.WriteFile(badFile, []byte(badSrc), 0o644); err != nil {
		t.Fatalf("写入坏测试文件失败: %v", err)
	}
	for _, args := range [][]string{
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@e.c", "commit", "-q", "-m", "probe"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", up}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s 失败: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	branch := strings.TrimSpace(runGitOut(t, up, "rev-parse", "--abbrev-ref", "HEAD"))

	// 本仓 mooth 二进制（main 在仓根：cmd/ 上一级）
	moothRoot := filepath.Join(filepath.Dir(thisFile), "..")
	moothBin := filepath.Join(work, "mooth")
	if out, err := exec.Command("go", "build", "-o", moothBin, moothRoot).CombinedOutput(); err != nil {
		t.Fatalf("构建 mooth 失败: %v\n%s", err, out)
	}

	// init：提交身份经环境变量给出，不依赖宿主的全局 git 配置
	app := filepath.Join(work, "app")
	init := exec.Command(moothBin, "init", app, "--source", up, "--branch", branch)
	init.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.c",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.c")
	out, err := init.CombinedOutput()
	if err == nil {
		t.Fatalf("坏测试文件应使 init 报错，实际成功:\n%s", out)
	}
	for _, want := range []string{"编译自检", "initProbeUndefinedSymbol"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("init 输出应含 %q，实际:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(app, ".mooth", "origin")); err != nil {
		t.Errorf("自检未过时项目应保留（装自记录 .mooth/origin 应在盘），stat err=%v", err)
	}
}

// runGitOut 在 dir 跑 git 查询子命令并返回输出（失败即 Fatal）。
func runGitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// copyFile 简单文件拷贝（E2E 配置预备用）。
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// TestE2EGenAPIDoneOnce 「完成恰好一次」在完整命令输出上的单点断言：生成器
// 与命令层各打印一次时，同一条命令的完整输出里会出现两遍，两层各自的用例
// 相加证明不了这一点——真实命令的完整输出只数一次。
//
// 真实链路：浅 clone 兄弟目录的 quick-server-template → mooth 二进制
// new-module → gen-api → 统计完整输出里「生成完成」的出现次数。
// 跳过档：-short 或兄弟目录不存在（独立 clone 场景）时 skip。
func TestE2EGenAPIDoneOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E 编译验证")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	tmplRepo := filepath.Join(filepath.Dir(thisFile), "..", "..", "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmplRepo, "go.mod")); err != nil {
		t.Skipf("兄弟目录无 quick-server-template（%s），跳过（独立环境正常形态）", tmplRepo)
	}
	gomodBytes, err := os.ReadFile(filepath.Join(tmplRepo, "go.mod"))
	if err != nil {
		t.Skipf("读模板仓 go.mod 失败: %v", err)
	}
	if strings.Contains(string(gomodBytes), "=> ../mq") {
		t.Skip("模板仓处于开发中间态（本地 replace + 未发布依赖），跳过——发布态自动恢复")
	}

	work := t.TempDir()
	app := filepath.Join(work, "app")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", tmplRepo, app).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	moothRoot := filepath.Join(filepath.Dir(thisFile), "..")
	moothBin := filepath.Join(work, "mooth")
	if out, err := exec.Command("go", "build", "-o", moothBin, moothRoot).CombinedOutput(); err != nil {
		t.Fatalf("构建 mooth 失败: %v\n%s", err, out)
	}

	newMod := exec.Command(moothBin, "new-module", "demo", "--faces", "user")
	newMod.Dir = app
	if out, err := newMod.CombinedOutput(); err != nil {
		t.Fatalf("new-module 失败: %v\n%s", err, out)
	}

	gen := exec.Command(moothBin, "gen-api", "-c", "user", "-m", "demo", "-e", "all")
	gen.Dir = app
	out, err := gen.CombinedOutput()
	if err != nil {
		t.Fatalf("gen-api 失败: %v\n%s", err, out)
	}
	if got := strings.Count(string(out), "生成完成"); got != 1 {
		t.Errorf("完整命令输出里「生成完成」应恰出现一次，实际 %d 次:\n%s", got, out)
	}
}

// TestE2EAddMigrationCompiles add-migration 的产物级编译验证：具名版本化迁移
// 的登记与 Up 函数（首条双轨改造、第二条锚前追加）落盘后的模块须可编译，
// 模块自带范本测试通过。
//
// 真实链路：浅 clone 兄弟目录的 quick-server-template → mooth 二进制
// new-module → 补探针模型 Probe → add-migration 两条（--model 建表体 / 缺省
// TODO 骨架各一）→ 断言 migrate.go 登记名（登记项 gofmt 对齐，逐字子串匹配
// 不了，用 \s+ 正则）→ go build + go vet + go test ./modules/<m>/...。
// 跳过档：-short、兄弟目录不存在或模板仓开发中间态（同既有 E2E）。
func TestE2EAddMigrationCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 E2E 编译验证")
	}

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	tmplRepo := filepath.Join(filepath.Dir(thisFile), "..", "..", "quick-server-template")
	if _, err := os.Stat(filepath.Join(tmplRepo, "go.mod")); err != nil {
		t.Skipf("兄弟目录无 quick-server-template（%s），跳过（独立环境正常形态）", tmplRepo)
	}
	gomodBytes, err := os.ReadFile(filepath.Join(tmplRepo, "go.mod"))
	if err != nil {
		t.Skipf("读模板仓 go.mod 失败: %v", err)
	}
	if strings.Contains(string(gomodBytes), "=> ../mq") {
		t.Skip("模板仓处于开发中间态（本地 replace + 未发布依赖），跳过——发布态自动恢复")
	}

	work := t.TempDir()
	app := filepath.Join(work, "app")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", tmplRepo, app).CombinedOutput(); err != nil {
		t.Fatalf("clone 模板仓失败: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = os.RemoveAll(work) })

	moothRoot := filepath.Join(filepath.Dir(thisFile), "..")
	moothBin := filepath.Join(work, "mooth")
	if out, err := exec.Command("go", "build", "-o", moothBin, moothRoot).CombinedOutput(); err != nil {
		t.Fatalf("构建 mooth 失败: %v\n%s", err, out)
	}

	newMod := exec.Command(moothBin, "new-module", "demo", "--faces", "user", "--no-interactive")
	newMod.Dir = app
	if out, err := newMod.CombinedOutput(); err != nil {
		t.Fatalf("new-module 失败: %v\n%s", err, out)
	}

	// 探针模型（--model 须为模块模型包已声明的结构体；范本 model.go.tmpl 无
	// 结构体，补一个最小探针）
	probe := filepath.Join(app, "modules", "demo", "internal", "model", "probe.go")
	probeSrc := "package model\n\ntype Probe struct {\n\tID uint `gorm:\"primaryKey\"`\n}\n"
	if err := os.WriteFile(probe, []byte(probeSrc), 0o644); err != nil {
		t.Fatalf("写探针模型失败: %v", err)
	}

	// 两条迁移：首条 --model 建表体（触发双轨改造 + import 归位），第二条缺省
	// TODO 骨架（触发锚前追加）。命令内含收尾编译自检，产物编译不过即在此失败。
	for i, args := range [][]string{
		{"add-migration", "demo", "--name", "add_probe_table", "--model", "Probe", "--comment", "探针", "--no-interactive"},
		{"add-migration", "demo", "--name", "add_probe_index", "--no-interactive"},
	} {
		run := exec.Command(moothBin, args...)
		run.Dir = app
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("add-migration 第 %d 条失败: %v\n%s", i+1, err, out)
		}
	}

	// 登记名断言：序号模块内递增、说明段逐一落位（gofmt 对齐的登记项，\s+ 兼容多空格）
	migrateSrc, err := os.ReadFile(filepath.Join(app, "modules", "demo", "migrate.go"))
	if err != nil {
		t.Fatalf("读登记产物失败: %v", err)
	}
	for _, want := range []string{`Name:\s+"0001_demo_add_probe_table"`, `Name:\s+"0002_demo_add_probe_index"`} {
		if !regexp.MustCompile(want).Match(migrateSrc) {
			t.Errorf("migrate.go 应含登记 %s，实际:\n%s", want, migrateSrc)
		}
	}

	// 配置文件（bootstrap 依赖；example 配置即可，测试为纯单测档不碰基础设施）
	if err := copyFile(filepath.Join(app, "storage", "config", "config.example.toml"),
		filepath.Join(app, "storage", "config", "config.toml")); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		desc string
		args []string
	}{
		{"产物编译", []string{"go", "build", "./..."}},
		{"静态检查", []string{"go", "vet", "./..."}},
		{"范本测试", []string{"go", "test", "./modules/demo/..."}},
	} {
		run := exec.Command(step.args[0], step.args[1:]...)
		run.Dir = app
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%s失败: %v\n%s", step.desc, err, out)
		}
	}
}
