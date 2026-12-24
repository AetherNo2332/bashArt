package channeladmin

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// validateRecoveryRequest checks the decision/amount/reason shape shared by the
// single and batch axes. A non-whitelisted decision, a positive amount on waive,
// a non-positive amount on restore_charge, or a missing reason is an
// ErrInvalidCallLog (HTTP 400).
func validateRecoveryRequest(req api.CallLogMediaRecoveryRequest) error {
	switch req.Decision {
	case api.MediaRecoveryDecisionRestoreCharge:
		if req.AmountMicrocredits <= 0 {
			return fmt.Errorf("%w: restore_charge requires a positive amount_microcredits", api.ErrInvalidCallLog)
		}
	case api.MediaRecoveryDecisionWaive:
		if req.AmountMicrocredits != 0 {
			return fmt.Errorf("%w: waive requires amount_microcredits to be zero", api.ErrInvalidCallLog)
		}
	default:
		return fmt.Errorf("%w: decision must be restore_charge or waive", api.ErrInvalidCallLog)
	}
	if strings.TrimSpace(req.Reason) == "" {
		return fmt.Errorf("%w: reason is required", api.ErrInvalidCallLog)
	}
	return nil
}

// recordCallLogAudit writes one audit entry for a call-log recovery/query
// action. It is deliberately separate from record(): the recovery axis keeps
// its own target_type and action vocabulary, and no credential or raw upstream
// body travels in the summary or metadata.
func (m *Module) recordCallLogAudit(ctx context.Context, actor, action, targetID, summary string, metadata map[string]string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalidChannel)
	}
	if err := m.audit.Record(ctx, actor, action, api.AuditTargetTypeCallLog, targetID, summary, metadata); err != nil {
		return fmt.Errorf("channeladmin: audit: %w", err)
	}
	return nil
}

// RecoverMedia runs one administrator media recovery against the task referenced
// by call log id. The actor comes from the admin gate; the body never names an
// actor. A missing log surfaces ErrNotFound (404); a log without a task_id, an
// invalid decision/amount or a missing reason surfaces ErrInvalidCallLog (400);
// a missing recovery port fails closed with ErrOutboundUnavailable (503).
// Port errors propagate unchanged.
func (m *Module) RecoverMedia(ctx context.Context, actor, logID string, req api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
	if err := requireActor(actor); err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	logID = strings.TrimSpace(logID)
	if logID == "" {
		return api.CallLogMediaRecoveryResult{}, fmt.Errorf("%w: log_id is required", api.ErrInvalidCallLog)
	}
	if err := validateRecoveryRequest(req); err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	if m.mediaRecovery == nil {
		return api.CallLogMediaRecoveryResult{}, api.ErrOutboundUnavailable
	}
	entry, err := m.store.CallLogByID(ctx, logID)
	if err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	if strings.TrimSpace(entry.TaskID) == "" {
		return api.CallLogMediaRecoveryResult{}, fmt.Errorf("%w: call log %s has no task_id to recover", api.ErrInvalidCallLog, logID)
	}
	result, err := m.mediaRecovery.RecoverMedia(ctx, actor, api.CallLogMediaRecoveryRequest{
		TaskID:             entry.TaskID,
		Decision:           req.Decision,
		AmountMicrocredits: req.AmountMicrocredits,
		Reason:             req.Reason,
		IdempotencyKey:     req.IdempotencyKey,
	})
	if err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	result.LogID = logID
	if err := m.recordCallLogAudit(ctx, actor, api.AuditActionRecoverMedia, logID,
		"recovered media for upstream task", map[string]string{
			"log_id":              logID,
			"task_id":             result.TaskID,
			"decision":            req.Decision,
			"amount_microcredits": strconv.FormatInt(req.AmountMicrocredits, 10),
			"replayed":            strconv.FormatBool(result.Replayed),
		}); err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	return result, nil
}

