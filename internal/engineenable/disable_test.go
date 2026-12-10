package engineenable

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestDisableWarnsDeployedEngineSelection 拆线之后部署配置仍选中该引擎：消费/
// 生产运行器按取值查注册表构造引擎，注册表里已无此引擎即启动失败——拆除报告
// 打警告并指路（改回已接线的引擎或删掉该取值）；取值不是该引擎、部署配置不
// 存在时不警告。只提示不改：部署配置原样保留（mooth 不替使用者改部署配置；
// 真跑 go mod tidy，需要模块缓存或代理）。
func TestDisableWarnsDeployedEngineSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过需要模块代理的拆除验证")
	}
	t.Run("配置仍指向 kafka 时警告并指路", func(t *testing.T) {
		dir := writeEnableFixture(t)
		// 两份配置文件都在（新克隆的模板仓缺 config.toml，本地开发时补上）
		example := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"))
		writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), example)
		var err error
		captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("启用 kafka 失败: %v", err)
		}
		// 使用者把部署取值切到 kafka 让消费者跑起来（启用只接线，不切引擎——这一步归使用者）
		deployed := strings.ReplaceAll(readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml")), `engine = "redis"`, `engine = "kafka"`)
		writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), deployed)

		var report bytes.Buffer
		if err := DisableTo(&report, dir, "kafka"); err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("拆除 kafka 失败: %v", err)
		}
		for _, want := range []string{"仍选中引擎 kafka", "config.toml", "改回已接线的引擎"} {
			if !strings.Contains(report.String(), want) {
				t.Errorf("拆除报告应警告部署配置取值并指路（含 %q）:\n%s", want, report.String())
			}
		}
		// 只提示不改：部署取值原样保留（引擎子表按拆除范围删除，取值不动）
		got := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"))
		if n := strings.Count(got, `engine = "kafka"`); n != 2 {
			t.Errorf("部署配置的 [consumer].engine / [producer].engine 不得被改写，实际 engine = \"kafka\" %d 处:\n%s", n, got)
		}
		if strings.Contains(got, "[consumer.kafka]") {
			t.Errorf("引擎子表应随拆除删除:\n%s", got)
		}
	})

	t.Run("配置取值不是该引擎时不警告", func(t *testing.T) {
		dir := writeEnableFixture(t)
		example := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"))
		writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), example)
		var err error
		captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("启用 kafka 失败: %v", err)
		}

		var report bytes.Buffer
		if err := DisableTo(&report, dir, "kafka"); err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("拆除 kafka 失败: %v", err)
		}
		if strings.Contains(report.String(), "仍选中引擎") {
			t.Errorf("部署取值不是被拆引擎时不应警告:\n%s", report.String())
		}
	})

	t.Run("部署配置不存在时不警告", func(t *testing.T) {
		dir := writeEnableFixture(t)
		if err := os.Remove(filepath.Join(dir, "storage", "config", "config.example.toml")); err != nil {
			t.Fatal(err)
		}

		var report bytes.Buffer
		if err := DisableTo(&report, dir, "kafka"); err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("拆除 kafka 失败: %v", err)
		}
		if strings.Contains(report.String(), "仍选中引擎") {
			t.Errorf("无部署配置时不应警告:\n%s", report.String())
		}
	})

	// go mod tidy 失败的返回路径同样要做部署配置核对：engines.go 与配置段
	// 在 tidy 之前已改写，此时部署配置仍选中该引擎却收不到警告，使用者无从
	// 得知下次启动会因引擎未注册而失败。
	t.Run("tidy 失败时也警告部署配置取值", func(t *testing.T) {
		dir := writeEnableFixture(t)
		example := readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.example.toml"))
		writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), example)
		var err error
		captureStdout(t, func() { err = Enable(dir, "kafka", "demo") })
		if err != nil {
			if networkFailure(err) {
				t.Skipf("模块代理不可达，跳过: %v", err)
			}
			t.Fatalf("启用 kafka 失败: %v", err)
		}
		deployed := strings.ReplaceAll(readFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml")), `engine = "redis"`, `engine = "kafka"`)
		writeFixtureFile(t, filepath.Join(dir, "storage", "config", "config.toml"), deployed)
		// 伪造 tidy 失败：go.mod 语法破坏（拆线在 tidy 之前已完成改写）
		writeFixtureFile(t, filepath.Join(dir, "go.mod"), "module demo\n\nrequire (\n")

		var report bytes.Buffer
		if err := DisableTo(&report, dir, "kafka"); err == nil {
			t.Fatalf("go.mod 语法破坏时 tidy 应失败:\n%s", report.String())
		} else if !strings.Contains(err.Error(), "go mod tidy 失败") {
			t.Fatalf("报错应是 tidy 失败，got: %v", err)
		}
		if !strings.Contains(report.String(), "仍选中引擎 kafka") {
			t.Errorf("tidy 失败返回前也应警告部署配置仍选中该引擎:\n%s", report.String())
		}
	})
}

// TestDeployedEngineSelections 部署配置取值核对的纯逻辑：只认 [consumer] /
// [producer] 段自身的 engine 键，引擎子表与其它段不算；段缩进、段头与键值行
// 的行尾注释、取值引号都容忍；没有命中返回空，命中项按 consumer、producer
// 的顺序。
func TestDeployedEngineSelections(t *testing.T) {
	cases := []struct {
		name   string
		cfgSrc string
		want   []string
	}{
		{"consumer 与 producer 都选中",
			"[consumer]\nengine = \"kafka\"\n\n[producer]\nengine = \"kafka\"\n",
			[]string{"[consumer].engine", "[producer].engine"}},
		{"只有 consumer 选中",
			"[consumer]\nengine = \"kafka\"\n\n[producer]\nengine = \"redis\"\n",
			[]string{"[consumer].engine"}},
		{"取值不是该引擎",
			"[consumer]\nengine = \"redis\"\n\n[producer]\nengine = \"rabbitmq\"\n",
			nil},
		{"段缩进与行尾注释",
			"  [consumer]  # 消费引擎\n  engine = \"kafka\" # 部署切换\n\n  [producer]\n  engine = \"kafka\"\n",
			[]string{"[consumer].engine", "[producer].engine"}},
		{"引擎子表的 engine 不算",
			"[consumer]\nengine = \"redis\"\n\n    [consumer.kafka]\n    engine = \"kafka\"\n",
			nil},
		{"其它段的 engine 不算",
			"[mq]\nengine = \"kafka\"\n\n[consumer]\nengine = \"redis\"\n",
			nil},
		{"producer 段在前的命中项仍按 consumer、producer 顺序",
			"[producer]\nengine = \"kafka\"\n\n[consumer]\nengine = \"kafka\"\n",
			[]string{"[consumer].engine", "[producer].engine"}},
		{"段重复以首个取值为准",
			"[consumer]\nengine = \"redis\"\n\n[consumer]\nengine = \"kafka\"\n",
			nil},
		{"空文本无命中", "", nil},
	}
	for _, c := range cases {
		if got := DeployedEngineSelections(c.cfgSrc, "kafka"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: DeployedEngineSelections = %q, 期望 %q\n配置:\n%s", c.name, got, c.want, c.cfgSrc)
		}
	}
}
