package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/readprojection"
	runops "yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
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
			svc := firstService(services...)
			if svc == nil || svc.AgentMedia == nil || state == nil {
				return nil, kernel.BadAuthRequest("体检服务不可用")
			}
			run, err := repo.CloudAgent(userID, state.RuntimeRunID)
			if err != nil {
				return nil, err
			}
			checkpoint, err := json.Marshal(state)
			if err != nil {
				return nil, err
			}
			return canvasRuleLegacyPreflightResult(mediaflow.PreflightExecution(run, svc.AgentMedia, state.Request.CanvasID, checkpoint, c))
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
			return canvasRuleResult(canvasruntime.ContentRead(repo, userID, state.Request.CanvasID, c, readprojection.Default()))
		}),
		"canvas_search_nodes": bind(func(c cloudAgentCall) (any, error) {
			return canvasRuleResult(canvasruntime.ContentRead(repo, userID, state.Request.CanvasID, c, readprojection.Default()))
		}),
		"canvas_get_state": bind(func(c cloudAgentCall) (any, error) {
			svc := firstService(services...)
			facts := runops.CanvasStateReadToolFacts{UserID: userID, CanvasID: state.Request.CanvasID, RunID: state.RuntimeRunID}
			if state.CanvasRead != nil {
				raw, err := json.Marshal(state.CanvasRead)
				if err != nil {
					return nil, err
				}
				facts.Ledger = raw
			}
			result, err := runops.ReadCanvasStateTool(runops.CanvasStateReadToolPorts{
				State: func() (runops.CanvasStatePort, error) {
					if svc == nil || repo == nil || svc.AgentCanvasStateReadForStore == nil {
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
					return agentBusinessRead(svc, repo)
				},
			}, facts, c)
			if err != nil {
				return nil, err
			}
			if result.Ledger != nil {
				state.CanvasRead = result.Ledger
			}
			return result.Body, nil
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

type cloudAgentPlanItem = canvasruntime.PlanItem

var cloudAgentPendingPlanItems = canvasruntime.PendingPlanItems
var cloudAgentPlanApprovalPreview = canvasruntime.PlanApprovalPreview

const cloudAgentPlanBlockMarker = "\n\n## 本轮待办清单\n\n"
const cloudAgentAskUserMaxRounds = 2

func cloudAgentApplyPlanUpdate(state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	changes, receipt, err := canvasruntime.PlanUpdateChanges(raw, call)
	if err != nil {
		return nil, err
	}
	if err := cloudAgentApplyCheckpointChanges(state, changes); err != nil {
		return nil, err
	}
	return canvasRuleResult(receipt, nil)
}
func cloudAgentAskUser(call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.AskUser(call))
}
func isCloudAgentRuntimeContextMessage(message map[string]any) bool {
	if stringField(message, "role") != "user" {
		return false
	}
	return stringField(message, cloudAgentContextSourceKey) == "runtime"
}

func stripCloudAgentPlanBlock(system string) string {
	if index := strings.Index(system, cloudAgentPlanBlockMarker); index >= 0 {
		return system[:index]
	}
	return system
}

func stripCloudAgentRuntimeContext(messages []map[string]any) []map[string]any {
	if len(messages) == 0 || !isCloudAgentRuntimeContextMessage(messages[len(messages)-1]) {
		return messages
	}
	var context canvasruntime.RuntimeContext
	content := strings.TrimPrefix(stringField(messages[len(messages)-1], "content"), cloudAgentRuntimeContextMarker)
	if json.Unmarshal([]byte(content), &context) != nil || context.Kind != canvasruntime.RuntimeContextPlan {
		return messages
	}
	return messages[:len(messages)-1]
}
func attachCloudAgentPlan(canonical *canonicalAgentRequest, plan []cloudAgentPlanItem) {
	if canonical == nil {
		return
	}
	raw, err := json.Marshal(struct {
		Canonical canonicalAgentRequest `json:"canonical"`
	}{*canonical})
	if err != nil {
		panic(err)
	}
	changes, err := canvasruntime.PlanContext(raw, plan)
	if err != nil {
		panic(err)
	}
	patched, err := checkpointpatch.Apply(raw, changes)
	if err != nil {
		panic(err)
	}
	var owned struct {
		Canonical struct {
			SystemPrompt string            `json:"systemPrompt"`
			Messages     []json.RawMessage `json:"messages"`
		} `json:"canonical"`
	}
	if err := json.Unmarshal(patched, &owned); err != nil {
		panic(err)
	}
	canonical.SystemPrompt = owned.Canonical.SystemPrompt
	canonical.Messages = make([]map[string]any, len(owned.Canonical.Messages))
	for index, message := range owned.Canonical.Messages {
		canonical.Messages[index] = contextMetricResult(message, nil)
	}
}
func cloudAgentPlanRequiresFirstApproval(state *cloudAgentRuntime, call cloudAgentCall) bool {
	if state == nil {
		return false
	}
	return runops.FirstPlanApproval(runops.ToolRouteScope{
		HasApproval: state.Approval != nil, PlanItems: len(state.Plan),
		PlanReadOnly: state.Request.ReadOnlyProfile, PermissionMode: state.Request.PermissionMode,
	}, call)
}
func skipRemainingCloudAgentCalls(runID string, state *cloudAgentRuntime) {
	for index := state.CallIndex; index < len(state.Calls); index++ {
		cloudAgentToolResult(runID, state, state.Calls[index], map[string]any{"skipped": true}, kernel.BadAuthRequest("本轮已结束（等待用户决定），该调用未执行"))
	}
	cloudAgentFlushPendingImages(state)
}
func cloudAgentCanonicalWithPlan(state *cloudAgentRuntime) canonicalAgentRequest {
	canonical := state.Canonical
	attachCloudAgentPlan(&canonical, state.Plan)
	return canonical
}
