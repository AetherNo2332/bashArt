package mediaflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type batchControlArgs struct {
	Action string `json:"action"`
	Items  []struct {
		Index  *int   `json:"index"`
		NodeID string `json:"nodeId"`
		Prompt string `json:"prompt"`
	} `json:"items"`
}

func (r *Runtime) ControlBatch(run Run, call Call) error {
	return r.controlBatch(run, call, nil)
}

func (r *Runtime) controlBatch(run Run, call Call, facts *DispatchFacts) error {
	if r == nil || missing(r.deps.Runs) {
		return ErrUnavailable
	}
	s, err := batchControlState(run, call, facts)
	if err != nil {
		return err
	}
	record := func(result any, cause error) error {
		return r.mutateBatchControl(run, s, func(tx Transaction) error { s.receipt(call, result, cause); return save(tx, s) })
	}
	var a batchControlArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &a); err != nil {
		return record(nil, cloudAgentJSONArgumentError(err))
	}
	b := s.MediaBatch
	if b == nil {
		return record(nil, canvasruntime.NewMediaAdmissionError("batch_not_in_run", "", "", kernel.BadAuthRequest("批次批准仅限当前运行。需要修改已生成的单项时，核对目标后用 generate_media 的 intent=new_version；整批重跑需申请新批准")))
	}
	if b.CallID == call.ID {
		return r.replayBatchControl(run, s, call)
	}
	if b.Phase == cloudAgentMediaBatchPhaseApproval {
		return record(nil, canvasruntime.NewMediaAdmissionError("batch_awaiting_approval", "", "", kernel.BadAuthRequest("本轮批次尚未批准，请等待用户审批")))
	}
	if b.active() {
		return record(nil, canvasruntime.NewMediaAdmissionError("batch_running", "", "", kernel.BadAuthRequest("批次仍在执行，等它结束后再操作")))
	}
	switch a.Action {
	case "status":
		return record(cloudAgentMediaBatchResult(b), nil)
	case "cancel":
		return r.cancelBatch(run, s, call)
	case "continue":
		if b.Phase != cloudAgentMediaBatchPhaseCanaryDone {
			return record(nil, cloudAgentFieldError("action", "invalid_value", "只有试跑结束后才需要放行；批次已全部执行"))
		}
	case "retry":
		if len(a.Items) == 0 || len(a.Items) > len(b.Items) {
			return record(nil, cloudAgentFieldError("items", "required", "retry 需要列出要重跑的条目（index 或 nodeId）"))
		}
	default:
		return record(nil, cloudAgentFieldError("action", "invalid_value", "action 只能是 continue、retry、cancel 或 status"))
	}
	err = r.mutateBatchControl(run, s, func(tx Transaction) error { return r.applyBatchControl(tx, run, s, call, a) })
	if err != nil {
		return r.recordBatchControlFailure(run, call, facts, err)
	}
	return r.StartBatchRunner(run.UserID, run.RunID)
}

