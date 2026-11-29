// Package genrepo 产物依赖闭环（复验缺陷 #1）：decimal 列类型的产物会 import
// github.com/shopspring/decimal（generator 只管 import 行——A 波收尾税消除
// 覆盖了 gofmt/挂载锚/migrate 登记，依赖拉取不在其列），fresh clone 的
// go.mod 无该依赖时收尾编译必红。本文件补齐闭环：判定（UsesImport/
// MissingImports 纯函数）+ 执行（EnsureImports 幂等 go get + tidy——语义
// 形态对齐 engineenable.Enable 的 ①③ 两步）。
package genrepo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// UsesImport walk 扫 dir 下 .go 文件（非注释行）是否引用 pkg import；
// 目录不存在/空返回 false 不报错（判定层容错，执行层按 false 零动作）。
func UsesImport(dir, pkg string) bool {
	found := false
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || found {
			return err
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		for _, line := range strings.Split(string(data), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(trimmed, `"`+pkg+`"`) {
				found = true
				return nil
			}
		}
		return nil
	})
	return found
}

// MissingImports 返回 imports 中 go.mod 尚未依赖的子集（行级子串——require
// 块/单行 require 均命中；go.mod 不存在视为全缺失）。
func MissingImports(projectRoot string, imports []string) []string {
	data, err := os.ReadFile(filepath.Join(projectRoot, "go.mod"))
	src := string(data)
	if err != nil {
		return append([]string(nil), imports...)
	}
	var missing []string
	for _, imp := range imports {
		if !strings.Contains(src, imp) {
			missing = append(missing, imp)
		}
	}
	return missing
}

// EnsureImports 幂等依赖补齐：go.mod 已含全部 imports 时零动作；缺失项
// go get <pkg>@latest + go mod tidy（stdout/stderr 合并透传进报错——
// engineenable.runGo 语义）。产物保留不回滚原则不变：失败指路手动补。
func EnsureImports(projectRoot string, imports []string) error {
	missing := MissingImports(projectRoot, imports)
	if len(missing) == 0 {
		return nil
	}
	for _, imp := range missing {
		fmt.Printf("📦 补齐产物依赖: %s\n", imp)
		cmd := exec.Command("go", "get", imp+"@latest")
		cmd.Dir = projectRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go get %s 失败（产物已生成未回滚，可手动补依赖）: %w\n%s", imp, err, strings.TrimSpace(string(out)))
		}
	}
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = projectRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go mod tidy 失败（依赖已 get，产物未回滚）: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
