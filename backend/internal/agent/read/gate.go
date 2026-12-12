package read

import "errors"

var (
	// ErrMissingTool 是空工具名：空 ID 不允许触发任何读取。
	ErrMissingTool = errors.New("read tool name is empty")
	// ErrUnavailable 表示工具不在本轮冻结目录里。
	ErrUnavailable = errors.New("read tool is not frozen for this run")
	// ErrReadOnlyWrite 表示只读轮里出现了写工具。
	ErrReadOnlyWrite = errors.New("read-only run must not execute a write tool")
	// ErrNotAdvertised 表示工具没有下发给本轮模型。
	ErrNotAdvertised = errors.New("read tool is not advertised for this run")
	// ErrNoDirectory 表示没有冻结目录，调用方必须回落到自己的旧路径判断；
	// 它不是放行信号，只是"本层无法裁决"。
	ErrNoDirectory = errors.New("run has no frozen capability directory")
)

// Directory 是授权所需的冻结目录事实。
type Directory struct {
	Version    int
	Tools      map[string]int
	ReadOnly   bool
	WriteTools []string
}

// AuthorizeDirectory applies the frozen-directory gate. A missing/empty tool is
// denied; a zero-version directory is reported as ErrNoDirectory so the caller
// can fall back to its legacy policy instead of treating silence as allow.
func AuthorizeDirectory(directory Directory, tool string) error {
	if tool == "" {
		return ErrMissingTool
	}
	if directory.Version == 0 {
		if directory.Tools[tool] == 0 {
			return ErrUnavailable
		}
		return ErrNoDirectory
	}
	if directory.Tools[tool] == 0 {
		return ErrUnavailable
	}
	if directory.ReadOnly && contains(directory.WriteTools, tool) {
		return ErrReadOnlyWrite
	}
	return nil
}

// AuthorizeAdvertised rejects a tool that is not in a non-empty advertised set.
// An empty set means the run predates per-step disclosure; callers keep their
// legacy fallback.
func AuthorizeAdvertised(advertised []string, tool string) error {
	if tool == "" {
		return ErrMissingTool
	}
	if len(advertised) == 0 {
		return nil
	}
	if !contains(advertised, tool) {
		return ErrNotAdvertised
	}
	return nil
}

func contains(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}
