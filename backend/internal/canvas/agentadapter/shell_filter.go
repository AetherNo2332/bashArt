package agentadapter

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FilterLines 实现管道 head/tail：解析行数、切行、可选加行号。
func FilterLines(name string, args []string, numbered bool, input string) (string, error) {
	count, rest := 10, make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "-n" && i+1 < len(args) {
			value, err := strconv.Atoi(args[i+1])
			if err != nil || value < 0 {
				return "", commandError("command", "invalid_value", "head/tail 的 -n 需要非负整数")
			}
			count = value
			i++
			continue
		}
		if args[i] == "-n" {
			numbered = true
			continue
		}
		// 词法层把 head -n N 的 -n 抽成 Number 标志，只把 N 留给 Args；
		// head -N 则整段留在 Args。两者都是行数，不是路径。
		digits := args[i]
		if strings.HasPrefix(digits, "-") && len(digits) > 1 {
			digits = digits[1:]
		}
		if value, err := strconv.Atoi(digits); err == nil && value >= 0 {
			count = value
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) != 0 {
		return "", commandError("command", "invalid_value", "管道过滤段不接受额外路径")
	}
	lines := SplitLines(input)
	if count < len(lines) {
		if name == "tail" {
			lines = lines[len(lines)-count:]
		} else {
			lines = lines[:count]
		}
	}
	result := strings.Join(lines, "\n")
	if numbered {
		result = NumberLines(result)
	}
	return result, nil
}

// FilterGrep 实现管道 grep：多模式命中且输出 路径[:行号]:文本。
func FilterGrep(args []string, numbered bool, source, input string) (string, error) {
	patterns := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "-n" {
			numbered = true
			continue
		}
		patterns = append(patterns, arg)
	}
	if len(patterns) == 0 {
		return "", commandError("command", "invalid_value", "grep 需要匹配模式")
	}
	out := make([]string, 0)
	for index, line := range SplitLines(input) {
		for _, pattern := range patterns {
			if strings.Contains(line, pattern) {
				prefix := source
				if numbered {
					prefix += ":" + strconv.Itoa(index+1)
				}
				out = append(out, prefix+":"+line)
				break
			}
		}
	}
	return strings.Join(out, "\n"), nil
}

// FilterText 是管道过滤段的唯一入口：head/tail/grep/wc。
// source 是过滤段的命令原文，input 是上一段交付的文本。
func FilterText(name string, args []string, numbered bool, source, input string) (string, error) {
	switch name {
	case "head", "tail":
		return FilterLines(name, args, numbered, input)
	case "grep":
		return FilterGrep(args, numbered, source, input)
	case "wc":
		lines := SplitLines(input)
		words := 0
		for _, line := range lines {
			words += len(strings.Fields(line))
		}
		return fmt.Sprintf("%d %d %d %s", len(lines), words, utf8.RuneCountInString(input), source), nil
	default:
		return "", commandError("command", "unsupported", fmt.Sprintf("%q 不能作为管道过滤器", name))
	}
}
