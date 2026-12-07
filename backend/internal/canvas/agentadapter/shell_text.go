package agentadapter

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/canvas/document"
)

// SplitLines 按画布值语义切行：去掉 CR、丢末尾一个 LF，空值返回 nil。
func SplitLines(text string) []string {
	return document.ValueLines(text)
}

// NumberLines 给每行加 1 起的行号，用 tab 与原文分隔。
func NumberLines(text string) string {
	lines := strings.Split(text, "\n")
	var out strings.Builder
	for index, line := range lines {
		out.WriteString(strconv.Itoa(index+1) + "\t" + line + "\n")
	}
	return strings.TrimRight(out.String(), "\n")
}

// ValueText 是画布字段值的唯一文本口径：标量按原文，结构体按缩进 JSON。
func ValueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		encoded, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

// Truncate 按 rune 截断并追加统一的截断标记。
func Truncate(text string, limit int) (string, bool) {
	if utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	runes := []rune(text)
	return string(runes[:limit]) + "\n# 输出已截断", true
}

// NormalizePath 是画布路径归一化的唯一实现：统一分隔符、去掉 ./ 与前导 /、压缩 //。
func NormalizePath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.ReplaceAll(path, "\\", "/")
	for _, prefix := range []string{"./", "/"} {
		for strings.HasPrefix(path, prefix) {
			path = strings.TrimPrefix(path, prefix)
		}
	}
	for strings.Contains(path, "//") {
		path = strings.Replace(path, "//", "/", -1)
	}
	return strings.TrimSuffix(path, "/")
}

// GlobMatch 按路径段匹配：* 段内、? 单字符、** 跨段。
func GlobMatch(pattern, path string) bool {
	return globSegments(strings.Split(pattern, "/"), strings.Split(path, "/"))
}

func globSegments(pattern, path []string) bool {
	if len(pattern) == 0 {
		return len(path) == 0
	}
	if pattern[0] == "**" {
		for index := 0; index <= len(path); index++ {
			if globSegments(pattern[1:], path[index:]) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 || !globSegment(pattern[0], path[0]) {
		return false
	}
	return globSegments(pattern[1:], path[1:])
}

func globSegment(pattern, text string) bool {
	p, t := []rune(pattern), []rune(text)
	pi, ti, star, mark := 0, 0, -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star = pi
			mark = ti
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
