package runops

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/facade"
)

// ReadPrewarmPorts binds one read-only prewarm execution to the caller's
// transaction and checkpoint. Current, Apply and Emit stay with the owner.
type ReadPrewarmPorts struct {
	FacadePortsFactory FacadePortsFactory
	Current            func() (json.RawMessage, error)
	Apply              func([]checkpointpatch.Change) error
	Emit               func(FacadeEvent) error
}

// ExecuteReadPrewarm runs one compiled read program through the command facade
// and stages its compared effects on the owner's checkpoint. A write program is
// rejected by PreexecuteCommand before any effect can be applied.
func ExecuteReadPrewarm(ctx context.Context, scope FacadeScope, checkpoint json.RawMessage, ports ReadPrewarmPorts, call canvasruntime.Call, program *Program) (json.RawMessage, []OpOutcome, error) {
	session, owned, before, err := NewFacadeSessionFromCheckpoint(scope, checkpoint, ports.FacadePortsFactory)
	if err != nil {
		return nil, nil, err
	}
	receipt, err := PreexecuteCommand(ctx, facade.New(session.Container()), session.Context(), call, program)
	if err != nil {
		return nil, nil, err
	}
	if ports.Current == nil {
		return nil, nil, ErrUnavailable
	}
	current, err := ports.Current()
	if err != nil {
		return nil, nil, err
	}
	if err = ApplyFacadeEffect(before, current, owned, ports.Apply, ports.Emit); err != nil {
		return nil, nil, err
	}
	return FacadeReceipt(receipt, program)
}
