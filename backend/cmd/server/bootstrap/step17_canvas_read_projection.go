package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func step17ReadProjection() canvasruntime.ReadProjection {
	return canvasruntime.ReadProjection{Characters: projectagent.CharacterReadHost{}, Observed: func(raw json.RawMessage) bool {
		cache, ok := mediaflow.DecodeVisionCache(raw)
		var value struct {
			Stale bool `json:"stale"`
		}
		return ok && json.Unmarshal(cache, &value) == nil && !value.Stale
	}}
}
func newStep17CanvasReadRevision(repo *repository.Repository) (runops.CanvasRevisionReader, error) {
	if repo == nil {
		return nil, runops.ErrUnavailable
	}
	return step17CanvasRevision{repo}, nil
}
