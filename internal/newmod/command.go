// Package newmod 实现 mooth new-module / add-face 子命令的参数校验与模块树渲染
// （实施计划 Task M2-M5）。生成的模块结构与 quick-server-template 的
// modules/ 目录解剖一致。
package newmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Face 模块面：合法面集合（Global Constraints：user/admin/openapi/job/consumer）。
type Face string

// 合法面集合。
const (
	FaceUser     Face = "user"
	FaceAdmin    Face = "admin"
	FaceOpenAPI  Face = "openapi"
	FaceJob      Face = "job"
	FaceConsumer Face = "consumer"
)

// AllFaces 全部合法面（顺序即交互式多选默认展示序）。
var AllFaces = []Face{FaceUser, FaceAdmin, FaceOpenAPI, FaceJob, FaceConsumer}

// validFaces 合法面查表。
var validFaces = func() map[Face]bool {
	m := make(map[Face]bool, len(AllFaces))
	for _, f := range AllFaces {
		m[f] = true
	}
	return m
}()

// DefaultModulesDir 目标模块目录（相对当前工作目录，模板仓根）。
const DefaultModulesDir = "modules"

// TemplateLayoutVersion 生成的模块结构版本（与 quick-server-template 配套发布，
// ：mooth 与模板同版本配套，漂移由「生成物必须过守护测试」兜底）。
const TemplateLayoutVersion = "TEMPLATE_LAYOUT_V6"

// Options new-module 命令参数（M2：仅参数层，渲染由 M3 的 Render 消费）。
type Options struct {
	// Name 模块名：小写字母数字、字母开头、非保留包名（成为包名与目录名）。
	Name string
	// Faces 面集合：至少一面，值域 AllFaces，不含重复。
	Faces []Face
	// EcodeStart ecode 模块序号（两位段）：0 = 自动扫描分配；手动指定 11-99
	//（4 位段与 6 位消息码为平台保留，模块码五位制 10001-99999）。
	EcodeStart int
	// ModulesDir 目标 modules 目录；空串按 DefaultModulesDir。
	ModulesDir string
}

// reservedNames 不能用作模块名的包名（生成 package <name>；main 会与程序入口冲突）。
var reservedNames = map[string]bool{"main": true}

// ParseFaces 解析逗号分隔的面名列表：空串返回空切片（缺省，由命令层走交互式询问）；
// 非法面名、大小写不符或重复面均报错（显式笔误提示优于静默纠正）。
func ParseFaces(s string) ([]Face, error) {
	if s == "" {
		return nil, nil
	}
	seen := make(map[Face]bool)
	var faces []Face
	for _, part := range splitAndTrim(s) {
		f := Face(part)
		if !validFaces[f] {
			return nil, fmt.Errorf("非法面名 %q，合法值: %s", part, joinFaces())
		}
		if seen[f] {
			return nil, fmt.Errorf("面 %q 重复声明", part)
		}
		seen[f] = true
		faces = append(faces, f)
	}
	return faces, nil
}

// Validate 校验参数：模块名规则、面集合、重名目录（不覆盖，Review Focus #1）、号段范围。
func (o Options) Validate() error {
	if err := validateName(o.Name); err != nil {
		return err
	}
	if len(o.Faces) == 0 {
		return fmt.Errorf("面集合不能为空：至少选择一个面（合法值: %s）", joinFaces())
	}
	seen := make(map[Face]bool, len(o.Faces))
	for _, f := range o.Faces {
		if !validFaces[f] {
			return fmt.Errorf("非法面名 %q，合法值: %s", f, joinFaces())
		}
		if seen[f] {
			return fmt.Errorf("面 %q 重复声明", f)
		}
		seen[f] = true
	}
	if o.EcodeStart != 0 && (o.EcodeStart < minSegment || o.EcodeStart > maxSegment) {
		return fmt.Errorf("--ecode-start 取值 0（自动分配）或 11-99（模块码五位制 11001-99999；10 段 10000-10999 为族平台码、6 位为市场模块码保留）")
	}

	dir := o.ModulesDir
	if dir == "" {
		dir = DefaultModulesDir
	}
	if _, err := os.Stat(filepath.Join(dir, o.Name)); err == nil {
		return fmt.Errorf("模块 %s 已存在于 %s（不覆盖，如需调整请用 add-face）", o.Name, filepath.Join(dir, o.Name))
	}
	return nil
}

// validateName 模块名规则：非空、小写字母数字、字母开头、非保留包名。
func validateName(name string) error {
	if name == "" {
		return fmt.Errorf("模块名不能为空")
	}
	if reservedNames[name] {
		return fmt.Errorf("模块名 %q 是保留包名", name)
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return fmt.Errorf("模块名 %q 不能以数字开头（将作为包名）", name)
			}
		default:
			return fmt.Errorf("模块名 %q 只能包含小写字母数字", name)
		}
	}
	return nil
}

// splitAndTrim 逗号切分并去首尾空白，跳过空段。
func splitAndTrim(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// joinFaces 合法面列表（错误信息用）。
func joinFaces() string {
	names := make([]string, len(AllFaces))
	for i, f := range AllFaces {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}
