package preflight

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// BuildVerify 收尾编译自检（E 波乙）：在 repoRoot 跑 go build ./...，
// stdout/stderr 合并透传进报错（语义形态仿 engineenable.runGo，本包自持一份
// 不反向 import——engineenable 是引擎接线专用语义）。失败语义沿用 A 波：
// 产物保留不回滚，报错指路。调用时机：各生成命令成功路径末尾（最终 ✅ 前）。
// hermetic（终审 Critical #1）：-o 临时目录——go build 在单 main 包目录会把
// 可执行文件写到 cwd，受检仓（fixture/模板仓单包场景）会被留下产物；产物与
// 验证无关，验证完即弃，受检目录零写入。
func BuildVerify(repoRoot string) error {
	outDir, err := os.MkdirTemp("", "mooth-buildverify-")
	if err != nil {
		return fmt.Errorf("建临时编译目录失败: %w", err)
	}
	defer os.RemoveAll(outDir)

	cmd := exec.Command("go", "build", "-o", outDir, "./...")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	return fmt.Errorf("产物已生成但未过编译: go build ./... 失败\n%s\n常见原因: 模板仓版本漂移（mooth doctor 定位）、与手工改动冲突、或 cwd 非 Go module（生成命令须在模板仓根执行）；产物已保留未回滚，修复后可手动 go build 验证",
		strings.TrimSpace(string(out)))
}
