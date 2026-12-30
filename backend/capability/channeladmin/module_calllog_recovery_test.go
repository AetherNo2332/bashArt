package channeladmin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
	taskapi "bashart/backend/capability/task/api"
)

type auditEntry struct {
	actor      string
	action     string
	targetType string
	targetID   string
	summary    string
	metadata   map[string]string
}

type recordingAudit struct {
	entries []auditEntry
}

func (a *recordingAudit) Record(_ context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	a.entries = append(a.entries, auditEntry{
		actor: actor, action: action, targetType: targetType,
		targetID: targetID, summary: summary, metadata: metadata,
	})
	return nil
}

type auditStore struct {
	*contracttest.Memory
	audit *recordingAudit
}

func (s *auditStore) Record(_ context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	return s.audit.Record(context.Background(), actor, action, targetType, targetID, summary, metadata)
}

type fakeRecoveryAdmin struct {
	single     []api.CallLogMediaRecoveryRequest
	batch      []api.CallLogMediaRecoveryBatchRequest
	byURL      []api.CallLogRecoverByURLRequest
	adminQuery []api.CallLogQueryUpstreamRequest
	singleR    api.CallLogMediaRecoveryResult
	batchR     api.CallLogMediaRecoveryBatchResult
	byURLR     api.CallLogMediaRecoveryResult
	queryR     api.CallLogQueryUpstreamResult
	singleErr  error
	batchErr   error
	byURLErr   error
	queryErr   error
	queryFn    func(actor string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error)
}

func (f *fakeRecoveryAdmin) RecoverMedia(_ context.Context, _ string, req api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
	f.single = append(f.single, req)
	return f.singleR, f.singleErr
}

func (f *fakeRecoveryAdmin) RecoverMediaBatch(_ context.Context, _ string, req api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error) {
	f.batch = append(f.batch, req)
	return f.batchR, f.batchErr
}

func (f *fakeRecoveryAdmin) RecoverMediaByURL(_ context.Context, _ string, req api.CallLogRecoverByURLRequest) (api.CallLogMediaRecoveryResult, error) {
	f.byURL = append(f.byURL, req)
	return f.byURLR, f.byURLErr
}

func (f *fakeRecoveryAdmin) AdminQueryUpstreamTask(_ context.Context, actor string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
	f.adminQuery = append(f.adminQuery, req)
	if f.queryFn != nil {
		return f.queryFn(actor, req)
	}
	return f.queryR, f.queryErr
}

func newRecoveryTestModule(t *testing.T, recovery api.CallLogMediaRecoveryAdmin) (*Module, *contracttest.Memory, *recordingAudit) {
	t.Helper()
	memory := contracttest.NewMemory()
	audit := &recordingAudit{}
	store := &auditStore{Memory: memory, audit: audit}
	deps := memory.Deps()
	deps.Store = store
	deps.Audit = audit
	deps.MediaRecovery = recovery
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return m, memory, audit
}

