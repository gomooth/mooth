// Package ecode demo 模块私有错误码（spec §9.4，号段 7xxx）。
// 通用 3xxx/4xxx 见 shared/ecode；本模块码从 700001 起递增。
package ecode

import "github.com/gomooth/xerror/xcode"

// NOTE: 模块业务错误码（7xxx 段，文案登记进模块 langs/）
var DemoInternalError = xcode.NewWithMessage(700001, "demo 模块内部错误")
