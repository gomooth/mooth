package newmod

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/engineenable"
)

// setupRemoveFixture 复制 golden fixture（account+example+清单）到临时目录,
// 返回 root（模拟模板仓根）与 modulesDir（模块目录）。
func setupRemoveFixture(t *testing.T) (root, modulesDir string) {
	t.Helper()
	root = t.TempDir()
	modulesDir = filepath.Join(root, "modules")
	if err := copyTree(goldenFixture, modulesDir); err != nil {
		t.Fatal(err)
	}
	return root, modulesDir
}

// runRemove 薄封装：注入 Out 缓冲并返回命令输出。
func runRemove(t *testing.T, root, modulesDir, name string, dryRun bool) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	err := RemoveModule(RemoveOptions{
		Name:       name,
		ModulesDir: modulesDir,
		DryRun:     dryRun,
		Out:        &buf,
	})
	return buf.String(), err
}

// TestRemoveModuleInvalidName 非法名（路径穿越/大写/空）在 validateName 防线
// 被拒, 绝不拼进 os.RemoveAll 的路径（模块名直接参与文件系统路径拼接，路径
// 穿越是删除类命令的第一风险）。
func TestRemoveModuleInvalidName(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	for _, name := range []string{"../x", "Account", ""} {
		_, err := runRemove(t, root, modulesDir, name, false)
		if err == nil {
			t.Fatalf("名字 %q 应被拒绝", name)
		}
	}
	_, err := runRemove(t, root, modulesDir, "Account", false)
	if err == nil || !strings.Contains(err.Error(), "只能包含小写字母数字") {
		t.Fatalf("大写名应报名字规则错, got %v", err)
	}
}

// TestRemoveModuleNotExist 模块不存在 → 报错并列出现有模块（字母序）。
func TestRemoveModuleNotExist(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	_, err := runRemove(t, root, modulesDir, "order", false)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("应报模块不存在, got %v", err)
	}
	for _, want := range []string{"account", "example"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("报错应列出现有模块 %s, got %v", want, err)
		}
	}
}

// TestRemoveModuleCaseExact 目录名与请求名大小写不一致（macOS os.Stat 会
// 误判存在的真实场景）→ ReadDir 精确名匹配报不存在, 不删错树。
func TestRemoveModuleCaseExact(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	if err := os.Rename(filepath.Join(modulesDir, "example"), filepath.Join(modulesDir, "Example")); err != nil {
		t.Fatal(err)
	}
	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("大小写不一致应报不存在（精确名匹配）, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "Example")); err != nil {
		t.Fatalf("目录 Example 不应被误删: %v", err)
	}
}

