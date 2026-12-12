// Package relmod 市场模块发布引擎（`mooth release-module` 的核心）：
// 一个模块一版，校验链把「声明 version、CHANGELOG 归档、tag」三者锁成
// 一致——声明由本命令写入（拒绝手改）、未发布节归档为版本节、附注 tag
// 承载版本事实。Prepare 跑完全部校验零写盘；Release 校验通过后按固定
// 次序落盘（声明 → 归档 → 单提交 → 附注 tag），失败恢复与补救指引见
// write.go。
package relmod
