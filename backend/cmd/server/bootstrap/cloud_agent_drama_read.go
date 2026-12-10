package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	runops "yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type cloudAgentDramaEpisodeReadArgs = runops.DramaReadArgs
type cloudAgentDramaEpisodeReadResult = runops.DramaReadResult

var cloudAgentDramaReadRange = runops.DramaReadRange

func (s *Host) cloudAgentReadDramaEpisode(userID string, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentDramaEpisodeReadResult, error) {
	if s == nil {
		return cloudAgentDramaEpisodeReadResult{}, runops.ErrUnavailable
	}
	var scope runops.Scope
	if state != nil {
		current := agentBusinessScope(state.Request)
		scope = runops.Scope{Type: current.Type, ID: current.ID}
	}
	return runops.ReadDramaEpisode(s.DramaApplication, userID, scope, call.Function.Arguments)
}
func (s *Host) cloudAgentDramaEpisodeReadPage(userID string, state *cloudAgentRuntime, args cloudAgentDramaEpisodeReadArgs) (cloudAgentDramaEpisodeReadResult, error) {
	if s == nil {
		return cloudAgentDramaEpisodeReadResult{}, runops.ErrUnavailable
	}
	var scope runops.Scope
	if state != nil {
		current := agentBusinessScope(state.Request)
		scope = runops.Scope{Type: current.Type, ID: current.ID}
	}
	return runops.ReadDramaEpisodePage(s.DramaApplication, userID, scope, args)
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

func cloudAgentReadTool(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if state == nil {
		return nil, runops.ErrUnavailable
	}
	svc := firstService(services...)
	var actual any
	bind := func(fn func(cloudAgentCall) (any, error)) func(cloudAgentCall) (json.RawMessage, error) {
		return func(c cloudAgentCall) (json.RawMessage, error) {
			value, err := fn(c)
			actual = value
			if err != nil {
				return nil, err
			}
			return json.Marshal(value)
		}
	}
	routes := runops.ReadToolFunctions{
		"canvas_preflight": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentHandleCanvasPreflight(repo, userID, state, c, services...)
		}),
		"director": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentReadDirector(repo, userID, state, c, services...)
		}),
		"web_search":             bind(func(c cloudAgentCall) (any, error) { return cloudAgentReadWebSearch(svc, state, c) }),
		"plan_update":            bind(func(c cloudAgentCall) (any, error) { return cloudAgentApplyPlanUpdate(state, c) }),
		"ask_user":               bind(cloudAgentAskUser),
		"canvas_list_node_types": bind(cloudAgentReadNodeTypes),
		"canvas_list_assets":     bind(func(c cloudAgentCall) (any, error) { return cloudAgentReadMediaAssets(svc, repo, userID, state, c) }),
		"shortplay_list_assets": bind(func(c cloudAgentCall) (any, error) {
			port, err := agentBusinessRead(svc, repo)
			if err != nil {
				return nil, err
			}
			return cloudAgentListShortplayAssets(port, userID, state, c)
		}),
		"canvas_read_content": bind(func(c cloudAgentCall) (any, error) {
			return canvasRuleResult(canvasruntime.ContentRead(repo, userID, state.Request.CanvasID, c, canvasReadProjection()))
		}),
		"canvas_search_nodes": bind(func(c cloudAgentCall) (any, error) {
			return canvasRuleResult(canvasruntime.ContentRead(repo, userID, state.Request.CanvasID, c, canvasReadProjection()))
		}),
		"canvas_get_state": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentReadCanvasState(repo, userID, state, c, services...)
		}),
		"canvas": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentReadCanvasCommand(repo, userID, state, c, services...)
		}),
		"storyboard": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentReadStoryboardTool(repo, userID, state, c, services...)
		}),
		"canvas_read_batch_table": bind(func(c cloudAgentCall) (any, error) {
			return cloudAgentReadBatchTable(repo, userID, state, c, services...)
		}),
		"model_list":         bind(func(c cloudAgentCall) (any, error) { return cloudAgentReadModels(svc, userID, state, c) }),
		"task_get":           bind(func(c cloudAgentCall) (any, error) { return cloudAgentReadTask(repo, userID, state, c, services...) }),
		"drama_read_episode": bind(func(c cloudAgentCall) (any, error) { return cloudAgentReadDramaEpisodeTool(svc, userID, state, c) }),
	}
	_, err := runops.DispatchReadTool(routes, call)
	return actual, err
}
