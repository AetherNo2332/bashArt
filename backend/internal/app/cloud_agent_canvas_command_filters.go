package app

import (
	"strconv"
	"strings"
)

func canvasCommandFilterLines(name string, args []string, numbered bool, input string) (string, error) {
	count, rest := 10, make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "-n" && i+1 < len(args) {
			value, err := strconv.Atoi(args[i+1])
			if err != nil || value < 0 {
				return "", canvasCommandError("command", "invalid_value", "head/tail 的 -n 需要非负整数")
			}
			count = value
			i++
			continue
		}
		if args[i] == "-n" {
			numbered = true
			continue
		}
		// 4AI 词法层把 head -n N 的 -n 抽成 Number 标志，只把 N 留给 Args；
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
		return "", canvasCommandError("command", "invalid_value", "管道过滤段不接受额外路径")
	}
	lines := canvasCommandSplitLines(input)
	if count < len(lines) {
		if name == "tail" {
			lines = lines[len(lines)-count:]
		} else {
			lines = lines[:count]
		}
	}
	result := strings.Join(lines, "\n")
	if numbered {
		result = canvasCommandNumberLines(result)
	}
	return result, nil
}

func canvasCommandFilterGrep(args []string, numbered bool, source, input string) (string, error) {

	patterns := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "-n" {
			numbered = true
			continue
		}
		patterns = append(patterns, arg)
	}
	if len(patterns) == 0 {
		return "", canvasCommandError("command", "invalid_value", "grep 需要匹配模式")
	}
	out := make([]string, 0)
	for index, line := range canvasCommandSplitLines(input) {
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
