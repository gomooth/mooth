// huh 交互的非交互安全：缺参时进 huh 表单会挂死 AI 与非交互
// 脚本（stdin 非 TTY 无从应答）——guardInteractive 在进入交互前判环境：
// 非 TTY 或 --no-interactive 旗标命中时直接报错（含缺失参数与完整可粘贴
// 命令示例），TTY 真人保留交互体验。remove-module 无交互路径（破坏性命令
// 参数必须显式——破坏性命令既定约定），不接本 guard。
package cmd

import (
	"fmt"
	"os"

	"github.com/charmbracelet/x/term"
)

// noInteractive --no-interactive 全局持久旗标：显式禁止交互式询问（AI
// 脚本确定性——即使终端也报错）。
var noInteractive bool

// cmdExamples 各交互命令的完整命令示例（取自各命令 Long 文档示例行，逐字
// 一致——非交互报错里给的可粘贴示例错了，用户照抄必挂；测试锁定防漂移）。
var cmdExamples = map[string]string{
	"new-module":    "mooth new-module order --faces user,admin",
	"add-face":      "mooth add-face demo --face consumer",
	"gen-api":       "mooth gen-api -c admin -m order -d product -e all",
	"gen-repo":      "mooth gen-repo -m order -d platform -s ./schema.sql",
	"add-consumer":  "mooth add-consumer demo --topic demo.events",
	"add-producer":  "mooth add-producer demo --topic demo.events",
	"add-job":       "mooth add-job demo --name demo.cleanup --spec \"*/10 * * * *\"",
	"add-cmd":       "mooth add-cmd demo --name demo-simple",
	"add-migration": "mooth add-migration demo --name add_status_index",
	"add-module":    "mooth add-module rbac --source /path/to/modules-clone",
}

// interactiveEnv 当前是否允许交互式询问：未设 --no-interactive 且 stdin 是
// TTY（guardInteractive 与 gen-api 逐文件覆盖确认共用同一判定，不各写一遍）。
func interactiveEnv() bool {
	return !noInteractive && term.IsTerminal(os.Stdin.Fd())
}

// guardInteractive 交互前置守卫：TTY 且未设旗标 → nil（进 huh 正常交互）；
// 否则返回 error（调用方打 ❌ 退出——文案含缺失参数与完整命令示例）。
func guardInteractive(missing string, example string) error {
	if interactiveEnv() {
		return nil
	}
	return fmt.Errorf("非交互环境（stdin 非 TTY 或 --no-interactive）不进入交互式询问；缺少参数: %s。请显式传参，例如:\n  %s", missing, example)
}
