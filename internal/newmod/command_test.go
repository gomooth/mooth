package newmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseFaces 逗号分隔面名解析：合法多面、非法面名列出合法值、重复面报错、空串为缺省。
func TestParseFaces(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []Face
		wantErr string
	}{
		{name: "合法双面", input: "user,admin", want: []Face{FaceUser, FaceAdmin}},
		{name: "合法全五面", input: "user,admin,openapi,job,consumer", want: []Face{FaceUser, FaceAdmin, FaceOpenAPI, FaceJob, FaceConsumer}},
		{name: "空串为缺省走交互", input: "", want: nil},
		{name: "非法面名列出合法值", input: "user,grpc", wantErr: "grpc"},
		{name: "大写面名非法", input: "User", wantErr: "User"},
		{name: "重复面报错", input: "user,user", wantErr: "重复"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseFaces(tt.input)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("ParseFaces(%q) 应报错，实际 nil（got=%v）", tt.input, got)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("错误信息应含 %q，实际: %v", tt.wantErr, err)
				}
				// 非法面名的错误必须列出全部合法值（Review Focus #4）
				if tt.name == "非法面名列出合法值" {
					for _, v := range []string{"user", "admin", "openapi", "job", "consumer"} {
						if !strings.Contains(err.Error(), v) {
							t.Errorf("非法面名错误应列出合法值 %q，实际: %v", v, err)
						}
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseFaces(%q) 不应报错: %v", tt.input, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("ParseFaces(%q) = %v，期望 %v", tt.input, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("ParseFaces(%q)[%d] = %v，期望 %v", tt.input, i, got[i], tt.want[i])
				}
			}
		})
	}
}

// TestValidateName 模块名规则：小写字母数字、字母开头、非保留字。
func TestValidateName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "纯小写字母", input: "order", wantErr: false},
		{name: "小写字母加数字", input: "order2", wantErr: false},
		{name: "空名", input: "", wantErr: true},
		{name: "大写字母", input: "Order", wantErr: true},
		{name: "连字符", input: "order-x", wantErr: true},
		{name: "下划线", input: "order_x", wantErr: true},
		{name: "数字开头", input: "2order", wantErr: true},
		{name: "中文", input: "订单", wantErr: true},
		{name: "保留包名 main", input: "main", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := Options{Name: tt.input, Faces: []Face{FaceUser}, ModulesDir: t.TempDir()}
			err := opts.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate(name=%q) err = %v，期望报错 %v", tt.input, err, tt.wantErr)
			}
		})
	}
}

// TestValidateFaces 面集合校验：空集合报错（至少一面）、非法面报错。
func TestValidateFaces(t *testing.T) {
	opts := Options{Name: "order", Faces: nil, ModulesDir: t.TempDir()}
	if err := opts.Validate(); err == nil || !strings.Contains(err.Error(), "面") {
		t.Errorf("零面模块应报错，实际: %v", err)
	}

	opts = Options{Name: "order", Faces: []Face{Face("grpc")}, ModulesDir: t.TempDir()}
	if err := opts.Validate(); err == nil {
		t.Error("非法面应报错")
	}
}

// TestValidateModuleExists 重名模块必须拒绝（不覆盖，Review Focus #1）。
func TestValidateModuleExists(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "order"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "order", Faces: []Face{FaceUser}, ModulesDir: dir}
	err := opts.Validate()
	if err == nil {
		t.Fatal("已存在模块目录应拒绝，实际 nil")
	}
	if !strings.Contains(err.Error(), "order") {
		t.Errorf("错误信息应含模块名 order，实际: %v", err)
	}

	// 不存在的模块名应通过
	opts = Options{Name: "fresh", Faces: []Face{FaceUser}, ModulesDir: dir}
	if err := opts.Validate(); err != nil {
		t.Errorf("新模块名不应报错: %v", err)
	}
}

// TestValidateEcodeStart 模块序号参数：0 为自动分配；11-99 合法（边界含）；
// 旧制式值 5-10、越界 100、负值拒绝（10 段属族平台码）。
func TestValidateEcodeStart(t *testing.T) {
	for _, n := range []int{0, 11, 50, 99} {
		opts := Options{Name: "order", Faces: []Face{FaceUser}, EcodeStart: n, ModulesDir: t.TempDir()}
		if err := opts.Validate(); err != nil {
			t.Errorf("ecode-start=%d 不应报错: %v", n, err)
		}
	}
	for _, n := range []int{5, 9, 10, 100, -1} {
		opts := Options{Name: "order", Faces: []Face{FaceUser}, EcodeStart: n, ModulesDir: t.TempDir()}
		if err := opts.Validate(); err == nil {
			t.Errorf("ecode-start=%d 应报错（0=自动，合法段 11-99）", n)
		}
	}
}

// TestValidateDefaultModulesDir ModulesDir 缺省时按当前目录下 modules/ 检测重名。
func TestValidateDefaultModulesDir(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	if err := os.MkdirAll(filepath.Join("modules", "order"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := Options{Name: "order", Faces: []Face{FaceUser}}
	if err := opts.Validate(); err == nil {
		t.Error("缺省 ModulesDir 下已存在 order 应拒绝")
	}
}
