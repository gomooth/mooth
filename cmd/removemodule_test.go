package cmd

import (
	"strings"
	"testing"
)

// TestValidateRemoveArgs 缺名报用法错误（不进 huh 交互——破坏性命令
// 参数必须显式，交互模式挂死 AI 与非交互脚本）。
func TestValidateRemoveArgs(t *testing.T) {
	err := validateRemoveArgs("")
	if err == nil {
		t.Fatal("缺名应报错")
	}
	if !strings.Contains(err.Error(), "remove-module <模块名>") {
		t.Fatalf("错误应含用法提示 remove-module <模块名>, got %v", err)
	}
}
