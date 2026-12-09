package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type ReadToolPort interface {
	ReadNamed(name string, call canvasruntime.Call) (json.RawMessage, error)
}

// DispatchReadTool owns the closed read-tool routing surface. Business-specific
// readers are supplied by the caller; they cannot register a write tool here.
func DispatchReadTool(port ReadToolPort, call canvasruntime.Call) (json.RawMessage, error) {
	if missing(port) {
		return nil, ErrUnavailable
	}
	switch call.Function.Name {
	case "canvas_preflight", "director", "web_search", "plan_update", "ask_user", "canvas_list_node_types", "canvas_list_assets", "shortplay_list_assets", "canvas_read_content", "canvas_search_nodes", "canvas_get_state", "canvas", "storyboard", "canvas_read_batch_table", "model_list", "task_get", "drama_read_episode":
		return port.ReadNamed(call.Function.Name, call)
	}
	return nil, kernel.BadAuthRequest("未知工具")
}

type ReadToolFunctions map[string]func(canvasruntime.Call) (json.RawMessage, error)

func (p ReadToolFunctions) ReadNamed(name string, call canvasruntime.Call) (json.RawMessage, error) {
	fn := p[name]
	if fn == nil {
		return nil, ErrUnavailable
	}
	return fn(call)
}