// TestRemoveModuleDependencyBlocks 外围 import 非零 → 报错列调用方,
// 模块树与清单零写入。
func TestRemoveModuleDependencyBlocks(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))

	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil || !strings.Contains(err.Error(), "cmd/main.go") {
		t.Fatalf("依赖报错应列调用方 cmd/main.go, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); err != nil {
		t.Fatalf("依赖被拒时模块树不得删除: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "modules/example") {
		t.Fatalf("依赖被拒时清单不得改写, got:\n%s", manifest)
	}
}

// TestRemoveModuleSuccess 零依赖 → 删树 + 清单重生成, 树消失且清单瘦身。
func TestRemoveModuleSuccess(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)

	out, err := runRemove(t, root, modulesDir, "example", false)
	if err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if !strings.Contains(out, "example") {
		t.Fatalf("输出应提及被删模块, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); !os.IsNotExist(err) {
		t.Fatalf("模块树应已删除, stat err=%v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifest), "modules/example") {
		t.Fatalf("清单不得残留已删模块:\n%s", manifest)
	}
	if !strings.Contains(string(manifest), "modules/account") {
		t.Fatalf("清单应保留 account:\n%s", manifest)
	}
}

// TestRemoveModuleDryRun 预演零写入; 依赖非零时如实注明「实际执行将拒绝删除」
// 而非报错退出（预演的职责是展示, 不是拦截）。
func TestRemoveModuleDryRun(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	before, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := runRemove(t, root, modulesDir, "example", true)
	if err != nil {
		t.Fatalf("dry-run 不应报错: %v", err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); err != nil {
		t.Fatalf("dry-run 不得删树: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(modulesDir, "modules.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("dry-run 不得改写清单")
	}
	if !strings.Contains(out, "example") {
		t.Fatalf("预演输出应提及模块, got:\n%s", out)
	}
	if !strings.Contains(out, "字节") {
		t.Fatalf("预演输出应含待删树字节数（spec：文件数/字节数）, got:\n%s", out)
	}

	// 依赖非零的预演：展示依赖 + 注明将拒绝, 仍返回 nil
	writeGoFile(t, filepath.Join(root, "cmd", "main.go"), impSrc("main", "server-api/modules/example"))
	out, err = runRemove(t, root, modulesDir, "example", true)
	if err != nil {
		t.Fatalf("dry-run 依赖非零不应报错: %v", err)
	}
	if !strings.Contains(out, "将拒绝删除") || !strings.Contains(out, "cmd/main.go") {
		t.Fatalf("预演应注明将拒绝并列依赖, got:\n%s", out)
	}
}

// TestRemoveModuleRegenFails rm 成功、清单重生成失败（剩余目录含 V3）→
// 如实报半途态并指路 mooth regen-manifest, 不报成功。
func TestRemoveModuleRegenFails(t *testing.T) {
	root, modulesDir := setupRemoveFixture(t)
	writeGoFile(t, filepath.Join(modulesDir, "pay", "pay.go"), "package pay\n\nfunc Register() {}\n")

	_, err := runRemove(t, root, modulesDir, "example", false)
	if err == nil {
		t.Fatal("regen 失败应报错")
	}
	for _, want := range []string{"树已删除", "mooth regen-manifest"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("半途态错误应含 %q, got %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "example")); !os.IsNotExist(err) {
		t.Fatalf("半途态: 树已删是事实, 应如实（树不存在）, stat err=%v", err)
	}
}

// TestRemoveModuleCleansConfigSection 卸载清配置段：装时追加的
// [modules.x] 段随模块退役精确剥离（相邻段保留）。
func TestRemoveModuleCleansConfigSection(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "modules", "demo"), 0o755)
	os.WriteFile(filepath.Join(base, "modules", "demo", "module.go"),
		[]byte("package demo\n\nimport fwmod \"github.com/gomooth/framework/module\"\n\nvar Module fwmod.IModule = &module{}\n"), 0o644)
	os.WriteFile(filepath.Join(base, "modules", "modules.go"), []byte("package modules\n"), 0o644)
	cfgDir := filepath.Join(base, "storage", "config")
	os.MkdirAll(cfgDir, 0o755)
	os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(`
[app]
id = "x"

[modules.account]
db_connect = "platform"

[modules.demo]
# strict = true

[modules.audit]
enabled = true
`), 0o644)

	// cwd 切到 base（removeConfigSection 相对路径形态）——用工作目录切换
	old, _ := os.Getwd()
	os.Chdir(base)
	defer os.Chdir(old)

	if err := RemoveModule(RemoveOptions{Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(cfgDir, "config.toml"))
	src := string(got)
	if strings.Contains(src, "[modules.demo]") {
		t.Errorf("demo 段应被剥离:\n%s", src)
	}
	if !strings.Contains(src, "[modules.account]") || !strings.Contains(src, "[modules.audit]") {
		t.Errorf("相邻段应保留:\n%s", src)
	}
}

// engineProjectBase 最小项目骨架的 engines.go 基座：只留连带启用插注册块所需
// 的 import 块与消费、生产两个锚（redis 注册块与拆除无关，不在骨架内）。
const engineProjectBase = `package queuer

import (
	"github.com/gomooth/mq"

	"server-api/internal/config"
	"server-api/internal/mqhelper"
)

func init() {
	// NOTE: 新消费引擎注册块加在此处之前
}

func init() {
	// NOTE: 新生产引擎注册块加在此处之前
}
`

// engineProjectBaseUnwired 拆除引擎接线后的 engines.go：注册块、因拆除而不再
// 被引用的 import 行、删空的 import 块都不复存在（基座的 import 只被注册块
// 引用）。拆除后的文件仍可编译。
const engineProjectBaseUnwired = `package queuer

func init() {
	// NOTE: 新消费引擎注册块加在此处之前
}

func init() {
	// NOTE: 新生产引擎注册块加在此处之前
}
`

// engineProjectConfig 带引擎接线的最小项目骨架的示例配置（引擎段追加在它
// 之后）。与模板的配置文件一致，以空行结尾。
const engineProjectConfig = "[consumer]\nengine = \"redis\"\n\n[producer]\nengine = \"redis\"\n\n"

// engineWiringFiles 骨架里由引擎接线决定的文件（相对仓根）。
var engineWiringFiles = []string{
	"go.mod",
	engineenable.EnginesRelPath,
	"storage/config/config.example.toml",
}

// setupEngineProject 落一份带指定引擎接线的最小项目骨架，返回仓根与模块
// 目录。接线形态与连带启用写出的逐项一致：注册块带标记注释、配置段在文件
// 尾、驱动在 go.mod。模块 x、y 为 V4 形态。骨架只求 import 可解析
// （go mod tidy 可跑），包体是空壳。
func setupEngineProject(t *testing.T, engines ...string) (root, modulesDir string) {
	t.Helper()
	root = t.TempDir()
	modulesDir = filepath.Join(root, "modules")

	enginesSrc := engineProjectBase
	config := engineProjectConfig
	var goMod strings.Builder
	goMod.WriteString("module server-api\n\ngo 1.27\n\nrequire (\n\tgithub.com/gomooth/framework v0.5.2\n\tgithub.com/gomooth/mq v0.9.2\n")
	for _, engine := range engines {
		var err error
		if enginesSrc, err = engineenable.InsertEngineBlocks(engineenable.EnginesRelPath, enginesSrc, engine); err != nil {
			t.Fatalf("插入 %s 注册块失败: %v", engine, err)
		}
		config = strings.TrimRight(config, "\n") + "\n\n" + engineenable.ConfigSections(engine)
		drv := engineenable.Drivers[engine]
		fmt.Fprintf(&goMod, "\t%s %s\n", drv.Pkg, drv.Version)
	}
	goMod.WriteString(")\n")

	files := map[string]string{
		"go.mod":                             goMod.String(),
		engineenable.EnginesRelPath:          enginesSrc,
		"storage/config/config.example.toml": config,
		// 清单与 engines.go 引用的本项目包：空壳即可
		"internal/config/config.go":     "package config\n",
		"internal/mqhelper/mqhelper.go": "package mqhelper\n",
		"internal/global/global.go":     "package global\n",
		"shared/lang/lang.go":           "package lang\n",
	}
	for rel, src := range files {
		writeGoFile(t, filepath.Join(root, filepath.FromSlash(rel)), src)
	}
	for _, name := range []string{"x", "y"} {
		writeGoFile(t, filepath.Join(modulesDir, name, "module.go"), v4StubSrc(name))
	}
	if err := RegenManifest(modulesDir); err != nil {
		t.Fatalf("生成模块清单失败: %v", err)
	}
	return root, modulesDir
}

// handWireEngine 把骨架里的引擎接线改成手工接线形态：去掉注册块上方的
// 标记注释（旧版 mooth 留下的接线同此形态）。
func handWireEngine(t *testing.T, root, engine string) {
	t.Helper()
	path := filepath.Join(root, engineenable.EnginesRelPath)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	marker := "\t// mooth:engine " + engine + "\n"
	if strings.Count(string(src), marker) != 2 {
		t.Fatalf("骨架里 %s 的标记注释应恰 2 处, 实际:\n%s", engine, src)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(src), marker, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// engineWiringSnapshot 引擎接线相关文件的当前内容（相对路径 → 内容）。
func engineWiringSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := make(map[string]string, len(engineWiringFiles))
	for _, rel := range engineWiringFiles {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		snap[rel] = string(data)
	}
	return snap
}

// networkErrMarks 模块代理不可达类报错的特征：命中即视为网络不可用。HTTP 状态
// 码带冒号与空格（代理报错写作「reading <url>: 502 Bad Gateway」），不会误中
// 版本号里的数字。
var networkErrMarks = []string{
	"dial tcp", "no such host", "i/o timeout", "connection refused",
	"TLS handshake", "EOF", "proxyconnect", "context deadline exceeded",
	"module lookup disabled", ": 502", ": 503", ": 504", ": 408",
}

// networkFailure 依赖模块缓存或模块代理的报错是否源于网络不可用（拆除接线时
// go mod tidy 的报错原文随退役的报错返回）。版本不存在之类的报错不属于此类。
// 特征清单与比对方式和 internal/engineenable 的同名测试助手逐字一致（internal
// 包间不导出测试原语，测试自持一份），修改时两处同步。
func networkFailure(err error) bool {
	msg := err.Error()
	return slices.ContainsFunc(networkErrMarks, func(mark string) bool { return strings.Contains(msg, mark) })
}

// TestRemoveModuleUnwiresOrphanEngine 引入引擎接线的模块退役，且没有别的模块
// 登记使用该引擎：接线随之拆除——engines.go 回到未接线的原文、配置段删除、
// go.mod 不再依赖驱动，报告写明拆除了什么。接线与登记的形态即连带启用留下
// 的形态（真跑 go mod tidy，需要模块缓存或代理；模块代理不可达时跳过）。
func TestRemoveModuleUnwiresOrphanEngine(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要 go mod tidy 的拆除验证")
	}
	root, modulesDir := setupEngineProject(t, "kafka")
	if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
		t.Fatal(err)
	}

	out, err := runRemove(t, root, modulesDir, "x", false)
	if err != nil {
		if networkFailure(err) {
			t.Skipf("模块代理不可达，跳过: %v", err)
		}
		t.Fatalf("退役失败: %v\n%s", err, out)
	}
	after := engineWiringSnapshot(t, root)
	if got := after[engineenable.EnginesRelPath]; got != engineProjectBaseUnwired {
		t.Errorf("退役后 engines.go 应无 kafka 注册块与随之失效的 import:\n%s", got)
	}
	// 没有任何引擎注册块的 engines.go 仍可编译
	build := exec.Command("go", "build", "./internal/server/queuer/")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Errorf("拆除后 engines.go 应可编译: %v\n%s", err, out)
	}
	if got := after["storage/config/config.example.toml"]; got != engineProjectConfig {
		t.Errorf("退役后配置文件应无引擎段:\n%s", got)
	}
	if got := after["go.mod"]; strings.Contains(got, engineenable.Drivers["kafka"].Pkg) {
		t.Errorf("退役后 go.mod 不应再依赖 %s:\n%s", engineenable.Drivers["kafka"].Pkg, got)
	}
	if _, err := os.Stat(filepath.Join(root, engineenable.OwnersFile)); !os.IsNotExist(err) {
		t.Errorf("归属清空后归属文件应删除, stat err=%v", err)
	}
	for _, want := range []string{"kafka", "拆除", engineenable.EnginesRelPath, "go mod tidy"} {
		if !strings.Contains(out, want) {
			t.Errorf("退役报告应含 %q:\n%s", want, out)
		}
	}
}

// TestRemoveModuleKeepsSharedEngine 两个模块登记使用同一引擎，退役其中一个：
// 另一个模块还在用，接线保留，归属表里只剩另一个模块。
func TestRemoveModuleKeepsSharedEngine(t *testing.T) {
	root, modulesDir := setupEngineProject(t, "kafka")
	for _, module := range []string{"x", "y"} {
		if err := engineenable.AddOwner(root, "kafka", module); err != nil {
			t.Fatal(err)
		}
	}
	before := engineWiringSnapshot(t, root)

	out, err := runRemove(t, root, modulesDir, "x", false)
	if err != nil {
		t.Fatalf("退役失败: %v\n%s", err, out)
	}
	if got := engineWiringSnapshot(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("仍被使用的引擎接线不得改动:\n%s", strings.Join(diffWiring(before, got), "\n"))
	}
	owners, err := engineenable.LoadOwners(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := (engineenable.Owners{"kafka": {"y"}}); !reflect.DeepEqual(owners, want) {
		t.Errorf("退役后归属表 = %v, 期望 %v", owners, want)
	}
	for _, want := range []string{"kafka", "保留", "y"} {
		if !strings.Contains(out, want) {
			t.Errorf("退役报告应说明 %q:\n%s", want, out)
		}
	}
}

// TestRemoveModuleLegacyWiringOnlyReported 引擎接线没有归属记录（手工接线或
// 旧版 mooth 留下）：mooth 不知道还有没有模块在用，不自动拆，接线原样保留，
// 报告列出残留与手工拆除步骤。
func TestRemoveModuleLegacyWiringOnlyReported(t *testing.T) {
	root, modulesDir := setupEngineProject(t, "kafka")
	handWireEngine(t, root, "kafka")
	before := engineWiringSnapshot(t, root)

	out, err := runRemove(t, root, modulesDir, "x", false)
	if err != nil {
		t.Fatalf("退役失败: %v\n%s", err, out)
	}
	if got := engineWiringSnapshot(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("没有归属记录的接线不得改动:\n%s", strings.Join(diffWiring(before, got), "\n"))
	}
	if _, err := os.Stat(filepath.Join(root, engineenable.OwnersFile)); !os.IsNotExist(err) {
		t.Errorf("不得凭空生成归属文件, stat err=%v", err)
	}
	for _, want := range []string{"kafka", "没有归属记录", "手工拆除", "go mod tidy"} {
		if !strings.Contains(out, want) {
			t.Errorf("退役报告应含 %q:\n%s", want, out)
		}
	}
}

// TestRemoveModuleCorruptOwnersFile 归属文件损坏（非法 TOML、未知键）：报错
// 退出，模块树、清单、接线与归属文件都不改动——校验先于删树，不留「模块已
// 删、接线拆不了」的半成品。预演同样报错。
func TestRemoveModuleCorruptOwnersFile(t *testing.T) {
	for name, src := range map[string]string{
		"未知键":     "[kafka]\ntopics = []\n",
		"非法 TOML": "[kafka\nmodules = [\"x\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			root, modulesDir := setupEngineProject(t, "kafka")
			if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
				t.Fatal(err)
			}
			ownersPath := filepath.Join(root, engineenable.OwnersFile)
			if err := os.WriteFile(ownersPath, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			before := engineWiringSnapshot(t, root)
			manifestBefore, err := os.ReadFile(filepath.Join(modulesDir, ManifestFile))
			if err != nil {
				t.Fatal(err)
			}

			for _, dryRun := range []bool{false, true} {
				out, err := runRemove(t, root, modulesDir, "x", dryRun)
				if err == nil || !strings.Contains(err.Error(), "归属") {
					t.Fatalf("dry-run=%v 归属文件损坏应报错, got %v\n%s", dryRun, err, out)
				}
			}
			if _, err := os.Stat(filepath.Join(modulesDir, "x")); err != nil {
				t.Fatalf("报错时模块树不得删除: %v", err)
			}
			manifestAfter, err := os.ReadFile(filepath.Join(modulesDir, ManifestFile))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(manifestBefore, manifestAfter) {
				t.Errorf("报错时清单不得改写")
			}
			if got := engineWiringSnapshot(t, root); !reflect.DeepEqual(got, before) {
				t.Errorf("报错时接线不得改动:\n%s", strings.Join(diffWiring(before, got), "\n"))
			}
			if got, err := os.ReadFile(ownersPath); err != nil || string(got) != src {
				t.Errorf("报错时归属文件不得改写, got %q err %v", got, err)
			}
		})
	}
}

