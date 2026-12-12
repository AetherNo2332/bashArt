package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

// The production CLI is composed from the real checkpoint codec and registered
// tool catalog. Missing authorities fail closed; no app fallback exists.
func newStep17CanvasCLI(repo *repository.Repository, codec runops.CLICodec, catalog canvasruntime.CLIHost) (*runops.CLI, error) {
	if repo == nil || step17CanvasNil(codec) || step17CanvasNil(catalog) {
		return nil, runops.ErrUnavailable
	}
	host, err := runops.NewCLISessionHost(repo, codec)
	if err != nil {
		return nil, err
	}
	return runops.NewCLI(host, catalog)
}
