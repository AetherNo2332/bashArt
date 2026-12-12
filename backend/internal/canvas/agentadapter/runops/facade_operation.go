package runops

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/canvascommand/plan"
)

// FacadeEffect carries compared command-owned fields and validated event JSON.
// The canonical comparison is applied but never replaces canonical content.
type FacadeEffect struct {
	Changes []checkpointpatch.Change
	Events  []FacadeEvent
}

func PrepareFacadeEffect(before, current json.RawMessage, owned *FacadeState) (FacadeEffect, error) {
	changes, err := FacadeChanges(before, owned)
	if err != nil {
		return FacadeEffect{}, err
	}
	if _, err = checkpointpatch.Apply(current, changes); err != nil {
		return FacadeEffect{}, err
	}
	events := make([]FacadeEvent, 0, len(owned.Events))
	for _, event := range owned.Events {
		var object map[string]json.RawMessage
		if err = json.Unmarshal(event.Payload, &object); err != nil {
			return FacadeEffect{}, err
		}
		if object == nil {
			return FacadeEffect{}, ErrUnavailable
		}
		event.Payload = append(json.RawMessage(nil), event.Payload...)
		events = append(events, event)
	}
	return FacadeEffect{Changes: changes[1:], Events: events}, nil
}

// FacadeOperation is bound to an already authorized call. WithTransaction must
// use the same transaction for Session ports and StageEffects; publication of
// process-local state is delayed until the transaction successfully returns.
type FacadeOperation interface {
	WithTransaction(func(FacadeTransaction) error) error
	PublishFacadeEffects(FacadeEffect) error
}

type FacadeTransaction interface {
	Session() (*CommandSession, *FacadeState, json.RawMessage, error)
	CurrentCheckpoint() (json.RawMessage, error)
	StageEffects(FacadeEffect) error
}

type FacadeOperationResult struct {
	Receipt json.RawMessage
	Cursor  *plan.PlanState
}

func ExecuteFacadeOperation(ctx context.Context, port FacadeOperation, call canvasruntime.Call, view CommandView) (FacadeOperationResult, error) {
	if missing(port) {
		return FacadeOperationResult{}, ErrUnavailable
	}
	var result FacadeOperationResult
	var effect FacadeEffect
	err := port.WithTransaction(func(tx FacadeTransaction) error {
		if missing(tx) {
			return ErrUnavailable
		}
		session, owned, before, err := tx.Session()
		if err != nil {
			return err
		}
		if session == nil || owned == nil {
			return ErrUnavailable
		}
		receipt, cursor, err := ExecuteCommand(ctx, facade.New(session.Container()), session.Context(), call, view)
		if err != nil {
			return err
		}
		current, err := tx.CurrentCheckpoint()
		if err != nil {
			return err
		}
		effect, err = PrepareFacadeEffect(before, current, owned)
		if err != nil {
			return err
		}
		result.Receipt, err = json.Marshal(receipt)
		if err != nil {
			return err
		}
		result.Cursor = cursor
		return tx.StageEffects(effect)
	})
	if err != nil {
		return FacadeOperationResult{}, err
	}
	if err = port.PublishFacadeEffects(effect); err != nil {
		return FacadeOperationResult{}, err
	}
	return result, nil
}

func ReadFacadeOperation(ctx context.Context, session *CommandSession, owned *FacadeState, before, current json.RawMessage, call canvasruntime.Call) (json.RawMessage, FacadeEffect, error) {
	if session == nil || owned == nil {
		return nil, FacadeEffect{}, ErrUnavailable
	}
	receipt, err := facade.New(session.Container()).Read(ctx, session.Context(), ToFacadeCall(call))
	if err != nil {
		return nil, FacadeEffect{}, err
	}
	effect, err := PrepareFacadeEffect(before, current, owned)
	if err != nil {
		return nil, FacadeEffect{}, err
	}
	raw, _, err := FacadeReceipt(receipt, nil)
	return raw, effect, err
}
