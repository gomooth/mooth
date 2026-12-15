// Package preflight 实现 mooth 生成命令的执行环境检查：模板仓结构版本对拍
// （前置）与收尾编译自检，doctor 体检编排复用两者。
// 版本对拍的契约：模板仓 check-in 静态标记文件（单行 TEMPLATE_LAYOUT_V<n>），
// 新落点 .mooth/layout、旧落点仓根 .mooth-layout（双读回退），mooth 只读
// 不写——它表达的才是「模板仓结构版本」而非「上次跑 mooth 的版本」
// （modules/modules.go 由 mooth 独占整文件重写，标记放那会被重写成 mooth
// 自身版本，检测失效）。
package preflight

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gomooth/mooth/internal/moothpaths"
	"github.com/gomooth/mooth/internal/newmod"
)

// layoutPrefix 版本串前缀（尾段为十进制数字）。
const layoutPrefix = "TEMPLATE_LAYOUT_V"

// InstallHint 可粘贴的 mooth 重装指令（单源常量：升级方向硬报错文案与
// doctor layout 检查共用——报错示例里的可粘贴代码必须有测试锁定）。
const InstallHint = "go install github.com/gomooth/mooth@latest"

// ReadLayoutMark 读模板布局标记。双读：新落点 .mooth/layout 优先，旧落点
// 仓根 .mooth-layout 兜底（尚未迁移的既有模板仓照常可读）。返回 trim 后的
// 版本串与是否找到；两处都不存在返回 ("", false, nil)（缺失是警告语义，
// 不是错误）；找到但 trim 后为空或含换行（多行）返回 error——损坏 ≠ 缺失，
// 语义分开，错误点名实际命中的落点。版本格式（前缀/尾数数字）的校验归
// parseLayoutNum，在对拍阶段报。
func ReadLayoutMark(repoRoot string) (string, bool, error) {
	rel, found := moothpaths.Resolve(repoRoot, moothpaths.LayoutFile, moothpaths.LegacyLayoutFile)
	if !found {
		return "", false, nil
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if err != nil {
		return "", true, err
	}
	v := strings.TrimSpace(string(data))
	if v == "" || strings.ContainsAny(v, "\r\n") {
		return "", true, fmt.Errorf("%s 损坏（应为单行 %s<n>）: %q", rel, layoutPrefix, string(data))
	}
	return v, true, nil
}

// parseLayoutNum 解析 TEMPLATE_LAYOUT_V<n> 尾数 n（十进制数值比较的锚：
// 字典序在 V10 vs V9 会静默反转方向，正踩「漂移静默放行」反目标）；
// 前缀不符或尾数非数字均为损坏。
func parseLayoutNum(v string) (int, error) {
	if !strings.HasPrefix(v, layoutPrefix) {
		return 0, fmt.Errorf("版本串 %q 缺 %s 前缀（损坏）", v, layoutPrefix)
	}
	n, err := strconv.Atoi(v[len(layoutPrefix):])
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("版本串 %q 尾数非正整数（损坏）", v)
	}
	return n, nil
}

// EnsureLayoutCompatible 三向对拍 + 缺失语义：
//   - 模板 > mooth → error（升级方向硬报错，杀伤链确定：旧 mooth 不懂新
//     结构；文案含可粘贴重装指令 InstallHint）；
//   - 模板 < mooth → warning 放行（降级方向没有确定杀伤链，硬报错会误伤
//     兼容场景；兼容与否由编译收尾裁决）；
//   - 相等 → 静默放行；
//   - 标记缺失 → warning 放行（静默跳过是反目标，警告必须打）；
//   - 标记损坏 → error。
//
// warning 非空 = 放行（cmd 层打 ⚠️ 继续）；err 非空 = 硬报错（cmd 层退出）。
// 调用时机：各生成命令 Run 体最开头、先于一切校验与写盘（版本不匹配时
// 模板仓零改动）。
func EnsureLayoutCompatible(repoRoot string) (string, error) {
	mark, found, err := ReadLayoutMark(repoRoot)
	if err != nil {
		return "", err
	}
	if !found {
		return fmt.Sprintf("未找到 %s，跳过版本对拍（模板仓过旧或 cwd 非模板仓根），编译收尾将兜底", moothpaths.LayoutFile), nil
	}
	tmplNum, err := parseLayoutNum(mark)
	if err != nil {
		return "", err
	}
	moothNum, err := parseLayoutNum(newmod.TemplateLayoutVersion)
	if err != nil {
		return "", fmt.Errorf("mooth 自身版本串异常: %w", err)
	}
	switch {
	case tmplNum > moothNum:
		return "", fmt.Errorf("模板仓结构 %s 高于本 mooth 支持的 %s：请执行 %s 重装后重试", mark, newmod.TemplateLayoutVersion, InstallHint)
	case tmplNum < moothNum:
		return fmt.Sprintf("模板仓结构 %s 旧于 mooth 支持的 %s（建议 git pull 模板仓），兼容性由编译收尾兜底", mark, newmod.TemplateLayoutVersion), nil
	default:
		return "", nil
	}
}
