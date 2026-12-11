package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/preflight"
)

// TestRenderDoctor 人读渲染：行式（✔/⚠/✘/−）+ 末尾汇总（N ok / M warn /
// K fail / J skip）+ mooth 自身信息头。
func TestRenderDoctor(t *testing.T) {
	rep := preflight.Report{
		Mooth: preflight.MoothInfo{ModuleVersion: "v0.2.0", LayoutVersion: "TEMPLATE_LAYOUT_V5"},
		Checks: []preflight.CheckItem{
			{Check: "mooth", Status: preflight.StatusOK, Detail: "mooth v0.2.0"},
			{Check: "repo", Status: preflight.StatusOK, Detail: "模板仓根识别"},
			{Check: "config", Status: preflight.StatusWarn, Detail: "未找到 config.toml"},
			{Check: "engines", Status: preflight.StatusSkip, Detail: "依赖 config"},
			{Check: "build", Status: preflight.StatusFail, Detail: "编译红"},
		},
	}
	out := renderDoctor(rep)
	for _, want := range []string{"✔", "⚠", "✘", "2 ok / 1 warn / 1 fail / 1 skip", "v0.2.0"} {
		if !strings.Contains(out, want) {
			t.Errorf("渲染应含 %q，实际:\n%s", want, out)
		}
	}
	// skip 行符号 −（不出 ✔⚠✘ 混淆）
	if !strings.Contains(out, "−") {
		t.Error("skip 行应有 − 符号")
	}
}

// TestDoctorJSONMode --json 路径：marshal Report 落 stdout（AI 消费契约：
// 字段名 mooth.module_version / checks[].status 稳定）。
func TestDoctorJSONMode(t *testing.T) {
	rep := preflight.Report{
		Mooth:  preflight.MoothInfo{ModuleVersion: "dev", LayoutVersion: "TEMPLATE_LAYOUT_V5"},
		Checks: []preflight.CheckItem{{Check: "mooth", Status: preflight.StatusOK, Detail: "x"}},
	}
	var sb strings.Builder
	if err := writeDoctorJSON(rep, &sb); err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal([]byte(sb.String()), &back); err != nil {
		t.Fatal(err)
	}
	mooth, _ := back["mooth"].(map[string]any)
	if mooth == nil || mooth["module_version"] != "dev" {
		t.Errorf("json 应含 mooth.module_version=dev，实际: %v", back)
	}
	checks, _ := back["checks"].([]any)
	if len(checks) != 1 {
		t.Errorf("json checks 应 1 项，实际 %d", len(checks))
	}
}

// TestDoctorCmdHasOfflineFlag doctor 命令旗标表含 --offline（离线体检入口）。
func TestDoctorCmdHasOfflineFlag(t *testing.T) {
	if doctorCmd.Flags().Lookup("offline") == nil {
		t.Error("doctor 命令应含 offline 旗标")
	}
}
