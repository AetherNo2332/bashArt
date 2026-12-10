package sessiontools

import (
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

type ControlRoute uint8

const (
	ControlRead ControlRoute = iota
	ControlCategory
	ControlInspection
	ControlFinish
	ControlOutside
)

func SelectControl(name string) ControlRoute {
	switch name {
	case "agent_tools_control", "agent_tools_memory", "agent_tools_skills", "agent_tools_canvas_read", "agent_tools_image", "agent_tools_canvas_edit", "agent_tools_generation":
		return ControlCategory
	case "canvas_inspect_image":
		return ControlInspection
	case "finish_run":
		return ControlFinish
	case "web_search", "model_list", "memory_update", "canvas_preflight", "drama_read_episode":
		return ControlOutside
	}
	return ControlRead
}
func OutsideRead(name string) bool {
	switch name {
	case "web_search", "model_list", "canvas_preflight", "drama_read_episode":
		return true
	}
	return false
}
func SkillReadChannelRejection() error {
	return agentruntime.NewArgumentError(kernel.BadAuthRequest("read 只读取本轮已授权 Skill 的文本文件，不接受业务内容路径；画布正文用 canvas_read_content，看图用 canvas_inspect_image，短剧分集用 drama_read_episode"))
}

type PreparePorts[C any] struct {
	Resolve  func(C) (C, error)
	Remember func(C)
	Inject   func(C) (C, error)
}

func PrepareCall[C any](call C, allowed, write bool, p PreparePorts[C]) (C, error) {
	if p.Resolve == nil || p.Remember == nil || p.Inject == nil {
		return call, ErrUnavailable
	}
	if allowed {
		normalized, err := p.Resolve(call)
		if err != nil {
			return call, err
		}
		call = normalized
		p.Remember(call)
	}
	if write {
		return p.Inject(call)
	}
	return call, nil
}

type CheckpointPorts[O any] struct {
	NativeRead   func() O
	Unadvertised func() O
	Business     func() (O, bool)
	Control      func() O
}

func CheckpointTool[O any](name string, allowed bool, p CheckpointPorts[O]) (O, error) {
	var zero O
	if p.NativeRead == nil || p.Unadvertised == nil || p.Business == nil || p.Control == nil {
		return zero, ErrUnavailable
	}
	if name == "read" {
		return p.NativeRead(), nil
	}
	if !allowed {
		return p.Unadvertised(), nil
	}
	if outcome, handled := p.Business(); handled {
		return outcome, nil
	}
	return p.Control(), nil
}