func seedLog(t *testing.T, memory *contracttest.Memory, entry api.ApiCallLog) {
	t.Helper()
	if err := memory.InsertCallLog(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverMediaSuccessRecordsAudit(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{singleR: api.CallLogMediaRecoveryResult{
		TaskID: "t1", OrderID: "o1", Status: "recovered", Replayed: false,
	}}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-1", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.RecoverMedia(ctx, "admin-1", "l1", api.CallLogMediaRecoveryRequest{
		Decision:           taskapi.MediaRecoveryDecisionRestoreCharge,
		AmountMicrocredits: 120,
		Reason:             "refunded video needs rerun",
	})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if result.LogID != "l1" || result.TaskID != "t1" || result.OrderID != "o1" || result.Replayed {
		t.Fatalf("result = %+v", result)
	}
	if len(recovery.single) != 1 || recovery.single[0].TaskID != "t1" || recovery.single[0].Decision != taskapi.MediaRecoveryDecisionRestoreCharge {
		t.Fatalf("recovery request = %+v", recovery.single)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.action != api.AuditActionRecoverMedia || entry.targetType != api.AuditTargetTypeCallLog || entry.targetID != "l1" {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.metadata["decision"] != taskapi.MediaRecoveryDecisionRestoreCharge || entry.metadata["log_id"] != "l1" {
		t.Fatalf("audit metadata = %+v", entry.metadata)
	}
}

// TestRecoverMediaIgnoresBodyTaskID locks the X13 alias seam: the task_id on
// the request DTO comes from the stored call log, and a body-supplied task_id
// is never forwarded to the recovery port.
func TestRecoverMediaIgnoresBodyTaskID(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{singleR: api.CallLogMediaRecoveryResult{TaskID: "t1", Status: "recovered"}}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.RecoverMedia(ctx, "admin-1", "l1", api.CallLogMediaRecoveryRequest{
		TaskID:             "forged-task-id",
		Decision:           taskapi.MediaRecoveryDecisionWaive,
		Reason:             "refunded video needs rerun",
	})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(recovery.single) != 1 {
		t.Fatalf("recovery requests = %d, want 1", len(recovery.single))
	}
	if recovery.single[0].TaskID != "t1" {
		t.Fatalf("forwarded task_id = %q, want stored log task_id %q (body task_id must be ignored)",
			recovery.single[0].TaskID, "t1")
	}
}

func TestRecoverMediaValidationFailures(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	cases := []struct {
		name string
		req  api.CallLogMediaRecoveryRequest
	}{
		{"bad decision", api.CallLogMediaRecoveryRequest{Decision: "refund", Reason: "x"}},
		{"restore charge without amount", api.CallLogMediaRecoveryRequest{Decision: taskapi.MediaRecoveryDecisionRestoreCharge, Reason: "x"}},
		{"waive with amount", api.CallLogMediaRecoveryRequest{Decision: taskapi.MediaRecoveryDecisionWaive, AmountMicrocredits: 10, Reason: "x"}},
		{"missing reason", api.CallLogMediaRecoveryRequest{Decision: taskapi.MediaRecoveryDecisionWaive}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.RecoverMedia(ctx, "admin-1", "l1", tc.req)
			if !errors.Is(err, api.ErrInvalidCallLog) {
				t.Fatalf("err = %v, want ErrInvalidCallLog", err)
			}
		})
	}
	if len(recovery.single) != 0 {
		t.Fatalf("invalid request must not reach the port: %+v", recovery.single)
	}

	if _, err := m.RecoverMedia(ctx, "", "l1", api.CallLogMediaRecoveryRequest{Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("actor err = %v", err)
	}
	if _, err := m.RecoverMedia(ctx, "admin-1", "", api.CallLogMediaRecoveryRequest{Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty log id err = %v", err)
	}
}

func TestRecoverMediaNotFoundAndNoTask(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l-no-task", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.RecoverMedia(ctx, "admin-1", "missing", api.CallLogMediaRecoveryRequest{
		Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing log err = %v, want ErrNotFound", err)
	}
	if _, err := m.RecoverMedia(ctx, "admin-1", "l-no-task", api.CallLogMediaRecoveryRequest{
		Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("no task err = %v, want ErrInvalidCallLog", err)
	}
	if len(recovery.single) != 0 {
		t.Fatalf("local failures must not reach the port")
	}
}

func TestRecoverMediaNilPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newRecoveryTestModule(t, nil)
	_, err := m.RecoverMedia(ctx, "admin-1", "l1", api.CallLogMediaRecoveryRequest{
		Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("err = %v, want ErrOutboundUnavailable", err)
	}
}

func TestRecoverMediaBatchPartialSuccess(t *testing.T) {
	ctx := context.Background()
	batchR := api.CallLogMediaRecoveryBatchResult{Items: []api.CallLogMediaRecoveryReceipt{
		{TaskID: "t1", Result: &api.CallLogMediaRecoveryResult{TaskID: "t1", Status: "recovered"}},
		{TaskID: "t2", Result: &api.CallLogMediaRecoveryResult{TaskID: "t2", Replayed: true}},
	}}
	recovery := &fakeRecoveryAdmin{batchR: batchR}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l2", TaskID: "t2", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l3", Status: "failed", CreatedAt: time.Now().UTC()})

	req := api.CallLogMediaRecoveryBatchRequest{Items: []api.CallLogMediaRecoveryBatchItem{
		{LogID: "l1", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "a"},
		{LogID: "l2", Decision: taskapi.MediaRecoveryDecisionRestoreCharge, AmountMicrocredits: 50, Reason: "b"},
		{LogID: "l3", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "c"}, // no task_id
		{LogID: "missing", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "d"},
		{LogID: "", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "e"},
		{LogID: "l-bad", Decision: "nope", Reason: "f"},
	}}
	result, err := m.RecoverMediaBatch(ctx, "admin-1", req)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(result.Items) != 6 {
		t.Fatalf("items = %+v", result.Items)
	}
	byLog := map[string]api.CallLogMediaRecoveryReceipt{}
	for _, receipt := range result.Items {
		byLog[receipt.LogID] = receipt
	}
	if byLog["l1"].Result == nil || byLog["l1"].Result.TaskID != "t1" {
		t.Fatalf("l1 receipt = %+v", byLog["l1"])
	}
	if byLog["l2"].Result == nil || !byLog["l2"].Result.Replayed {
		t.Fatalf("l2 receipt = %+v", byLog["l2"])
	}
	if byLog["l3"].Error != api.ReceiptErrorCallLogNoTask {
		t.Fatalf("l3 error = %q", byLog["l3"].Error)
	}
	if byLog["missing"].Error != api.ReceiptErrorCallLogNotFound {
		t.Fatalf("missing error = %q", byLog["missing"].Error)
	}
	if byLog[""].Error != api.ReceiptErrorInvalidRequest {
		t.Fatalf("empty id error = %q", byLog[""].Error)
	}
	if byLog["l-bad"].Error != api.ReceiptErrorInvalidRequest {
		t.Fatalf("bad decision error = %q", byLog["l-bad"].Error)
	}
	// The port is called once, in batch shape, with only the locally valid items.
	if len(recovery.batch) != 1 || len(recovery.batch[0].Items) != 2 {
		t.Fatalf("batch port calls = %+v", recovery.batch)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("batch audit = %d, want 1 summary", len(audit.entries))
	}
	if audit.entries[0].action != api.AuditActionRecoverMediaBatch {
		t.Fatalf("audit action = %q", audit.entries[0].action)
	}
	if audit.entries[0].metadata["count"] != "6" || audit.entries[0].metadata["succeeded"] != "2" || audit.entries[0].metadata["failed"] != "4" {
		t.Fatalf("batch audit metadata = %+v", audit.entries[0].metadata)
	}
}

func TestRecoverMediaBatchRejectsEmptyAndOversized(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, _, _ := newRecoveryTestModule(t, recovery)

	if _, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty batch err = %v", err)
	}
	items := make([]api.CallLogMediaRecoveryBatchItem, taskapi.MaxMediaRecoveryBatchSize+1)
	for i := range items {
		items[i] = api.CallLogMediaRecoveryBatchItem{LogID: "x", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "y"}
	}
	if _, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{Items: items}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("oversized batch err = %v", err)
	}
	if len(recovery.batch) != 0 {
		t.Fatalf("rejected batch must not reach the port")
	}
}

func TestRecoverMediaBatchNilPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newRecoveryTestModule(t, nil)
	_, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{
		Items: []api.CallLogMediaRecoveryBatchItem{{LogID: "l1", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}},
	})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("err = %v, want ErrOutboundUnavailable", err)
	}
}

func TestAdminQueryUpstreamTaskSuccess(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{queryR: api.CallLogQueryUpstreamResult{
		TaskID: "t1", OrderID: "o1", Status: "succeeded", ProviderStatus: "succeeded",
		Recovered: true, Replayed: false,
		Resource: &api.CallLogQueryUpstreamResource{ID: "res-1", Kind: "video", Role: "output", Name: "clip.mp4"},
	}}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-1", Model: "m1", Capability: "video", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{
		Decision: "restore_charge", IdempotencyKey: "idem-1",
	})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if result.TaskID != "t1" || result.OrderID != "o1" || result.Status != "succeeded" || result.ProviderStatus != "succeeded" ||
		!result.Recovered || result.Replayed || result.Resource == nil || result.Resource.ID != "res-1" {
		t.Fatalf("result = %+v", result)
	}
	if len(recovery.adminQuery) != 1 {
		t.Fatalf("port calls = %+v", recovery.adminQuery)
	}
	portReq := recovery.adminQuery[0]
	if portReq.TaskID != "t1" || portReq.LogID != "l1" || portReq.ProviderRequestID != "pr-1" ||
		portReq.Decision != "restore_charge" || portReq.IdempotencyKey != "idem-1" {
		t.Fatalf("port request = %+v", portReq)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.action != api.AuditActionQueryUpstreamTask || entry.targetType != api.AuditTargetTypeCallLog || entry.targetID != "l1" {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.metadata["outcome"] != api.AuditOutcomeSuccess {
		t.Fatalf("audit outcome = %q, want success", entry.metadata["outcome"])
	}
	if entry.metadata["provider_status"] != "succeeded" {
		t.Fatalf("audit provider_status = %q", entry.metadata["provider_status"])
	}
	if entry.metadata["task_id"] != "t1" || entry.metadata["provider_request_id"] != "pr-1" {
		t.Fatalf("audit identifiers = %+v", entry.metadata)
	}
	if _, ok := entry.metadata["error_summary"]; ok {
		t.Fatalf("success audit must not carry an error summary: %+v", entry.metadata)
	}
}

func TestAdminQueryUpstreamTaskOverrideProviderRequestID(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-stored", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{ProviderRequestID: "pr-override"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if recovery.adminQuery[0].ProviderRequestID != "pr-override" {
		t.Fatalf("provider request id = %q", recovery.adminQuery[0].ProviderRequestID)
	}
}

