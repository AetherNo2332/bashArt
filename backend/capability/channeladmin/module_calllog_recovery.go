package channeladmin

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"bashart/backend/capability/channeladmin/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/outbound"
)

// validateRecoveryRequest checks the decision/amount/reason shape shared by the
// single and batch axes. A non-whitelisted decision, a positive amount on waive,
// a non-positive amount on restore_charge, or a missing reason is an
// ErrInvalidCallLog (HTTP 400).
func validateRecoveryRequest(req api.CallLogMediaRecoveryRequest) error {
	switch req.Decision {
	case taskapi.MediaRecoveryDecisionRestoreCharge:
		if req.AmountMicrocredits <= 0 {
			return fmt.Errorf("%w: restore_charge requires a positive amount_microcredits", api.ErrInvalidCallLog)
		}
	case taskapi.MediaRecoveryDecisionWaive:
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

// RecoverMediaByURL runs one administrator recover-by-URL action against the
// task referenced by call log id. The actor comes from the admin gate; the body
// never names an actor. A missing log surfaces ErrNotFound (404); an invalid
// decision/amount, a missing reason, an invalid or missing URL, or a log
// without a task_id surfaces ErrInvalidCallLog (400); a missing recovery port
// fails closed with ErrOutboundUnavailable (503). Port errors propagate
// unchanged. Every attempt — success, port/store failure or local validation
// failure — writes one audit entry carrying an outcome plus a bounded redacted
// source URL; the raw URL query string, upstream body or credential never
// reaches the audit ledger.
func (m *Module) RecoverMediaByURL(ctx context.Context, actor, logID string, req api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
	if err := requireActor(actor); err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	logID = strings.TrimSpace(logID)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	req.ProviderRequestID = strings.TrimSpace(req.ProviderRequestID)
	redactedURL := outbound.RedactURL(req.SourceURL)

	if logID == "" {
		err := fmt.Errorf("%w: log_id is required", api.ErrInvalidCallLog)
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, "", api.AuditOutcomeInvalidRequest, "", "", req.Decision, redactedURL, err)
	}
	if err := validateRecoveryRequest(api.CallLogMediaRecoveryRequest{
		Decision:           req.Decision,
		AmountMicrocredits: req.AmountMicrocredits,
		Reason:             req.Reason,
	}); err != nil {
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeInvalidRequest, "", req.ProviderRequestID, req.Decision, redactedURL, err)
	}
	if req.SourceURL == "" {
		err := fmt.Errorf("%w: url is required", api.ErrInvalidCallLog)
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeInvalidRequest, "", req.ProviderRequestID, req.Decision, redactedURL, err)
	}
	if _, err := outbound.CheckURL(req.SourceURL, outbound.Policy{AllowInsecure: true, AllowPrivate: true}); err != nil {
		urlErr := fmt.Errorf("%w: url must be an allowed http(s) URL with a host", api.ErrInvalidCallLog)
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeInvalidRequest, "", req.ProviderRequestID, req.Decision, redactedURL, urlErr)
	}
	if m.mediaRecovery == nil {
		err := api.ErrOutboundUnavailable
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeUnavailable, "", req.ProviderRequestID, req.Decision, redactedURL, err)
	}
	entry, err := m.store.CallLogByID(ctx, logID)
	if err != nil {
		outcome := api.AuditOutcomeStoreError
		if errors.Is(err, api.ErrNotFound) {
			outcome = api.AuditOutcomeNotFound
		}
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, outcome, "", req.ProviderRequestID, req.Decision, redactedURL, err)
	}
	taskID := strings.TrimSpace(entry.TaskID)
	providerRequestID := req.ProviderRequestID
	if providerRequestID == "" {
		providerRequestID = strings.TrimSpace(entry.ProviderRequestID)
	}
	if taskID == "" {
		err := fmt.Errorf("%w: call log %s has no task_id to recover", api.ErrInvalidCallLog, logID)
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeInvalidRequest, taskID, providerRequestID, req.Decision, redactedURL, err)
	}
	result, err := m.mediaRecovery.RecoverMediaByURL(ctx, actor, api.CallLogRecoverByURLRequest{
		TaskID:             taskID,
		ProviderRequestID:  providerRequestID,
		SourceURL:          req.SourceURL,
		Decision:           req.Decision,
		AmountMicrocredits: req.AmountMicrocredits,
		Reason:             req.Reason,
		IdempotencyKey:     req.IdempotencyKey,
	})
	if err != nil {
		return api.CallLogMediaRecoveryResult{}, m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeUpstreamError, taskID, providerRequestID, req.Decision, redactedURL, err)
	}
	result.LogID = logID
	if err := m.recordRecoverURLAudit(ctx, actor, logID, api.AuditOutcomeSuccess, taskID, providerRequestID, req.Decision, redactedURL, nil); err != nil {
		return api.CallLogMediaRecoveryResult{}, err
	}
	return result, nil
}