func (r *Runtime) recordBatchControlFailure(run Run, call Call, facts *DispatchFacts, cause error) error {
	var argumentErr *cloudAgentArgumentError
	if !errors.As(cause, &argumentErr) {
		return cause
	}
	fresh, err := batchControlState(run, call, facts)
	if err != nil {
		return cause
	}
	return r.mutateBatchControl(run, fresh, func(tx Transaction) error {
		fresh.receipt(call, nil, cause)
		return save(tx, fresh)
	})
}
func (r *Runtime) cancelBatch(run Run, s *mediaState, call Call) error {
	return r.mutateBatchControl(run, s, func(tx Transaction) error {
		b := s.MediaBatch
		changed := []int{}
		for index := range b.Items {
			if b.Items[index].Status == cloudAgentMediaBatchItemPending {
				b.Items[index].Status = cloudAgentMediaBatchItemCancelled
				changed = append(changed, index)
			}
		}
		b.Phase, b.MaxRetries = cloudAgentMediaBatchPhaseDone, 0
		if err := tx.ReleaseResources(run.UserID, b.ID); err != nil {
			return err
		}
		r.emitCloudAgentMediaBatchProgress(run.RunID, s, changed...)
		s.receipt(call, cloudAgentMediaBatchResult(b), nil)
		return save(tx, s)
	})
}
func (r *Runtime) applyBatchControl(tx Transaction, run Run, s *mediaState, call Call, a batchControlArgs) error {
	b := s.MediaBatch
	changed := []int{}
	if a.Action == "retry" {
		for position, request := range a.Items {
			index, err := retryIndex(b, position, request.Index, request.NodeID)
			if err != nil {
				return err
			}
			if err := r.prepareRetry(tx, run, &b.Items[index], strings.TrimSpace(request.Prompt)); err != nil {
				return err
			}
			changed = append(changed, index)
		}
	}
	b.CallID = call.ID
	if a.Action == "retry" && b.Phase == cloudAgentMediaBatchPhaseCanaryDone {
		b.Phase = cloudAgentMediaBatchPhaseCanary
	} else {
		b.Phase = cloudAgentMediaBatchPhaseRunning
	}
	r.emitCloudAgentMediaBatchProgress(run.RunID, s, changed...)
	return save(tx, s)
}
func retryIndex(b *batch, position int, requested *int, nodeID string) (int, error) {
	index := -1
	if requested != nil {
		index = *requested
	} else {
		for candidate, item := range b.Items {
			if item.NodeID == nodeID || contains(item.PreviousNodeIDs, nodeID) {
				index = candidate
			}
		}
	}
	field := fmt.Sprintf("items[%d]", position)
	if index < 0 || index >= len(b.Items) {
		return 0, cloudAgentFieldError(field, "not_found", "条目不在本批里")
	}
	item := b.Items[index]
	if item.Status != cloudAgentMediaBatchItemFailed && item.Status != cloudAgentMediaBatchItemSucceeded {
		return 0, cloudAgentFieldError(field, "invalid_value", "只有已结束的条目可以重跑")
	}
	if item.Attempts >= b.MaxRetries {
		return 0, cloudAgentFieldError(field, "item_count", "该条目已用完批准的重试次数；需要再跑请重新申请批次")
	}
	return index, nil
}
func ValidateBatch(checkpoint json.RawMessage) error {
	s, err := decodeState(checkpoint)
	if err != nil {
		return err
	}
	b := s.MediaBatch
	if b == nil {
		return nil
	}
	if err := validateBatchShape(b); err != nil {
		return err
	}
	for _, item := range b.Items {
		if !contains([]string{cloudAgentMediaBatchItemPending, cloudAgentMediaBatchItemSubmitted, cloudAgentMediaBatchItemSucceeded, cloudAgentMediaBatchItemFailed, cloudAgentMediaBatchItemCancelled}, item.Status) {
			return fmt.Errorf("Agent runtime media batch item is invalid")
		}
		if item.Status == cloudAgentMediaBatchItemSubmitted && (item.taskID() == "" || !contains(s.TaskIDs, item.taskID())) {
			return fmt.Errorf("Agent runtime media batch task is not in task history")
		}
	}
	if b.active() {
		if s.MediaTaskID != "" || s.ActiveTaskID != "" {
			return fmt.Errorf("Agent runtime has multiple active tasks")
		}
		attached := false
		for _, call := range s.Calls {
			if call.ID == b.CallID {
				attached = true
				break
			}
		}
		if !attached {
			return fmt.Errorf("Agent runtime media batch is not attached to a dispatched call")
		}
	}
	return nil
}
func validateBatchShape(b *batch) error {
	if validateCloudAgentID(b.ID, "批次 ID", 200) != nil || len(b.Items) == 0 || len(b.Items) > cloudAgentMediaBatchMaxItems || b.Concurrency < 1 || b.MaxRetries < 0 || b.MaxRetries > cloudAgentMediaBatchMaxRetries {
		return fmt.Errorf("Agent runtime media batch is invalid")
	}
	if !contains([]string{cloudAgentMediaBatchPhaseApproval, cloudAgentMediaBatchPhaseCanary, cloudAgentMediaBatchPhaseCanaryDone, cloudAgentMediaBatchPhaseRunning, cloudAgentMediaBatchPhaseDone}, b.Phase) {
		return fmt.Errorf("Agent runtime media batch phase is invalid")
	}
	return nil
}