func TestAdminQueryUpstreamTaskRejectsLogWithoutTaskID(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	// A stored provider_request_id must not rescue a log without a task_id.
	seedLog(t, memory, api.ApiCallLog{ID: "l1", ProviderRequestID: "pr-1", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{ProviderRequestID: "pr-override"}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("err = %v, want ErrInvalidCallLog", err)
	}
	if len(recovery.adminQuery) != 0 {
		t.Fatalf("local failure must not reach the port: %+v", recovery.adminQuery)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 validation failure", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.metadata["outcome"] != api.AuditOutcomeInvalidRequest {
		t.Fatalf("audit outcome = %q, want invalid_request", entry.metadata["outcome"])
	}
	if entry.metadata["error_summary"] == "" {
		t.Fatalf("validation failure audit must carry an error summary: %+v", entry.metadata)
	}
}

func TestAdminQueryUpstreamTaskRejectsEmptyLogID(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, _, audit := newRecoveryTestModule(t, recovery)

	if _, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "  ", api.CallLogQueryUpstreamRequest{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("err = %v, want ErrInvalidCallLog", err)
	}
	if len(recovery.adminQuery) != 0 {
		t.Fatalf("validation failure must not reach the port")
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 validation failure", len(audit.entries))
	}
	if audit.entries[0].metadata["outcome"] != api.AuditOutcomeInvalidRequest {
		t.Fatalf("audit outcome = %+v", audit.entries[0].metadata)
	}
}

func TestAdminQueryUpstreamTaskNotFoundIsAudited(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, _, audit := newRecoveryTestModule(t, recovery)

	if _, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "missing", api.CallLogQueryUpstreamRequest{}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if len(recovery.adminQuery) != 0 {
		t.Fatalf("not-found must not reach the port")
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 not-found failure", len(audit.entries))
	}
	if audit.entries[0].metadata["outcome"] != api.AuditOutcomeNotFound {
		t.Fatalf("audit outcome = %+v", audit.entries[0].metadata)
	}
}

func TestAdminQueryUpstreamTaskNilPortFailsClosedAndIsAudited(t *testing.T) {
	ctx := context.Background()
	m, memory, audit := newRecoveryTestModule(t, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{}); !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("nil port err = %v, want ErrOutboundUnavailable", err)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 unavailable failure", len(audit.entries))
	}
	if audit.entries[0].metadata["outcome"] != api.AuditOutcomeUnavailable {
		t.Fatalf("audit outcome = %+v", audit.entries[0].metadata)
	}
}

func TestAdminQueryUpstreamTaskUpstreamErrorIsAuditedAndPropagates(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{queryErr: errors.New("upstream down")}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{})
	if !errors.Is(err, recovery.queryErr) {
		t.Fatalf("err = %v, want propagation", err)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 upstream failure", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.metadata["outcome"] != api.AuditOutcomeUpstreamError {
		t.Fatalf("audit outcome = %q, want upstream_error", entry.metadata["outcome"])
	}
	if entry.metadata["error_summary"] == "" || !strings.Contains(entry.metadata["error_summary"], "upstream down") {
		t.Fatalf("audit error_summary = %q", entry.metadata["error_summary"])
	}
}

func TestAdminQueryUpstreamTaskConflictPropagates(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{queryErr: taskapi.ErrRecoveryStateConflict}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.AdminQueryUpstreamTask(ctx, "admin-1", "l1", api.CallLogQueryUpstreamRequest{}); !errors.Is(err, taskapi.ErrRecoveryStateConflict) {
		t.Fatalf("err = %v, want ErrRecoveryStateConflict", err)
	}
}