// recordRecoverURLAudit writes one audit entry for one recover-by-URL attempt.
// The metadata holds the outcome, resolved task/provider identifiers, the
// decision and the redacted source URL (scheme/host/path only), plus a bounded
// redacted error summary on failure. The returned error joins the original
// operation error with any audit sink failure, so neither is dropped; when
// there is no operation error the audit error propagates alone.
func (m *Module) recordRecoverURLAudit(ctx context.Context, actor, logID, outcome, taskID, providerRequestID, decision, redactedURL string, err error) error {
	meta := map[string]string{
		"outcome": outcome,
		"log_id":  logID,
	}
	if taskID != "" {
		meta["task_id"] = taskID
	}
	if providerRequestID != "" {
		meta["provider_request_id"] = providerRequestID
	}
	if decision != "" {
		meta["decision"] = decision
	}
	if redactedURL != "" {
		meta["source_url"] = redactedURL
	}
	if err != nil {
		meta["error_summary"] = m.logs.Summary(err.Error())
	}
	summary := "recovered media by URL for upstream task"
	if outcome != api.AuditOutcomeSuccess {
		summary = "recover-by-URL failed for call log"
	}
	recordErr := m.recordCallLogAudit(ctx, actor, api.AuditActionRecoverURL, logID, summary, meta)
	if recordErr != nil {
		if err != nil {
			return errors.Join(err, recordErr)
		}
		return recordErr
	}
	return err
}

