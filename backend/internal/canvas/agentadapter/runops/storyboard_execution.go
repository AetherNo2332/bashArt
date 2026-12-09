package runops

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/kernel"
)

type StoryboardMode struct{ ReadOnly, RequestApproval, HasApproval bool }

// StoryboardEditTransaction binds canvas preview/write and checkpoint receipt to
// the same run transaction. It is never retained after WithStoryboardEdit.
type StoryboardEditTransaction interface {
	Prepare(call canvasruntime.Call, fields json.RawMessage, action string) (canvasruntime.Call, error)
	Preview(canvasruntime.Call) (agentadapter.MutationPreview, error)
	Apply(canvasruntime.Call) (json.RawMessage, error)
	RequestApproval(canvasruntime.Call, agentadapter.MutationPreview) error
	Record(canvasruntime.Call, json.RawMessage, error) error
}
type StoryboardExecution interface {
	Read(canvasruntime.Call) (json.RawMessage, error)
	Replay(canvasruntime.Call) (json.RawMessage, bool, error)
	Record(canvasruntime.Call, json.RawMessage, error) error
	Split(canvasruntime.Call, json.RawMessage, string) error
	WithStoryboardEdit(func(StoryboardEditTransaction) error) error
	BusinessError(error) bool
}

// ExecuteStoryboard owns read/write routing, replay identity, approval and
// rollback classification. Adapters only provide transaction-bound effects.
func ExecuteStoryboard(op StoryboardExecution, mode StoryboardMode, call canvasruntime.Call) error {
	if missing(op) {
		return ErrUnavailable
	}
	fields, action, err := StoryboardArguments(call)
	if err != nil {
		return op.Record(call, nil, err)
	}
	if action == "read" {
		result, readErr := op.Read(call)
		if readErr == nil {
			result, err = storyboardDefaultMarkdown(result, fields)
			if err != nil {
				return err
			}
		}
		return op.Record(call, result, readErr)
	}
	if mode.ReadOnly {
		return op.Record(call, nil, kernel.Forbidden("当前权限只允许读取分镜"))
	}
	if action == "split" || action == "resplit" {
		return op.Split(call, fields, action)
	}
	internal, err := NormalizeStoryboardWrite(call, fields, action)
	if err != nil {
		return op.Record(call, nil, err)
	}
	if result, found, replayErr := op.Replay(internal); found || replayErr != nil {
		return op.Record(call, result, replayErr)
	}
	return op.WithStoryboardEdit(func(tx StoryboardEditTransaction) error {
		if missing(tx) {
			return ErrUnavailable
		}
		internal, prepareErr := tx.Prepare(call, fields, action)
		if prepareErr != nil {
			return storyboardEditFailure(op, tx, call, prepareErr)
		}
		if mode.RequestApproval && !mode.HasApproval {
			preview, previewErr := tx.Preview(internal)
			if previewErr != nil {
				return storyboardEditFailure(op, tx, call, previewErr)
			}
			return tx.RequestApproval(call, preview)
		}
		result, applyErr := tx.Apply(internal)
		if applyErr != nil && !op.BusinessError(applyErr) {
			return applyErr
		}
		return tx.Record(call, result, applyErr)
	})
}
func storyboardEditFailure(op StoryboardExecution, tx StoryboardEditTransaction, call canvasruntime.Call, err error) error {
	if !op.BusinessError(err) {
		return err
	}
	return tx.Record(call, nil, err)
}
func storyboardDefaultMarkdown(result, fields json.RawMessage) (json.RawMessage, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(fields, &args); err != nil {
		return nil, err
	}
	if value := args["view"]; len(value) > 0 && string(value) != "null" {
		return result, nil
	}
	if value := args["fields"]; len(value) > 0 && string(value) != "null" {
		return result, nil
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(result, &body); err != nil || body == nil {
		return result, nil
	}
	markdown, err := StoryboardMarkdown(result)
	if err != nil {
		return nil, err
	}
	body["markdown"], err = json.Marshal(markdown)
	if err != nil {
		return nil, err
	}
	return json.Marshal(body)
}

// NormalizeStoryboardError preserves commands.Error identity and field wire.
func NormalizeStoryboardError(err error) error {
	var typed *commands.Error
	if errors.As(err, &typed) {
		return canvasruntime.NewFieldArgumentError(canvasruntime.NewArgumentError(typed), typed.Field, typed.Reason)
	}
	return err
}