func TestQueryUpstreamTaskBatchPartialSuccess(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{
		queryFn: func(_ string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
			if req.TaskID == "t2" {
				return api.CallLogQueryUpstreamResult{}, taskapi.ErrRecoveryIdempotencyConflict
			}
			return api.CallLogQueryUpstreamResult{TaskID: req.TaskID, Status: "succeeded", Recovered: true}, nil
		},
	}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-1", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l2", TaskID: "t2", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l3", Status: "failed", CreatedAt: time.Now().UTC()}) // no task_id

	req := api.CallLogQueryTaskBatchRequest{Items: []api.CallLogQueryTaskBatchItem{
		{LogID: "l1", ProviderRequestID: "pr-1"},
		{LogID: "l2"},
		{LogID: "l3"},
		{LogID: "missing"},
	}}
	result, err := m.QueryUpstreamTaskBatch(ctx, "admin-1", req)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(result.Items) != 4 {
		t.Fatalf("items = %+v", result.Items)
	}
	byLog := map[string]api.CallLogQueryTaskBatchReceipt{}
	for _, receipt := range result.Items {
		byLog[receipt.LogID] = receipt
	}
	if byLog["l1"].Result == nil || byLog["l1"].Result.TaskID != "t1" || !byLog["l1"].Result.Recovered {
		t.Fatalf("l1 receipt = %+v", byLog["l1"])
	}
	if byLog["l2"].Error != api.ReceiptErrorRecoveryConflict {
		t.Fatalf("l2 receipt = %+v", byLog["l2"])
	}
	if byLog["l3"].Error != api.ReceiptErrorInvalidRequest {
		t.Fatalf("l3 receipt = %+v", byLog["l3"])
	}
	if byLog["missing"].Error != api.ReceiptErrorCallLogNotFound {
		t.Fatalf("missing receipt = %+v", byLog["missing"])
	}
	if len(recovery.adminQuery) != 2 {
		t.Fatalf("port calls = %d, want 2", len(recovery.adminQuery))
	}
	// One audit entry per attempted item plus one batch summary audit.
	if len(audit.entries) != 5 {
		t.Fatalf("audits = %d, want 5", len(audit.entries))
	}
	summary := audit.entries[len(audit.entries)-1]
	if summary.action != api.AuditActionQueryUpstreamTaskBatch {
		t.Fatalf("summary audit action = %q", summary.action)
	}
	if summary.metadata["count"] != "4" || summary.metadata["succeeded"] != "1" || summary.metadata["failed"] != "3" {
		t.Fatalf("batch audit metadata = %+v", summary.metadata)
	}
}

func TestQueryUpstreamTaskBatchRejectsEmptyAndOversized(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, _, _ := newRecoveryTestModule(t, recovery)

	if _, err := m.QueryUpstreamTaskBatch(ctx, "admin-1", api.CallLogQueryTaskBatchRequest{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty batch err = %v", err)
	}
	items := make([]api.CallLogQueryTaskBatchItem, taskapi.MaxMediaRecoveryBatchSize+1)
	for i := range items {
		items[i] = api.CallLogQueryTaskBatchItem{LogID: "x"}
	}
	if _, err := m.QueryUpstreamTaskBatch(ctx, "admin-1", api.CallLogQueryTaskBatchRequest{Items: items}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("oversized batch err = %v", err)
	}
	if len(recovery.adminQuery) != 0 {
		t.Fatalf("rejected batch must not reach the port")
	}
}

func TestQueryUpstreamTaskBatchNilPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newRecoveryTestModule(t, nil)
	_, err := m.QueryUpstreamTaskBatch(ctx, "admin-1", api.CallLogQueryTaskBatchRequest{
		Items: []api.CallLogQueryTaskBatchItem{{LogID: "l1"}},
	})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("err = %v, want ErrOutboundUnavailable", err)
	}
}

