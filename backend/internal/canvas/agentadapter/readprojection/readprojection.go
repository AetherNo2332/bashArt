// Package readprojection binds the agent read projection to the default
// character and media hosts. It stays separate from mediaflow so the canvas
// runtime does not depend on media execution.
package readprojection

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	projectagent "yingce/backend/internal/project/agentadapter"
)

func Default() canvasruntime.ReadProjection {
	return canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}, Observed: func(raw json.RawMessage) bool {
		cache, ok := mediaflow.DecodeVisionCache(raw)
		var value struct {
			Stale bool `json:"stale"`
		}
		return ok && json.Unmarshal(cache, &value) == nil && !value.Stale
	}}
}

func Adapter() canvasruntime.ReadAdapter {
	return canvasruntime.ReadAdapter{Host: Default()}
}
