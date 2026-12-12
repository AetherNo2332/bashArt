package sessionpreset

import (
	"errors"
	"reflect"
	agentpreset "yingce/backend/internal/agent/preset"
	"yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/skills"
)

var ErrUnavailable = errors.New("Agent preset capability is not configured")

type MainSource struct {
	Skill  string
	Preset agentpreset.Preset
}
type Files interface {
	FrozenFile(userID string, snapshot sessionskill.Snapshot, path string) (*skills.SkillPackageFileContent, error)
}
type ToolCompiler interface {
	SupportedTools() []string
	CompiledTools(runtime.CloudAgentRequest) []string
	VisionEnabled(runtime.CloudAgentRequest) bool
}
type Programs interface {
	AppendCommand(source, command string) (string, error)
}

// SnapshotFreezer validates immutable package versions and aggregate capacity.
// Recipe orchestration does not need the session skill service's other methods.
type SnapshotFreezer interface {
	Freeze(userID string, selections []skills.SkillSelectionItem) ([]sessionskill.Snapshot, error)
}

// Engine owns recipe rules. The three ports expose frozen files, the existing
// tool compiler and business program composition; no aggregate runtime crosses.
type Engine struct {
	Files    Files
	Tools    ToolCompiler
	Programs Programs
}

func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
func (e *Engine) compilerAvailable() error {
	if e == nil || missing(e.Tools) || missing(e.Programs) {
		return ErrUnavailable
	}
	return nil
}
func (e *Engine) available() error {
	if err := e.compilerAvailable(); err != nil {
		return err
	}
	if missing(e.Files) {
		return ErrUnavailable
	}
	return nil
}
func namesSet(names []string) map[string]bool {
	result := make(map[string]bool, len(names))
	for _, name := range names {
		result[name] = true
	}
	return result
}
func (e *Engine) platformSet() map[string]bool { return namesSet(e.Tools.SupportedTools()) }
func (e *Engine) compiledSet(req runtime.CloudAgentRequest) map[string]bool {
	return namesSet(e.Tools.CompiledTools(req))
}
func (e *Engine) gateReason(req runtime.CloudAgentRequest, name string) string {
	if !e.platformSet()[name] {
		return "（平台已不支持该工具）"
	}
	if !e.compiledSet(req)[name] {
		return "（本轮门控不可用：未绑定画布 / 未挂载技能 / 模型不支持看图等）"
	}
	return ""
}
func hasItem(items []prewarm.Tool, item prewarm.Tool) bool {
	return prewarm.HasItem(items, item.Tool, item.Arguments)
}
func toolCovered(items []prewarm.Tool, name string) bool {
	for _, item := range items {
		if item.Tool == name {
			return true
		}
	}
	return false
}
func (e *Engine) ValidateDeclared(req *runtime.CloudAgentRequest) ([]string, error) {
	if err := e.compilerAvailable(); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, ErrUnavailable
	}
	compiled, err := e.validateDeclared(req)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range e.Tools.SupportedTools() {
		if compiled[name] {
			names = append(names, name)
		}
	}
	return names, nil
}
