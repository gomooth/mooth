package preflight

import "runtime/debug"

// ResolveModuleVersion 解析当前 mooth 二进制的 module 版本（E 波 G1）：go
// install 产物经 debug.ReadBuildInfo 拿真实 tag 版本（如 v0.1.0）；源码构建
// （go build / go test）ReadBuildInfo 为 (devel)，回退 "dev"。doctor 的
// mooth 自身检查与 cmd --version 共用（internal 不得 import cmd，故落本包）。
func ResolveModuleVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}