func TestRecoverMediaByURLSuccessRecordsAudit(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{byURLR: api.CallLogMediaRecoveryResult{
		TaskID: "t1", OrderID: "o1", Status: "recovered", Replayed: false,
	}}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-stored", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.RecoverMediaByURL(ctx, "admin-1", "l1", api.CallLogRecoverByURLRequest{
		ProviderRequestID:  "pr-override",
		SourceURL:          "https://cdn.example.com/videos/clip.mp4?token=secret-abc&x=1#frag",
		Decision:           taskapi.MediaRecoveryDecisionRestoreCharge,
		AmountMicrocredits: 120,
		Reason:             "refunded video needs rerun",
		IdempotencyKey:     "idem-1",
	})
	if err != nil {
		t.Fatalf("recover by url: %v", err)
	}
	if result.LogID != "l1" || result.TaskID != "t1" || result.OrderID != "o1" || result.Replayed {
		t.Fatalf("result = %+v", result)
	}
	if len(recovery.byURL) != 1 {
		t.Fatalf("port calls = %+v", recovery.byURL)
	}
	req := recovery.byURL[0]
	if req.TaskID != "t1" || req.SourceURL == "" || req.Decision != taskapi.MediaRecoveryDecisionRestoreCharge ||
		req.AmountMicrocredits != 120 || req.Reason != "refunded video needs rerun" || req.IdempotencyKey != "idem-1" {
		t.Fatalf("port request = %+v", req)
	}
	if req.ProviderRequestID != "pr-override" {
		t.Fatalf("provider request id = %q", req.ProviderRequestID)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.action != api.AuditActionRecoverURL || entry.targetType != api.AuditTargetTypeCallLog || entry.targetID != "l1" {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.metadata["outcome"] != api.AuditOutcomeSuccess {
		t.Fatalf("audit outcome = %q", entry.metadata["outcome"])
	}
	if entry.metadata["task_id"] != "t1" || entry.metadata["provider_request_id"] != "pr-override" ||
		entry.metadata["decision"] != taskapi.MediaRecoveryDecisionRestoreCharge {
		t.Fatalf("audit identifiers = %+v", entry.metadata)
	}
	redacted := entry.metadata["source_url"]
	if redacted != "https://cdn.example.com/videos/clip.mp4" {
		t.Fatalf("redacted source_url = %q", redacted)
	}
	for _, leaked := range []string{"secret-abc", "token=", "?", "#frag"} {
		if strings.Contains(entry.metadata["source_url"], leaked) {
			t.Fatalf("audit source_url leaked %q: %q", leaked, entry.metadata["source_url"])
		}
	}
	if _, ok := entry.metadata["error_summary"]; ok {
		t.Fatalf("success audit must not carry an error summary: %+v", entry.metadata)
	}
}

func TestRecoverMediaByURLFallsBackToStoredProviderRequestID(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-stored", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.RecoverMediaByURL(ctx, "admin-1", "l1", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4",
		Decision:  taskapi.MediaRecoveryDecisionWaive,
		Reason:    "x",
	})
	if err != nil {
		t.Fatalf("recover by url: %v", err)
	}
	if recovery.byURL[0].ProviderRequestID != "pr-stored" {
		t.Fatalf("provider request id = %q, want stored pr-stored", recovery.byURL[0].ProviderRequestID)
	}
}

func TestRecoverMediaByURLValidationFailures(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	cases := []struct {
		name string
		req  api.CallLogRecoverByURLRequest
	}{
		{"bad decision", api.CallLogRecoverByURLRequest{SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: "refund", Reason: "x"}},
		{"restore charge without amount", api.CallLogRecoverByURLRequest{SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionRestoreCharge, Reason: "x"}},
		{"waive with amount", api.CallLogRecoverByURLRequest{SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, AmountMicrocredits: 10, Reason: "x"}},
		{"missing reason", api.CallLogRecoverByURLRequest{SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive}},
		{"empty url", api.CallLogRecoverByURLRequest{Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}},
		{"non http scheme", api.CallLogRecoverByURLRequest{SourceURL: "ftp://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}},
		{"url with credentials", api.CallLogRecoverByURLRequest{SourceURL: "https://admin:secret@cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(audit.entries)
			_, err := m.RecoverMediaByURL(ctx, "admin-1", "l1", tc.req)
			if !errors.Is(err, api.ErrInvalidCallLog) {
				t.Fatalf("err = %v, want ErrInvalidCallLog", err)
			}
			if len(recovery.byURL) != 0 {
				t.Fatalf("invalid request must not reach the port: %+v", recovery.byURL)
			}
			if len(audit.entries) != before+1 {
				t.Fatalf("audits = %d, want 1 validation failure", len(audit.entries)-before)
			}
			entry := audit.entries[len(audit.entries)-1]
			if entry.metadata["outcome"] != api.AuditOutcomeInvalidRequest {
				t.Fatalf("audit outcome = %q, want invalid_request", entry.metadata["outcome"])
			}
			if entry.metadata["error_summary"] == "" {
				t.Fatalf("validation failure audit must carry an error summary: %+v", entry.metadata)
			}
		})
	}

	if _, err := m.RecoverMediaByURL(ctx, "", "l1", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("actor err = %v", err)
	}
	if _, err := m.RecoverMediaByURL(ctx, "admin-1", "  ", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty log id err = %v", err)
	}
}

func TestRecoverMediaByURLNotFoundAndNoTask(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l-no-task", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.RecoverMediaByURL(ctx, "admin-1", "missing", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing log err = %v, want ErrNotFound", err)
	}
	if _, err := m.RecoverMediaByURL(ctx, "admin-1", "l-no-task", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("no task err = %v, want ErrInvalidCallLog", err)
	}
	if len(recovery.byURL) != 0 {
		t.Fatalf("local failures must not reach the port")
	}
	if len(audit.entries) != 2 {
		t.Fatalf("audits = %d, want 2", len(audit.entries))
	}
	if audit.entries[0].metadata["outcome"] != api.AuditOutcomeNotFound {
		t.Fatalf("not-found audit outcome = %+v", audit.entries[0].metadata)
	}
	if audit.entries[1].metadata["outcome"] != api.AuditOutcomeInvalidRequest {
		t.Fatalf("no-task audit outcome = %+v", audit.entries[1].metadata)
	}
}

