package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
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

// copyFile 简单文件拷贝（E2E 配置预备用）。
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}
