package preset

import (
	"fmt"
	"sort"
	"strings"
)

// OutOfScopeError 是配方声明超出平台可编译工具全集的结论。
type OutOfScopeError struct {
	Tools []string
}

func (e *OutOfScopeError) Error() string {
	return "配方声明了平台没有的工具：" + strings.Join(e.Tools, "、")
}

// NormalizeToolNames 归一化配方声明的工具名：去空、去重、保持声明顺序。
func NormalizeToolNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// UnknownToolNames 返回声明里平台没有的工具名（声明顺序、去空去重）。
func UnknownToolNames(declared []string, allowed map[string]bool) []string {
	out := make([]string, 0, len(declared))
	for _, name := range NormalizeToolNames(declared) {
		if !allowed[name] {
			out = append(out, name)
		}
	}
	return out
}

// ValidateScope 拒绝任何超出平台工具全集的声明；越界是作者契约错误，不能
// 静默裁剪成"能编译多少算多少"。
func ValidateScope(declared []string, allowed map[string]bool) error {
	if unknown := UnknownToolNames(declared, allowed); len(unknown) > 0 {
		return &OutOfScopeError{Tools: unknown}
	}
	return nil
}

// OrderToolNames 把声明清单按平台全集顺序归一。归一后同一集合无论以什么顺序
// 声明都得到同一份结果，不分裂缓存桶。未出现在 order 里的名字按原顺序排在前。
func OrderToolNames(declared []string, order []string) []string {
	positions := make(map[string]int, len(order))
	for index, name := range order {
		positions[name] = index
	}
	ordered := append([]string(nil), declared...)
	sort.SliceStable(ordered, func(i, j int) bool { return positions[ordered[i]] < positions[ordered[j]] })
	return ordered
}

// MissingTools 返回预读用到、但配方 tools 里没声明的工具名。
func MissingTools(declared []string, tools []string) []string {
	known := make(map[string]bool, len(declared))
	for _, name := range NormalizeToolNames(declared) {
		known[name] = true
	}
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		name := strings.TrimSpace(tool)
		if name == "" || known[name] || Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// Contains reports whether names contains want.
func Contains(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}

// DropRetired 分开历史退役名单与仍在使用的声明。
func DropRetired(declared []string, retired func(string) bool) (active, dropped []string) {
	for _, name := range declared {
		if retired != nil && retired(name) {
			dropped = append(dropped, name)
		} else {
			active = append(active, name)
		}
	}
	return active, dropped
}

// AppendNote 在配方去向说明后追加一条数据性说明。
func AppendNote(existing, note string) string {
	if strings.TrimSpace(note) == "" {
		return existing
	}
	if strings.TrimSpace(existing) == "" {
		return note
	}
	return existing + "；" + note
}

// NameList 把名字清单压成一句可读的披露文案：超过 limit 只列前 limit 个并给出总数。
func NameList(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:limit], "、") + " 等 " + fmt.Sprintf("%d 个", len(names))
}

// Unavailable 返回声明或预读里本轮编译不出来的工具名（去重、保持出现顺序）。
func Unavailable(compiled map[string]bool, declared, prewarm []string) []string {
	var unavailable []string
	for _, tool := range declared {
		if !compiled[tool] && !Contains(unavailable, tool) {
			unavailable = append(unavailable, tool)
		}
	}
	for _, tool := range prewarm {
		if !compiled[tool] && !Contains(unavailable, tool) {
			unavailable = append(unavailable, tool)
		}
	}
	return unavailable
}
