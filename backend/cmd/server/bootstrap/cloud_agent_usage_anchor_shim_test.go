package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	runops "yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

// Test-only compatibility for tests that still call the former bootstrap
// wrapper directly. Production wiring lives in cloud_agent_drama_read.go.
func cloudAgentReadCanvasState(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	svc := firstService(services...)
	facts := runops.CanvasStateReadToolFacts{UserID: userID}
	if state != nil {
		facts.CanvasID, facts.RunID = state.Request.CanvasID, state.RuntimeRunID
		if state.CanvasRead != nil {
			raw, err := json.Marshal(state.CanvasRead)
			if err != nil {
				return nil, err
			}
			facts.Ledger = raw
		}
	}
	result, err := runops.ReadCanvasStateTool(runops.CanvasStateReadToolPorts{
		State: func() (runops.CanvasStatePort, error) {
			if svc == nil || state == nil || repo == nil || svc.AgentCanvasStateReadForStore == nil {
				return nil, runops.ErrUnavailable
			}
			var nodeHosts runops.NodeHostsSource
			if svc.AgentCanvasNodeHosts != nil {
				nodeHosts = func() (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
					return svc.AgentCanvasNodeHosts(repo, userID)
				}
			}
			return svc.AgentCanvasStateReadForStore(repo, userID, state.Request.CanvasID, runops.NodeModelsFrom(nodeHosts))
		},
		Media: func() (runops.BusinessReadPort, error) {
			if state == nil {
				return nil, runops.ErrUnavailable
			}
			return agentBusinessRead(svc, repo)
		},
	}, facts, call)
	if err != nil {
		return nil, err
	}
	if state != nil && result.Ledger != nil {
		state.CanvasRead = result.Ledger
	}
	return result.Body, nil
}
