package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type step17CanvasNodeHooks = runops.NodeHostHooks

func newStep17CanvasNodeHosts(hooks step17CanvasNodeHooks) func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
	return runops.NewCanvasNodeHosts(hooks)
}