// RecoverMediaBatch runs one batch of recovery actions with partial success.
// An empty batch or one over MaxMediaRecoveryBatchSize surfaces ErrInvalidCallLog
// (400); per-item failures (unknown log, no task_id, invalid request, task-side
// failure) are collected in the item receipts and do not abort the rest. The
// port is called once in batch shape; locally resolved failures never reach it.
func (m *Module) RecoverMediaBatch(ctx context.Context, actor string, req api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error) {
	if err := requireActor(actor); err != nil {
		return api.CallLogMediaRecoveryBatchResult{}, err
	}
	if len(req.Items) == 0 {
		return api.CallLogMediaRecoveryBatchResult{}, fmt.Errorf("%w: items are required", api.ErrInvalidCallLog)
	}
	if len(req.Items) > api.MaxMediaRecoveryBatchSize {
		return api.CallLogMediaRecoveryBatchResult{}, fmt.Errorf("%w: batch exceeds %d items", api.ErrInvalidCallLog, api.MaxMediaRecoveryBatchSize)
	}
	if m.mediaRecovery == nil {
		return api.CallLogMediaRecoveryBatchResult{}, api.ErrOutboundUnavailable
	}

	receipts := make([]api.CallLogMediaRecoveryReceipt, len(req.Items))
	pending := make([]api.CallLogMediaRecoveryBatchItem, 0, len(req.Items))
	pendingPos := make([]int, 0, len(req.Items))

	for i, item := range req.Items {
		item.LogID = strings.TrimSpace(item.LogID)
		receipts[i] = api.CallLogMediaRecoveryReceipt{LogID: item.LogID}
		recoveryReq := api.CallLogMediaRecoveryRequest{
			Decision:           item.Decision,
			AmountMicrocredits: item.AmountMicrocredits,
			Reason:             item.Reason,
			IdempotencyKey:     item.IdempotencyKey,
		}
		if item.LogID == "" || validateRecoveryRequest(recoveryReq) != nil {
			receipts[i].Error = api.ReceiptErrorInvalidRequest
			continue
		}
		entry, err := m.store.CallLogByID(ctx, item.LogID)
		if err != nil {
			if errors.Is(err, api.ErrNotFound) {
				receipts[i].Error = api.ReceiptErrorCallLogNotFound
			} else {
				receipts[i].Error = api.ReceiptErrorTaskRecoveryFailed
			}
			continue
		}
		if strings.TrimSpace(entry.TaskID) == "" {
			receipts[i].Error = api.ReceiptErrorCallLogNoTask
			continue
		}
		item.TaskID = entry.TaskID
		pending = append(pending, item)
		pendingPos = append(pendingPos, i)
	}

	if len(pending) > 0 {
		batchReq := api.CallLogMediaRecoveryBatchRequest{Items: pending}
		batch, err := m.mediaRecovery.RecoverMediaBatch(ctx, actor, batchReq)
		if err != nil {
			return api.CallLogMediaRecoveryBatchResult{}, err
		}
		for pi, receipt := range batch.Items {
			if pi >= len(pendingPos) {
				break
			}
			target := receipts[pendingPos[pi]]
			target.TaskID = receipt.TaskID
			if receipt.Result != nil {
				target.Result = receipt.Result
			} else {
				target.Error = receipt.Error
				if target.Error == "" {
					target.Error = api.ReceiptErrorTaskRecoveryFailed
				}
			}
			receipts[pendingPos[pi]] = target
		}
	}

	succeeded, failed := 0, 0
	for _, receipt := range receipts {
		if receipt.Error == "" {
			succeeded++
		} else {
			failed++
		}
	}
	if err := m.recordCallLogAudit(ctx, actor, api.AuditActionRecoverMediaBatch, "",
		"recovered media for call logs", map[string]string{
			"count":     strconv.Itoa(len(receipts)),
			"succeeded": strconv.Itoa(succeeded),
			"failed":    strconv.Itoa(failed),
		}); err != nil {
		return api.CallLogMediaRecoveryBatchResult{}, err
	}
	return api.CallLogMediaRecoveryBatchResult{Items: receipts}, nil
}

// QueryUpstreamTask re-checks the upstream task tied to one call log. The actor
// comes from the admin gate. A missing log surfaces ErrNotFound (404); a log
// with neither task_id nor provider_request_id surfaces ErrInvalidCallLog (400);
// a missing query port fails closed with ErrOutboundUnavailable (503). Port
// errors propagate unchanged; the seam never fabricates a status.
func (m *Module) QueryUpstreamTask(ctx context.Context, actor, logID string, req api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error) {
	if err := requireActor(actor); err != nil {
		return api.UpstreamTaskQueryResult{}, err
	}
	logID = strings.TrimSpace(logID)
	if logID == "" {
		return api.UpstreamTaskQueryResult{}, fmt.Errorf("%w: log_id is required", api.ErrInvalidCallLog)
	}
	if m.upstreamTaskQuery == nil {
		return api.UpstreamTaskQueryResult{}, api.ErrOutboundUnavailable
	}
	entry, err := m.store.CallLogByID(ctx, logID)
	if err != nil {
		return api.UpstreamTaskQueryResult{}, err
	}
	taskID := strings.TrimSpace(entry.TaskID)
	providerRequestID := strings.TrimSpace(req.ProviderRequestID)
	if providerRequestID == "" {
		providerRequestID = strings.TrimSpace(entry.ProviderRequestID)
	}
	if taskID == "" && providerRequestID == "" {
		return api.UpstreamTaskQueryResult{}, fmt.Errorf("%w: call log %s has no task_id or provider_request_id to query", api.ErrInvalidCallLog, logID)
	}
	result, err := m.upstreamTaskQuery.QueryUpstreamTask(ctx, api.UpstreamTaskQueryRequest{
		LogID:             logID,
		TaskID:            taskID,
		ProviderRequestID: providerRequestID,
		ChannelID:         entry.ChannelID,
		Model:             entry.Model,
		Capability:        entry.Capability,
	})
	if err != nil {
		return api.UpstreamTaskQueryResult{}, err
	}
	if err := m.recordCallLogAudit(ctx, actor, api.AuditActionQueryUpstreamTask, logID,
		"queried upstream task for call log", map[string]string{
			"log_id":              logID,
			"task_id":             taskID,
			"provider_request_id": providerRequestID,
		}); err != nil {
		return api.UpstreamTaskQueryResult{}, err
	}
	return result, nil
}