func TestRecoverMediaByURLNilPortFailsClosedAndIsAudited(t *testing.T) {
	ctx := context.Background()
	m, memory, audit := newRecoveryTestModule(t, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.RecoverMediaByURL(ctx, "admin-1", "l1", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("nil port err = %v, want ErrOutboundUnavailable", err)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 unavailable failure", len(audit.entries))
	}
	if audit.entries[0].metadata["outcome"] != api.AuditOutcomeUnavailable {
		t.Fatalf("audit outcome = %+v", audit.entries[0].metadata)
	}
}

func TestRecoverMediaByURLUpstreamErrorIsAuditedAndPropagates(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{byURLErr: errors.New("upstream down")}
	m, memory, audit := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.RecoverMediaByURL(ctx, "admin-1", "l1", api.CallLogRecoverByURLRequest{
		SourceURL: "https://cdn.example.com/v/clip.mp4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "x",
	})
	if !errors.Is(err, recovery.byURLErr) {
		t.Fatalf("err = %v, want propagation", err)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1 upstream failure", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.metadata["outcome"] != api.AuditOutcomeUpstreamError {
		t.Fatalf("audit outcome = %q, want upstream_error", entry.metadata["outcome"])
	}
	if entry.metadata["error_summary"] == "" || !strings.Contains(entry.metadata["error_summary"], "upstream down") {
		t.Fatalf("audit error_summary = %q", entry.metadata["error_summary"])
	}
}

func TestQueryReceiptError(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{taskapi.ErrRecoveryStateConflict, api.ReceiptErrorRecoveryConflict},
		{taskapi.ErrRecoveryIdempotencyConflict, api.ReceiptErrorRecoveryConflict},
		{taskapi.ErrConflict, api.ReceiptErrorRecoveryConflict},
		{taskapi.ErrFingerprintMismatch, api.ReceiptErrorRecoveryConflict},
		{taskapi.ErrRecoveryInvalidRequest, api.ReceiptErrorInvalidRequest},
		{taskapi.ErrInvalid, api.ReceiptErrorInvalidRequest},
		{taskapi.ErrMediaRecoveryRefunded, api.ReceiptErrorInvalidRequest},
		{api.ErrNotFound, api.ReceiptErrorCallLogNotFound},
		{api.ErrInvalidCallLog, api.ReceiptErrorInvalidRequest},
		{taskapi.ErrNotFound, api.ReceiptErrorTaskRecoveryFailed},
		{taskapi.ErrRecoveryUnavailable, api.ReceiptErrorTaskRecoveryFailed},
		{errors.New("boom"), api.ReceiptErrorTaskRecoveryFailed},
	}
	for _, tc := range cases {
		if got := queryReceiptError(tc.err); got != tc.code {
			t.Fatalf("queryReceiptError(%v)=%q, want %q", tc.err, got, tc.code)
		}
	}
	// Wrapped errors keep the narrowest sentinel class.
	if got := queryReceiptError(fmt.Errorf("%w: detail", taskapi.ErrFingerprintMismatch)); got != api.ReceiptErrorRecoveryConflict {
		t.Fatalf("wrapped fingerprint = %q", got)
	}
}

