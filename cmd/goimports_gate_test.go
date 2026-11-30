package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/tools/imports"
)

// TestGoimportsClean 仓内 Go 源（含 testdata golden fixture）goimports 卫生
// 门禁：逐文件 imports.Process 幂等比对，非典范即失败并列出脏文件。
// 与模板仓 make fmt 同口径（gofmt 超集 + import 分组排序归位）——防注释排版
// 与 import 落组类回退（生成器改写产物经 imports.Process 收尾后，仓内任何
// .go 都应保持典范形态）。
func TestGoimportsClean(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件")
	}
	root := filepath.Join(filepath.Dir(thisFile), "..")

	var dirty []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".superpowers":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		processed, perr := imports.Process(path, src, nil)
		if perr != nil {
			// 语法非法的文件由各自的生成/编译测试把关；此处只管格式典范
			return nil
		}
		if string(processed) != string(src) {
			rel, _ := filepath.Rel(root, path)
			dirty = append(dirty, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk 失败: %v", err)
	}
	if len(dirty) > 0 {
		t.Errorf("goimports 非典范文件 %d 份（make 同口径，跑 goimports -w 修正）:\n%s",
			len(dirty), strings.Join(dirty, "\n"))
	}
}
