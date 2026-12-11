package modver

import (
	"fmt"
	"regexp"
	"strings"
)

// Head 未发版模块的「当前主干」引用名（不分大小写识别）。
const Head = "HEAD"

// versionRe 模块版本字面量形态：三段数字 + 可选预发布段（不含构建元数据）。
var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)

// tagRe 模块版本 tag 形态：<模块名>/v<版本>。
var tagRe = regexp.MustCompile(`^v(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)$`)

// Tag 生成模块版本 tag 名：<模块名>/v<版本>。
func Tag(name, version string) string {
	return name + "/v" + version
}

// ParseTag 解析模块版本 tag：仅接受 <name>/v<版本> 形态，返回去 v 的版本号。
func ParseTag(name, tag string) (version string, ok bool) {
	prefix := name + "/"
	if !strings.HasPrefix(tag, prefix) {
		return "", false
	}
	m := tagRe.FindStringSubmatch(strings.TrimPrefix(tag, prefix))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Normalize 归一用户输入的模块版本：接受 1.2.0 / v1.2.0 / rbac/v1.2.0
// （首尾空白先去掉）；HEAD 不分大小写时返回 ref == Head；其余报错。
func Normalize(name, in string) (ref, version string, head bool, err error) {
	in = strings.TrimSpace(in)
	if strings.EqualFold(in, Head) {
		return Head, "", true, nil
	}
	if strings.HasPrefix(in, name+"/") {
		if v, ok := ParseTag(name, in); ok {
			return name + "/v" + v, v, false, nil
		}
		return "", "", false, fmt.Errorf("非法版本输入 %q：期望 <版本> / v<版本> / %s/v<版本>", in, name)
	}
	v := strings.TrimPrefix(in, "v")
	if !versionRe.MatchString(v) {
		return "", "", false, fmt.Errorf("非法版本输入 %q：期望 <版本> / v<版本> / %s/v<版本>", in, name)
	}
	return name + "/v" + v, v, false, nil
}