func TestReceiptErrorFromTaskCode(t *testing.T) {
	cases := []struct {
		code string
		want string
	}{
		{taskapi.RecoveryErrorCodeIdempotencyConflict, api.ReceiptErrorRecoveryConflict},
		{taskapi.RecoveryErrorCodeStateConflict, api.ReceiptErrorRecoveryConflict},
		{taskapi.RecoveryErrorCodeInvalid, api.ReceiptErrorInvalidRequest},
		{taskapi.RecoveryErrorCodeNotFound, api.ReceiptErrorTaskRecoveryFailed},
		{taskapi.RecoveryErrorCodeUnavailable, api.ReceiptErrorTaskRecoveryFailed},
		{taskapi.RecoveryErrorCodeInternal, api.ReceiptErrorTaskRecoveryFailed},
		{"", api.ReceiptErrorTaskRecoveryFailed},
		{"unknown.code", api.ReceiptErrorTaskRecoveryFailed},
	}
	for _, tc := range cases {
		if got := receiptErrorFromTaskCode(tc.code); got != tc.want {
			t.Fatalf("receiptErrorFromTaskCode(%q)=%q, want %q", tc.code, got, tc.want)
		}
	}
}

func TestRecoverMediaBatchMapsTaskCodes(t *testing.T) {
	ctx := context.Background()
	batchR := api.CallLogMediaRecoveryBatchResult{Items: []api.CallLogMediaRecoveryReceipt{
		{TaskID: "t1", Error: taskapi.RecoveryErrorCodeStateConflict},
		{TaskID: "t2", Error: taskapi.RecoveryErrorCodeInvalid},
		{TaskID: "t3", Error: taskapi.RecoveryErrorCodeUnavailable},
		{TaskID: "t4", Error: ""},
	}}
	recovery := &fakeRecoveryAdmin{batchR: batchR}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l2", TaskID: "t2", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l3", TaskID: "t3", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l4", TaskID: "t4", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{Items: []api.CallLogMediaRecoveryBatchItem{
		{LogID: "l1", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "a"},
		{LogID: "l2", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "b"},
		{LogID: "l3", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "c"},
		{LogID: "l4", Decision: taskapi.MediaRecoveryDecisionWaive, Reason: "d"},
	}})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	byLog := map[string]api.CallLogMediaRecoveryReceipt{}
	for _, receipt := range result.Items {
		byLog[receipt.LogID] = receipt
	}
	if byLog["l1"].Error != api.ReceiptErrorRecoveryConflict {
		t.Fatalf("l1 = %+v", byLog["l1"])
	}
	if byLog["l2"].Error != api.ReceiptErrorInvalidRequest {
		t.Fatalf("l2 = %+v", byLog["l2"])
	}
	if byLog["l3"].Error != api.ReceiptErrorTaskRecoveryFailed {
		t.Fatalf("l3 = %+v", byLog["l3"])
	}
	if byLog["l4"].Error != api.ReceiptErrorTaskRecoveryFailed {
		t.Fatalf("l4 (empty code) = %+v", byLog["l4"])
	}
}

func TestQueryUpstreamTaskBatchMapsTaskSentinels(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{
		queryFn: func(_ string, req api.CallLogQueryUpstreamRequest) (api.CallLogQueryUpstreamResult, error) {
			switch req.TaskID {
			case "t1":
				return api.CallLogQueryUpstreamResult{}, taskapi.ErrRecoveryStateConflict
			case "t2":
				return api.CallLogQueryUpstreamResult{}, taskapi.ErrRecoveryInvalidRequest
			default:
				return api.CallLogQueryUpstreamResult{}, taskapi.ErrRecoveryUnavailable
			}
		},
	}
	m, memory, _ := newRecoveryTestModule(t, recovery)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l2", TaskID: "t2", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l3", TaskID: "t3", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.QueryUpstreamTaskBatch(ctx, "admin-1", api.CallLogQueryTaskBatchRequest{Items: []api.CallLogQueryTaskBatchItem{
		{LogID: "l1"},
		{LogID: "l2"},
		{LogID: "l3"},
	}})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	byLog := map[string]api.CallLogQueryTaskBatchReceipt{}
	for _, receipt := range result.Items {
		byLog[receipt.LogID] = receipt
	}
	if byLog["l1"].Error != api.ReceiptErrorRecoveryConflict {
		t.Fatalf("l1 = %+v", byLog["l1"])
	}
	if byLog["l2"].Error != api.ReceiptErrorInvalidRequest {
		t.Fatalf("l2 = %+v", byLog["l2"])
	}
	if byLog["l3"].Error != api.ReceiptErrorTaskRecoveryFailed {
		t.Fatalf("l3 = %+v", byLog["l3"])
	}
}
