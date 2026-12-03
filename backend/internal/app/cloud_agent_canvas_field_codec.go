// 字段文件编解码：把字段文件的原文按声明解码成契约类型的值。
//
// 只做「解码 + 校验」，不做写入：写入口由 D 面接在 Field.Write 上。后缀与 Kind 的
// 对应关系只有 canvasShellFieldSuffix 一处实现，这里用它做双重校验——文件名说是什么
// 类型、声明说是什么类型，两者必须一致，否则模型会以为写进去了而值根本没落库。
package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/canvas/capability"
)

// canvasShellDecodeFieldValue 按字段声明解码一份字段文件原文。
//
// ext 是带点后缀（".txt"）；raw 是文件正文（heredoc 已剥掉末尾分隔符，保留正文换行）。
// 返回值已经过 Field.Coerce：Bounds / Enum / MaxItems / Normalize 都在这里生效，
// 调用方拿到的是可以直接交给 Field.Write 的值。
func canvasShellDecodeFieldValue(field capability.Field, ext, raw string) (any, error) {
	return canvasShellDecodeFieldValueRaw(field, ext, canvasShellStripOneQuotePair(raw))
}

// canvasShellDecodeFieldValueRaw 与 canvasShellDecodeFieldValue 相同，但不剥引号。
//
// heredoc 与 sed 的值是「字段文件正文本身」：heredoc 逐字节写、sed 在原值上替换，
// 两者都不该经过「模型手打的引号」那层容错。只有 `edit <fieldfile> <value>` 走剥一层。
func canvasShellDecodeFieldValueRaw(field capability.Field, ext, raw string) (any, error) {
	want, ok := canvasShellFieldSuffix(field.Kind)
	if !ok {
		return nil, fmt.Errorf("字段 %s 的类型 %q 没有对应的文件后缀", field.Label, field.Kind)
	}
	if !strings.EqualFold(ext, want) {
		return nil, fmt.Errorf("字段 %s 的类型是 %s，后缀应是 %s（收到 %s）", field.Label, field.Kind, want, ext)
	}
	text := raw
	var value any
	switch field.Kind {
	case capability.KindString:
		value = text
	case capability.KindNumber:
		number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return nil, fmt.Errorf("字段 %s 需要数字，例如 3（收到 %q）", field.Label, strings.TrimSpace(text))
		}
		value = number
	case capability.KindBoolean:
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "true", "on", "是":
			value = true
		case "false", "off", "否":
			value = false
		default:
			return nil, fmt.Errorf("字段 %s 需要布尔值 true / false（也接受 on/off、是/否），收到 %q", field.Label, strings.TrimSpace(text))
		}
	case capability.KindStrings:
		value = canvasShellDecodeStringList(text)
	case capability.KindMap:
		object := map[string]any{}
		if err := json.Unmarshal([]byte(text), &object); err != nil {
			return nil, fmt.Errorf("字段 %s 需要单层 JSON 对象，例如 {\"key\":\"value\"}：%s", field.Label, err.Error())
		}
		value = object
	case capability.KindCollection:
		items := []any{}
		if err := json.Unmarshal([]byte(text), &items); err != nil {
			return nil, fmt.Errorf("字段 %s 需要 JSON 数组，例如 [{\"key\":\"value\"}]：%s", field.Label, err.Error())
		}
		value = items
	default:
		return nil, fmt.Errorf("字段 %s 的类型契约无效", field.Label)
	}
	coerced, err := field.Coerce(value, field.Label)
	if err != nil {
		return nil, err
	}
	return coerced, nil
}

// canvasShellStripOneQuotePair 剥掉首尾同一对引号（只剥一层，不做 \n 转义）。
//
// 模型经常把值写成 "16:9"；剥一层让「复制一段带引号的 JSON 片段」也能直接写进
// string 字段。只剥一层是刻意的：正文真的以引号开头时，两层引号只应去掉一层。
func canvasShellStripOneQuotePair(raw string) string {
	if len(raw) < 2 {
		return raw
	}
	first, last := raw[0], raw[len(raw)-1]
	if first == last && (first == '"' || first == '\'') {
		return raw[1 : len(raw)-1]
	}
	return raw
}

// canvasShellDecodeStringList 把 .list 正文按「一行一项」切分（06 F13）。
//
// 空值 = 空数组；末尾一个 LF 不产生额外一项；行内不做空格分词——行内值整体算一项。
func canvasShellDecodeStringList(raw string) []any {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if text == "" {
		return []any{}
	}
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	lines := strings.Split(text, "\n")
	items := make([]any, 0, len(lines))
	for _, line := range lines {
		items = append(items, line)
	}
	return items
}
