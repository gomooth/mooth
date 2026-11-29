// 生成命令的前置对拍与收尾编译接线（E 波甲/乙）：十命令 Run 体最开头
// runPreflight（先于一切校验与写盘——版本不匹配时模板仓零改动），成功路径
// 末尾 finishBuild（产物保留不回滚，失败指路）。两个 helper 是十命令的单一
// 接线面，防逐命令复制漂移。（普通注释——cmd 包注释在 root.go，终审 Minor #5）
package cmd

import (
	"fmt"
	"os"

	"github.com/gomooth/mooth/internal/preflight"
)

// runPreflight 前置对拍（cwd 即模板仓根——与生成命令的既有 cwd 约定一致）。
// 返回 (warning, err)：err 非空 = 硬报错（升级方向，调用方打 ❌ 退出）；
// warning 非空 = 放行警告（调用方打 ⚠️ 继续）。
func runPreflight() (string, error) {
	return preflight.EnsureLayoutCompatible(".")
}

// finishBuild 收尾编译自检（cwd 即 repoRoot）。失败语义：产物已保留未回滚，
// 调用方打 ❌ 退出（BuildVerify 报错已三段式自洽）。
func finishBuild() error {
	return preflight.BuildVerify(".")
}

// shouldFinishBuild 收尾编译的触发判据：remove-module --dry-run 不写盘、
// 无验证对象——跳过；实际删除后必须验证删得干净。
func shouldFinishBuild(dryRun bool) bool {
	return !dryRun
}

// reportPreflightWarning 打放行警告到 stderr（spec 甲节：警告不混入 stdout
// 产物输出——脚本管道 stdout 时警告可见且不污染数据流；终审 Minor #2）。
func reportPreflightWarning(warning string) {
	if warning != "" {
		fmt.Fprintf(os.Stderr, "⚠️  %s\n", warning)
	}
}
