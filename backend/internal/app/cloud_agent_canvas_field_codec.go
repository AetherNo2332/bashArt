package app

// 字段文件编解码规则已经下沉到 internal/canvas/agentadapter；app 只保留旧名字，
// 让字段索引、sed/edit 写路径与既有测试继续走同一条解码实现。
import (
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/capability"
)

// canvasShellDecodeFieldValue 按字段声明解码一份字段文件原文。
func canvasShellDecodeFieldValue(field capability.Field, ext, raw string) (any, error) {
	return agentadapter.DecodeFieldValue(field, ext, raw)
}

// canvasShellDecodeFieldValueRaw 与 canvasShellDecodeFieldValue 相同，但不剥引号。
func canvasShellDecodeFieldValueRaw(field capability.Field, ext, raw string) (any, error) {
	return agentadapter.DecodeFieldValueRaw(field, ext, raw)
}

// canvasShellStripOneQuotePair 剥掉首尾同一对引号（只剥一层，不做 \n 转义）。
func canvasShellStripOneQuotePair(raw string) string {
	return agentadapter.StripOneQuotePair(raw)
}

// canvasShellDecodeStringList 把 .list 正文按「一行一项」切分。
func canvasShellDecodeStringList(raw string) []any {
	return agentadapter.DecodeStringList(raw)
}