// RecoverMediaBatch runs one batch of recovery actions with partial success.
// An empty batch or one over the task-owned batch cap surfaces ErrInvalidCallLog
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
	if len(req.Items) > taskapi.MaxMediaRecoveryBatchSize {
		return api.CallLogMediaRecoveryBatchResult{}, fmt.Errorf("%w: batch exceeds %d items", api.ErrInvalidCallLog, taskapi.MaxMediaRecoveryBatchSize)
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
				target.Error = receiptErrorFromTaskCode(receipt.Error)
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

// AdminQueryUpstreamTask re-checks and, when eligible, seals the upstream task
// tied to one call log through the task-owned recovery axis. The actor comes
// from the admin gate; the body never names an actor. A missing log surfaces
// ErrNotFound (404); a log without a stored task_id surfaces ErrInvalidCallLog
// (400) even when a provider_request_id is supplied; a missing recovery port
// fails closed with ErrOutboundUnavailable (503). Port errors propagate
// unchanged; the seam never fabricates a status. Every attempt — success,
// port/store failure or local validation failure — writes one audit entry;
// the metadata carries an outcome plus a provider status or a bounded redacted
// error summary, never a raw upstream body or credential.
func (m *Module) AdminQueryUpstreamTask(ctx context.Context, actor, logID string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
	if err := requireActor(actor); err != nil {
		return api.CallLogQueryUpstreamResult{}, err
	}
	logID = strings.TrimSpace(logID)
	if logID == "" {
		err := fmt.Errorf("%w: log_id is required", api.ErrInvalidCallLog)
		return api.CallLogQueryUpstreamResult{}, m.recordQueryTaskAudit(ctx, actor, "", api.AuditOutcomeInvalidRequest, "", "", "", err)
	}
	if m.mediaRecovery == nil {
		err := api.ErrOutboundUnavailable
		return api.CallLogQueryUpstreamResult{}, m.recordQueryTaskAudit(ctx, actor, logID, api.AuditOutcomeUnavailable, "", "", "", err)
	}
	entry, err := m.store.CallLogByID(ctx, logID)
	if err != nil {
		outcome := api.AuditOutcomeStoreError
		if errors.Is(err, api.ErrNotFound) {
			outcome = api.AuditOutcomeNotFound
		}
		return api.CallLogQueryUpstreamResult{}, m.recordQueryTaskAudit(ctx, actor, logID, outcome, "", "", "", err)
	}
	taskID := strings.TrimSpace(entry.TaskID)
	providerRequestID := strings.TrimSpace(req.ProviderRequestID)
	if providerRequestID == "" {
		providerRequestID = strings.TrimSpace(entry.ProviderRequestID)
	}
	if taskID == "" {
		err := fmt.Errorf("%w: call log %s has no task_id to query", api.ErrInvalidCallLog, logID)
		return api.CallLogQueryUpstreamResult{}, m.recordQueryTaskAudit(ctx, actor, logID, api.AuditOutcomeInvalidRequest, taskID, providerRequestID, "", err)
	}
	result, err := m.mediaRecovery.AdminQueryUpstreamTask(ctx, actor, api.CallLogQueryUpstreamRequest{
		LogID:              logID,
		TaskID:             taskID,
		ProviderRequestID:  providerRequestID,
		Decision:           req.Decision,
		AmountMicrocredits: req.AmountMicrocredits,
		Reason:             req.Reason,
		IdempotencyKey:     req.IdempotencyKey,
	})
	if err != nil {
		return api.CallLogQueryUpstreamResult{}, m.recordQueryTaskAudit(ctx, actor, logID, api.AuditOutcomeUpstreamError, taskID, providerRequestID, "", err)
	}
	if strings.TrimSpace(result.TaskID) == "" {
		result.TaskID = taskID
	}
	if result.ProviderRequestID == "" {
		result.ProviderRequestID = providerRequestID
	}
	if err := m.recordQueryTaskAudit(ctx, actor, logID, api.AuditOutcomeSuccess, taskID, providerRequestID, result.ProviderStatus, nil); err != nil {
		return api.CallLogQueryUpstreamResult{}, err
	}
	return result, nil
}

// QueryUpstreamTaskBatch runs one batch of query-upstream actions with partial
// success. An empty batch or one over the task-owned batch cap surfaces
// ErrInvalidCallLog (400); per-item failures (unknown log, no task_id, invalid
// request, task-side failure) are collected in the item receipts and do not
// abort the rest. The recovery axis is called once per valid item; locally
// resolved failures never reach it.
func (m *Module) QueryUpstreamTaskBatch(ctx context.Context, actor string, req api.CallLogQueryTaskBatchRequest) (api.CallLogQueryTaskBatchResult, error) {
	if err := requireActor(actor); err != nil {
		return api.CallLogQueryTaskBatchResult{}, err
	}
	if len(req.Items) == 0 {
		return api.CallLogQueryTaskBatchResult{}, fmt.Errorf("%w: items are required", api.ErrInvalidCallLog)
	}
	if len(req.Items) > taskapi.MaxMediaRecoveryBatchSize {
		return api.CallLogQueryTaskBatchResult{}, fmt.Errorf("%w: batch exceeds %d items", api.ErrInvalidCallLog, taskapi.MaxMediaRecoveryBatchSize)
	}
	if m.mediaRecovery == nil {
		return api.CallLogQueryTaskBatchResult{}, api.ErrOutboundUnavailable
	}

	receipts := make([]api.CallLogQueryTaskBatchReceipt, len(req.Items))
	for i, item := range req.Items {
		item.LogID = strings.TrimSpace(item.LogID)
		receipts[i] = api.CallLogQueryTaskBatchReceipt{LogID: item.LogID}
		result, err := m.AdminQueryUpstreamTask(ctx, actor, item.LogID, api.CallLogQueryUpstreamRequest{
			ProviderRequestID:  item.ProviderRequestID,
			Decision:           item.Decision,
			AmountMicrocredits: item.AmountMicrocredits,
			Reason:             item.Reason,
			IdempotencyKey:     item.IdempotencyKey,
		})
		if err != nil {
			receipts[i].Error = queryReceiptError(err)
			continue
		}
		receipts[i].TaskID = result.TaskID
		receipts[i].Result = &result
	}

	succeeded, failed := 0, 0
	for _, receipt := range receipts {
		if receipt.Error == "" {
			succeeded++
		} else {
			failed++
		}
	}
	if err := m.recordCallLogAudit(ctx, actor, api.AuditActionQueryUpstreamTaskBatch, "",
		"queried upstream tasks for call logs", map[string]string{
			"count":     strconv.Itoa(len(receipts)),
			"succeeded": strconv.Itoa(succeeded),
			"failed":    strconv.Itoa(failed),
		}); err != nil {
		return api.CallLogQueryTaskBatchResult{}, err
	}
	return api.CallLogQueryTaskBatchResult{Items: receipts}, nil
}

// queryReceiptError maps a per-item query-upstream failure onto the closed
// receipt error vocabulary. The task-side sentinels are tested first (narrowest
// class first), then the local channeladmin failures; anything else falls back
// to task_recovery_failed rather than inventing a new vocabulary entry.
func queryReceiptError(err error) string {
	switch {
	case errors.Is(err, taskapi.ErrRecoveryStateConflict),
		errors.Is(err, taskapi.ErrRecoveryIdempotencyConflict),
		errors.Is(err, taskapi.ErrConflict),
		errors.Is(err, taskapi.ErrFingerprintMismatch):
		return api.ReceiptErrorRecoveryConflict
	case errors.Is(err, taskapi.ErrRecoveryInvalidRequest),
		errors.Is(err, taskapi.ErrInvalid),
		errors.Is(err, taskapi.ErrMediaRecoveryRefunded):
		return api.ReceiptErrorInvalidRequest
	case errors.Is(err, api.ErrNotFound):
		return api.ReceiptErrorCallLogNotFound
	case errors.Is(err, api.ErrInvalidCallLog):
		return api.ReceiptErrorInvalidRequest
	default:
		return api.ReceiptErrorTaskRecoveryFailed
	}
}

// receiptErrorFromTaskCode maps a task-side receipt code (taskapi.RecoveryErrorCode*
// vocabulary) onto the channeladmin receipt vocabulary. A conflict maps to
// recovery_conflict, an invalid request to invalid_request, and every other or
// empty code to task_recovery_failed. The task code is the stable string the
// task receipt carries when the adapter forwards a batch answer without
// unwrapping the sentinel.
func receiptErrorFromTaskCode(code string) string {
	switch code {
	case taskapi.RecoveryErrorCodeIdempotencyConflict,
		taskapi.RecoveryErrorCodeStateConflict:
		return api.ReceiptErrorRecoveryConflict
	case taskapi.RecoveryErrorCodeInvalid:
		return api.ReceiptErrorInvalidRequest
	default:
		return api.ReceiptErrorTaskRecoveryFailed
	}
}

// recordQueryTaskAudit writes one audit entry for one QueryUpstreamTask attempt.
// The metadata holds the outcome, resolved task/provider identifiers and a
// provider status on success, or a bounded redacted error summary on failure.
// The returned error joins the original operation error with any audit sink
// failure, so neither is dropped; when there is no operation error the audit
// error propagates alone.
func (m *Module) recordQueryTaskAudit(ctx context.Context, actor, logID, outcome, taskID, providerRequestID, providerStatus string, err error) error {
	meta := map[string]string{
		"outcome": outcome,
		"log_id":  logID,
	}
	if taskID != "" {
		meta["task_id"] = taskID
	}
	if providerRequestID != "" {
		meta["provider_request_id"] = providerRequestID
	}
	if providerStatus != "" {
		meta["provider_status"] = providerStatus
	}
	if err != nil {
		meta["error_summary"] = m.logs.Summary(err.Error())
	}
	summary := "queried upstream task for call log"
	if outcome != api.AuditOutcomeSuccess {
		summary = "upstream task query failed for call log"
	}
	recordErr := m.recordCallLogAudit(ctx, actor, api.AuditActionQueryUpstreamTask, logID, summary, meta)
	if recordErr != nil {
		if err != nil {
			return errors.Join(err, recordErr)
		}
		return recordErr
	}
	return err
}
