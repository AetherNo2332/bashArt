package agentadapter

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/canvas/capability"
)

// FieldSuffix 是字段 Kind → 文件后缀的唯一映射。新增字段只声明 Kind，
// 后缀自动确定；不存在第二张后缀表。
func FieldSuffix(kind string) (string, bool) {
	switch kind {
	case capability.KindString:
		return ".txt", true
	case capability.KindNumber:
		return ".num", true
	case capability.KindBoolean:
		return ".bool", true
	case capability.KindStrings:
		return ".list", true
	case capability.KindMap, capability.KindCollection:
		return ".json", true
	}
	return "", false
}

// DecodeFieldValue 按字段声明解码一份字段文件原文，并剥掉模型手打的一层引号。
//
// ext 是带点后缀（".txt"）；raw 是文件正文（heredoc 已剥掉末尾分隔符，保留正文换行）。
// 返回值已经过 Field.Coerce：Bounds / Enum / MaxItems / Normalize 都在这里生效。
func DecodeFieldValue(field capability.Field, ext, raw string) (any, error) {
	return DecodeFieldValueRaw(field, ext, StripOneQuotePair(raw))
}

// DecodeFieldValueRaw 与 DecodeFieldValue 相同，但不剥引号。
//
// heredoc 与 sed 的值是「字段文件正文本身」：heredoc 逐字节写、sed 在原值上替换，
// 两者都不该经过「模型手打的引号」那层容错。
func DecodeFieldValueRaw(field capability.Field, ext, raw string) (any, error) {
	want, ok := FieldSuffix(field.Kind)
	if !ok {
		return nil, fmt.Errorf("字段 %s 的类型 %q 没有对应的文件后缀", field.Label, field.Kind)
	}
	if !strings.EqualFold(ext, want) {
		return nil, fmt.Errorf("字段 %s 的类型是 %s，后缀应是 %s（收到 %s）", field.Label, field.Kind, want, ext)
	}
	var value any
	switch field.Kind {
	case capability.KindString:
		value = raw
	case capability.KindNumber:
		number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("字段 %s 需要数字，例如 3（收到 %q）", field.Label, strings.TrimSpace(raw))
		}
		value = number
	case capability.KindBoolean:
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "on", "是":
			value = true
		case "false", "off", "否":
			value = false
		default:
			return nil, fmt.Errorf("字段 %s 需要布尔值 true / false（也接受 on/off、是/否），收到 %q", field.Label, strings.TrimSpace(raw))
		}
	case capability.KindStrings:
		value = DecodeStringList(raw)
	case capability.KindMap:
		object := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &object); err != nil {
			return nil, fmt.Errorf("字段 %s 需要单层 JSON 对象，例如 {\"key\":\"value\"}：%s", field.Label, err.Error())
		}
		value = object
	case capability.KindCollection:
		items := []any{}
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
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

// StripOneQuotePair 剥掉首尾同一对引号（只剥一层，不做 \n 转义）。
//
// 模型经常把值写成 "16:9"；剥一层让「复制一段带引号的 JSON 片段」也能直接写进
// string 字段。只剥一层是刻意的：正文真的以引号开头时，两层引号只应去掉一层。
func StripOneQuotePair(raw string) string {
	if len(raw) < 2 {
		return raw
	}
	first, last := raw[0], raw[len(raw)-1]
	if first == last && (first == '"' || first == '\'') {
		return raw[1 : len(raw)-1]
	}
	return raw
}

// DecodeStringList 把 .list 正文按「一行一项」切分。
//
// 空值 = 空数组；末尾一个 LF 不产生额外一项；行内不做空格分词——行内值整体算一项。
func DecodeStringList(raw string) []any {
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
