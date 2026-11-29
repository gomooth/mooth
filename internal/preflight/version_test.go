package preflight

import (
	"testing"
)

// TestResolveModuleVersion module 版本解析：go test 编译的二进制 ReadBuildInfo
// 为 (devel) → 回退 "dev"；核心契约是恒非空且不 panic（go install 产物读出
// 真实 tag 版本的行为在 fresh-clone 终验矩阵人工覆盖——单测进程内无法伪造
// 非 devel 的 buildinfo）。
func TestResolveModuleVersion(t *testing.T) {
	got := ResolveModuleVersion()
	if got == "" {
		t.Error("ResolveModuleVersion 不应返回空串（devel 应回退 dev）")
	}
}