// TestRemoveModuleDryRunListsEngineTeardown 预演列出引擎接线的处置，并按
// engines.go 的现状如实写明：带标记的接线将拆除；注册块不带标记的、没有
// 归属记录的都不会自动拆除。只列清单，文件零改动。
func TestRemoveModuleDryRunListsEngineTeardown(t *testing.T) {
	root, modulesDir := setupEngineProject(t, "kafka", "rabbitmq", "httpsqs")
	for _, engine := range []string{"kafka", "httpsqs"} {
		if err := engineenable.AddOwner(root, engine, "x"); err != nil {
			t.Fatal(err)
		}
	}
	handWireEngine(t, root, "rabbitmq")
	handWireEngine(t, root, "httpsqs") // 有归属记录，但注册块上的标记被手改掉
	before := engineWiringSnapshot(t, root)
	ownersBefore, err := os.ReadFile(filepath.Join(root, engineenable.OwnersFile))
	if err != nil {
		t.Fatal(err)
	}

	out, err := runRemove(t, root, modulesDir, "x", true)
	if err != nil {
		t.Fatalf("预演不应报错: %v\n%s", err, out)
	}
	for _, want := range []string{"kafka", "将拆除接线", "rabbitmq", "没有归属记录", "httpsqs", "不带 mooth 标记"} {
		if !strings.Contains(out, want) {
			t.Errorf("预演应列出 %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "不会自动拆除"); got != 2 {
		t.Errorf("预演应写明 rabbitmq 与 httpsqs 不会自动拆除，实际 %d 处:\n%s", got, out)
	}
	if got := engineWiringSnapshot(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("预演不得改动接线:\n%s", strings.Join(diffWiring(before, got), "\n"))
	}
	if got, err := os.ReadFile(filepath.Join(root, engineenable.OwnersFile)); err != nil || !bytes.Equal(got, ownersBefore) {
		t.Errorf("预演不得改动归属文件, got %q err %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "x")); err != nil {
		t.Errorf("预演不得删树: %v", err)
	}
}

// staleEngineMarker 在骨架 engines.go 的消费标记与该引擎的注册块之间插一条
// 语句：标记下方不再是它的注册块（文件被手改）。
func staleEngineMarker(t *testing.T, root, engine string) {
	t.Helper()
	path := filepath.Join(root, engineenable.EnginesRelPath)
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	marker := "\t// mooth:engine " + engine + "\n\tmqhelper.RegisterEngine("
	if strings.Count(string(src), marker) != 1 {
		t.Fatalf("骨架里 %s 的消费标记应恰 1 处, 实际:\n%s", engine, src)
	}
	stale := "\t// mooth:engine " + engine + "\n\tcustom := 1\n\t_ = custom\n\n\tmqhelper.RegisterEngine("
	writeGoFile(t, path, strings.Replace(string(src), marker, stale, 1))
}

// TestRemoveModuleStaleMarkerCheckedBeforeRemoval 待拆引擎的标记注释下方不是它的
// 注册块（engines.go 被手改）：预演如实写明接线异常、实际执行会在删除前报错；
// 实际执行在删除模块之前报错，模块树、清单、归属与接线都不改动。
func TestRemoveModuleStaleMarkerCheckedBeforeRemoval(t *testing.T) {
	root, modulesDir := setupEngineProject(t, "kafka")
	if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
		t.Fatal(err)
	}
	staleEngineMarker(t, root, "kafka")
	before := engineWiringSnapshot(t, root)
	manifestBefore, err := os.ReadFile(filepath.Join(modulesDir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	ownersPath := filepath.Join(root, engineenable.OwnersFile)
	ownersBefore, err := os.ReadFile(ownersPath)
	if err != nil {
		t.Fatal(err)
	}

	out, err := runRemove(t, root, modulesDir, "x", true)
	if err != nil {
		t.Fatalf("预演只列清单，不应报错: %v\n%s", err, out)
	}
	for _, want := range []string{"kafka", "接线异常", "实际执行会在删除前报错"} {
		if !strings.Contains(out, want) {
			t.Errorf("预演应写明 %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "将拆除接线") {
		t.Errorf("预演不得把接线异常的引擎写成将拆除:\n%s", out)
	}

	out, err = runRemove(t, root, modulesDir, "x", false)
	if err == nil || !strings.Contains(err.Error(), "接线异常") || !strings.Contains(err.Error(), "未做任何改动") {
		t.Errorf("接线异常应在删除模块之前报错, got %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(modulesDir, "x")); err != nil {
		t.Errorf("报错时模块树不得删除: %v", err)
	}
	if manifestAfter, err := os.ReadFile(filepath.Join(modulesDir, ManifestFile)); err != nil || !bytes.Equal(manifestBefore, manifestAfter) {
		t.Errorf("报错时清单不得改写, err %v", err)
	}
	if got := engineWiringSnapshot(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("报错时接线不得改动:\n%s", strings.Join(diffWiring(before, got), "\n"))
	}
	if got, err := os.ReadFile(ownersPath); err != nil || !bytes.Equal(ownersBefore, got) {
		t.Errorf("报错时归属文件不得改写, got %q err %v", got, err)
	}
}

// TestRemoveModuleTeardownFailureContinues 模块登记了多个引擎，其中 kafka 的接线
// 拆除失败（kafka 排在 rabbitmq 之前拆除）：失败之后的引擎照常处理——rabbitmq
// 无人使用、照常拆除，httpsqs 仍被 y 使用、照常保留；报告写出失败引擎的原因与
// 手工步骤，命令以报错结束；归属文件里不留已删除模块的登记。
func TestRemoveModuleTeardownFailureContinues(t *testing.T) {
	root, modulesDir := setupEngineProject(t, "kafka", "rabbitmq", "httpsqs")
	for engine, modules := range map[string][]string{"kafka": {"x"}, "rabbitmq": {"x"}, "httpsqs": {"x", "y"}} {
		for _, module := range modules {
			if err := engineenable.AddOwner(root, engine, module); err != nil {
				t.Fatal(err)
			}
		}
	}
	teardownErr := errors.New("模拟拆除失败")
	var torn []string
	var buf bytes.Buffer
	err := removeModule(RemoveOptions{Name: "x", ModulesDir: modulesDir, Out: &buf}, func(_ io.Writer, _, engine string) error {
		torn = append(torn, engine)
		if engine == "kafka" {
			return teardownErr
		}
		return nil
	})
	out := buf.String()

	if err == nil || !strings.Contains(err.Error(), "kafka") || !strings.Contains(err.Error(), "接线拆除未完成") {
		t.Errorf("拆除失败应报错并点名引擎, got %v", err)
	}
	if !reflect.DeepEqual(torn, []string{"kafka", "rabbitmq"}) {
		t.Errorf("kafka 拆除失败后应继续处理 rabbitmq（httpsqs 仍被使用，不拆）, 实际依次拆除 %v", torn)
	}
	for _, want := range []string{"引擎 kafka 的接线拆除未完成", teardownErr.Error(), "执行 go mod tidy"} {
		if !strings.Contains(out, want) {
			t.Errorf("退役报告应含 %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "退役完成") {
		t.Errorf("有引擎拆除失败时不得报告退役完成:\n%s", out)
	}
	owners, err := engineenable.LoadOwners(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := (engineenable.Owners{"httpsqs": {"y"}}); !reflect.DeepEqual(owners, want) {
		t.Errorf("退役后归属表 = %v, 期望 %v（已删除的模块不得留在任何引擎的登记里）", owners, want)
	}
}

// diffWiring 两份接线快照的差异文件清单（断言失败信息用）。
func diffWiring(before, after map[string]string) []string {
	var diffs []string
	for path, src := range before {
		if after[path] != src {
			diffs = append(diffs, path+":\n--- 前 ---\n"+src+"--- 后 ---\n"+after[path])
		}
	}
	return diffs
}

// writeDeployConfig 落一份部署配置（storage/config/config.toml——接线拆除后
// 引擎取值核对读取的文件；接线夹具缺省没有它）。
func writeDeployConfig(t *testing.T, root, src string) {
	t.Helper()
	writeGoFile(t, filepath.Join(root, "storage", "config", "config.toml"), src)
}

// TestRemoveModuleWarnsDeployedEngineSelection 拆线之后部署配置仍选中该引擎：
// 消费/生产运行器按取值查注册表构造引擎，注册表里已无此引擎即启动失败——
// 退役报告打警告并指路（改回已接线的引擎或删掉该取值）；取值不是该引擎时
// 不警告。只提示不改：部署配置原样保留（mooth 不替使用者改部署配置；真跑
// go mod tidy，需要模块缓存或代理）。
func TestRemoveModuleWarnsDeployedEngineSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要 go mod tidy 的拆除验证")
	}
	t.Run("配置仍指向 kafka 时警告并指路", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}
		// 使用者把部署取值切到 kafka 让消费者跑起来（启用只接线，不切引擎——这一步归使用者）
		writeDeployConfig(t, root, "[consumer]\nengine = \"kafka\"\n\n[producer]\nengine = \"kafka\"\n\n")

		out, err := runRemove(t, root, modulesDir, "x", false)
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("退役失败: %v\n%s", err, out)
		}
		for _, want := range []string{"仍选中引擎 kafka", "config.toml", "改回已接线的引擎"} {
			if !strings.Contains(out, want) {
				t.Errorf("退役报告应警告部署配置取值并指路（含 %q）:\n%s", want, out)
			}
		}
		got, err := os.ReadFile(filepath.Join(root, "storage", "config", "config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), `engine = "kafka"`) {
			t.Errorf("部署配置不得被改写:\n%s", got)
		}
	})

	t.Run("配置取值不是该引擎时不警告", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}
		writeDeployConfig(t, root, engineProjectConfig)

		out, err := runRemove(t, root, modulesDir, "x", false)
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("退役失败: %v\n%s", err, out)
		}
		if strings.Contains(out, "仍选中引擎") {
			t.Errorf("部署取值不是被拆引擎时不应警告:\n%s", out)
		}
	})
}

// TestRemoveModuleDryRunWarnsDeployedEngineSelection 预演同样核对部署配置：
// 退役后不再在注册表里的引擎若仍被部署配置选中，处置清单列出这一项；取值
// 不是该引擎、部署配置不存在时不列。零写入。
func TestRemoveModuleDryRunWarnsDeployedEngineSelection(t *testing.T) {
	t.Run("配置仍指向 kafka 时列入清单", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}
		writeDeployConfig(t, root, "[consumer]\nengine = \"kafka\"\n\n[producer]\nengine = \"redis\"\n\n")

		out, err := runRemove(t, root, modulesDir, "x", true)
		if err != nil {
			t.Fatalf("预演不应报错: %v\n%s", err, out)
		}
		if !strings.Contains(out, "[consumer].engine") || !strings.Contains(out, "仍选中该引擎") {
			t.Errorf("预演应列出部署配置取值核对项:\n%s", out)
		}
		if strings.Contains(out, "[producer].engine") {
			t.Errorf("producer 取值是 redis，不应列入:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(modulesDir, "x")); err != nil {
			t.Errorf("预演不得删树: %v", err)
		}
	})

	t.Run("部署配置不存在时不列", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}

		out, err := runRemove(t, root, modulesDir, "x", true)
		if err != nil {
			t.Fatalf("预演不应报错: %v\n%s", err, out)
		}
		if strings.Contains(out, "仍选中该引擎") {
			t.Errorf("无部署配置时不应列出取值核对项:\n%s", out)
		}
	})
}

