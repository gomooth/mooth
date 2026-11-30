package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gomooth/mooth/internal/importfmt"
)

// TestGoimportsClean 仓内 Go 源（含 testdata golden fixture）import 归一卫生
// 门禁：逐文件 importfmt.Format 幂等比对，非典范即失败并列出脏文件。
// 与生成链收尾同口径（gofmt 超集 + import 三段归位；Format 不做增删，golden
// 的模板预留 import 也在检查范围）——防注释排版与 import 落组类回退（生成器
// 改写产物经收尾后，仓内任何 .go 都应保持典范形态）。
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
		processed, perr := importfmt.Format(path, src)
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
		t.Errorf("import 归一非典范文件 %d 份（生成链同口径，逐文件 importfmt.Format 修正）:\n%s",
			len(dirty), strings.Join(dirty, "\n"))
	}
}
