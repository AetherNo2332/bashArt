package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	commandplan "yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/repository"
)

type step17CanvasFacadeHooks struct {
	Documents func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	NodeHosts func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)
	Media     func(*repository.Repository) (*mediaflow.Runtime, error)
}

func newStep17CanvasFacadeFactory(hooks step17CanvasFacadeHooks) func(*repository.Repository, runops.FacadeScope, *runops.FacadeState) (runops.FacadePorts, error) {
	return mediaflow.NewFacadeFactory(mediaflow.FacadeHooks{Documents: hooks.Documents, NodeHosts: hooks.NodeHosts, Media: hooks.Media})
}

type canvasWriteReads struct {
	board, ops func(cloudAgentCall) (json.RawMessage, error)
	bind       func(cloudAgentCall, bool) (json.RawMessage, error)
	director   func(cloudAgentCall) (runops.DirectorWriteResult, error)
}

func (p canvasWriteReads) BuildBoard(c cloudAgentCall) (json.RawMessage, error) { return p.board(c) }
func (p canvasWriteReads) Ops(c cloudAgentCall) (json.RawMessage, error)        { return p.ops(c) }
func (p canvasWriteReads) Bind(c cloudAgentCall, bound bool) (json.RawMessage, error) {
	return p.bind(c, bound)
}
func (p canvasWriteReads) Director(c cloudAgentCall) (runops.DirectorWriteResult, error) {
	return p.director(c)
}

type canvasWriteMutations struct {
	arrange, table, character, asset func(cloudAgentCall) (json.RawMessage, error)
	facade                           func(cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error)
}

func (p canvasWriteMutations) Arrange(c cloudAgentCall) (json.RawMessage, error) { return p.arrange(c) }
func (p canvasWriteMutations) Table(c cloudAgentCall) (json.RawMessage, error)   { return p.table(c) }
func (p canvasWriteMutations) Character(c cloudAgentCall) (json.RawMessage, error) {
	return p.character(c)
}
func (p canvasWriteMutations) ShortplayAsset(c cloudAgentCall) (json.RawMessage, error) {
	return p.asset(c)
}
func (p canvasWriteMutations) Facade(c cloudAgentCall) (json.RawMessage, *commandplan.PlanState, error) {
	return p.facade(c)
}

type canvasWritePlanState = commandplan.PlanState

type canvasWriteBinding struct {
	canvasWriteReads
	canvasWriteMutations
}

func canvasWriteJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func runCloudAgentCanvasWriteTool(tc *cloudAgentToolCheckpoint, port canvasWriteBinding) (outcome cloudAgentToolOutcome, ok bool) {
	run, state, call := tc.run, tc.state, tc.call
	result, handled := runops.DispatchCanvasWrite(port, runops.CanvasWriteScope{RunID: run.ID, CanvasID: state.Request.CanvasID, ContextBound: state.Context != nil}, call)
	if !handled {
		return cloudAgentToolOutcome{}, false
	}
	if result.ToolError == nil {
		for _, event := range result.Events {
			state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
		}
	}
	var value any
	if len(result.Result) > 0 {
		if err := json.Unmarshal(result.Result, &value); err != nil {
			return cloudAgentToolOutcome{toolErr: err}, true
		}
	}
	return cloudAgentToolOutcome{result: value, toolErr: result.ToolError, canvasPlanState: result.Cursor}, true
}
