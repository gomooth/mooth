package marketmod

import (
	"fmt"
	"os/exec"
)

// DefaultVerify 默认验证器：go mod tidy → go build ./... → go test ./...
// （cmd.Dir=root，失败带输出摘要——同步全绿才落提交的地基）。
func DefaultVerify(root string) error {
	steps := []struct {
		name string
		args []string
	}{
		{"go mod tidy", []string{"mod", "tidy"}},
		{"go build ./...", []string{"build", "./..."}},
		{"go test ./...", []string{"test", "./..."}},
	}
	for _, s := range steps {
		cmd := exec.Command("go", s.args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s 失败: %w\n%s", s.name, err, out)
		}
	}
	return nil
}
