package preflight

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// 收尾自检的两步，依次执行；前一步失败即返回，后一步不再跑。
const (
	buildStep = "go build ./..."
	vetStep   = "go vet ./..."
)

// RetainedNote 生成命令失败报错里的通用结尾（产物保留不回滚）。升级类命令
// 的收尾自检会按它做字符串切除、换成升级自己的说法——生成侧报错与升级侧
// 切除共用这一常量，不各写字面量。
const RetainedNote = "产物已保留未回滚"

// BuildVerify 收尾编译自检：在 repoRoot 依次跑 go build ./... 与 go vet ./...
// （stdout/stderr 合并透传进报错；语义形态仿 engineenable.runGo，本包自持一份
// 不反向 import——engineenable 是引擎接线专用语义）。
//
//   - go build ./... 不带 -o：./... 匹配到的每个包都参与编译，不被主程序
//     依赖的包也在内。
//   - go vet ./...：把测试文件一并编译，测试文件坏掉只有这一步能发现。
//
// 失败语义：产物保留不回滚，报错指明失败的是哪一步。调用时机：各生成命令
// 成功路径末尾（最终 ✅ 前）。
// 受检目录的产物清理只覆盖最常见形态：不带 -o 的 go build 在 ./... 恰好只
// 匹配一个 main 包时会把可执行文件写到当前目录，名字取被匹配 main 包
// import 路径的最后一个非主版本段；main 在模块根时它与模块路径末段一致，
// 构建后据此清掉本次构建新产生的这一个文件。main 在子目录且模块仅此一包时
// 文件名与模块路径末段不同（不触发清理），Windows 上还带 .exe 后缀；其余
// 形态（./... 匹配多包）不产生该文件。
func BuildVerify(repoRoot string) error {
	if err := buildAllPackages(repoRoot); err != nil {
		return err
	}
	out, err := runVerifyStep(repoRoot, vetStep)
	if err != nil {
		return fmt.Errorf("产物已生成但未过静态检查: %s 失败（编译已通过；静态检查会把测试文件一并编译，测试文件的问题只有这一步能发现）\n%s\n常见原因: 生成的代码与其测试文件不一致（测试引用了不存在的符号）、与手工改动冲突；可用 mooth doctor 复现定位。"+RetainedNote+"，修复后可手动 %s 验证",
			vetStep, strings.TrimSpace(out), vetStep)
	}
	return nil
}

// buildAllPackages 自检第一步：全量包构建。构建前记下单 main 包场景的
// 可执行文件是否已在盘——已在盘的不属于本次构建，不动；构建后才出现的才清。
func buildAllPackages(repoRoot string) error {
	artifact := buildArtifactPath(repoRoot)
	preexisting := artifact != "" && pathExists(artifact)

	out, err := runVerifyStep(repoRoot, buildStep)
	if artifact != "" && !preexisting {
		_ = os.Remove(artifact)
	}
	if err != nil {
		return fmt.Errorf("产物已生成但未过编译: %s 失败\n%s\n常见原因: 模板仓版本漂移（mooth doctor 定位）、与手工改动冲突、或 cwd 非 Go module（生成命令须在模板仓根执行）；"+RetainedNote+"，修复后可重跑 %s 与 %s（静态检查）验证",
			buildStep, strings.TrimSpace(out), buildStep, vetStep)
	}
	return nil
}

// runVerifyStep 在 repoRoot 跑自检的一步（命令行按空格拆分），返回合并输出。
// 命令行与报错里的步骤名取自同一处，二者不会漂移。
func runVerifyStep(repoRoot, step string) (string, error) {
	cmd := exec.Command("go", strings.Fields(step)[1:]...)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// buildArtifactPath 单 main 包模块不带 -o 的 go build ./... 写到当前目录的
// 可执行文件路径。go 的缺省输出名取被匹配 main 包 import 路径的最后一个非
// 主版本段；这里按模块路径末段推导，只在 main 位于模块根时与真名一致
// （main 在子目录且模块仅此一包、Windows 的 .exe 后缀均不覆盖——此时返回
// 的名字与产物不符，不清理、产物留在盘上）。多包模块不产生这个文件；
// 读不到模块路径时返回空串（不清理）。
func buildArtifactPath(repoRoot string) string {
	path := modulePath(filepath.Join(repoRoot, "go.mod"))
	if path == "" {
		return ""
	}
	name := path[strings.LastIndex(path, "/")+1:]
	// 末段是主版本后缀（v 加数字开头）且前面还有一段：取前一段
	if isMajorSuffix(name) {
		if head, ok := strings.CutSuffix(path, "/"+name); ok {
			name = head[strings.LastIndex(head, "/")+1:]
		}
	}
	return filepath.Join(repoRoot, name)
}

// modulePath 读 go.mod，取 module 指令的模块路径。
func modulePath(goMod string) string {
	src, err := os.ReadFile(goMod)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(src), "\n") {
		if before, _, found := strings.Cut(line, "//"); found {
			line = before
		}
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`)
		}
	}
	return ""
}

// isMajorSuffix 判断模块路径末段是否为形如 v2 的主版本后缀。
func isMajorSuffix(seg string) bool {
	return len(seg) >= 2 && seg[0] == 'v' && seg[1] >= '0' && seg[1] <= '9'
}

// pathExists 判断路径是否已在盘：除明确不存在外一律视为已在盘（不区分
// 文件与目录——同名目录同样不属于本次构建；判定存疑时不清理）。
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}