// TestRemoveModuleStaleOwnerIgnored 归属表里的残登记（模块目录已不存在——
// 绕过 mooth 删除的残留）不算「仍被使用」：最后一个真实使用方退役时接线
// 照常拆除，报告提示残登记可手工清理。
func TestRemoveModuleStaleOwnerIgnored(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要 go mod tidy 的拆除验证")
	}
	t.Run("残登记不算仍被使用，照常拆除", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}
		if err := engineenable.AddOwner(root, "kafka", "ghost"); err != nil {
			t.Fatal(err)
		}

		out, err := runRemove(t, root, modulesDir, "x", false)
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("退役失败: %v\n%s", err, out)
		}

		enginesSrc, rerr := os.ReadFile(filepath.Join(root, engineenable.EnginesRelPath))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if strings.Contains(string(enginesSrc), `mqhelper.RegisterEngine("kafka"`) {
			t.Errorf("残登记不算仍被使用，kafka 注册块应被拆除:\n%s", enginesSrc)
		}
		cfgData, rerr := os.ReadFile(filepath.Join(root, "storage", "config", "config.example.toml"))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if strings.Contains(string(cfgData), "[consumer.kafka]") {
			t.Errorf("kafka 配置段应随拆除移除:\n%s", cfgData)
		}
		for _, want := range []string{"ghost", "已不存在模块的登记"} {
			if !strings.Contains(out, want) {
				t.Errorf("退役报告应提示残登记 %q:\n%s", want, out)
			}
		}
	})

	// 残登记不得绕过删除前校验：残登记加接线异常时，删除前校验应报错、模块树
	// 原样保留——否则实际执行删了模块树和清单才在拆线时报错（半成品状态）。
	t.Run("残登记加接线异常在删除前报错", func(t *testing.T) {
		root, modulesDir := setupEngineProject(t, "kafka")
		if err := engineenable.AddOwner(root, "kafka", "x"); err != nil {
			t.Fatal(err)
		}
		if err := engineenable.AddOwner(root, "kafka", "ghost"); err != nil {
			t.Fatal(err)
		}
		// 伪造接线异常：游离的标记注释独占一行、下方不是注册块（文件被手改的形态）
		enginesPath := filepath.Join(root, engineenable.EnginesRelPath)
		enginesSrc, rerr := os.ReadFile(enginesPath)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if err := os.WriteFile(enginesPath,
			[]byte(string(enginesSrc)+"\n// mooth:engine kafka\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runRemove(t, root, modulesDir, "x", false)
		if err == nil {
			t.Fatalf("残登记加接线异常应在删除前报错，却成功了:\n%s", out)
		}
		if !strings.Contains(err.Error(), "接线异常，未删除模块") {
			t.Errorf("报错应是删除前校验的接线异常，got: %v", err)
		}
		if _, serr := os.Stat(filepath.Join(modulesDir, "x")); serr != nil {
			t.Errorf("校验失败时模块树不应被删除: %v", serr)
		}
	})
}
