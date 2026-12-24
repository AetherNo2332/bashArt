package channeladmin

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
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
	single    []api.CallLogMediaRecoveryRequest
	batch     []api.CallLogMediaRecoveryBatchRequest
	singleR   api.CallLogMediaRecoveryResult
	batchR    api.CallLogMediaRecoveryBatchResult
	singleErr error
	batchErr  error
}

func (f *fakeRecoveryAdmin) RecoverMedia(_ context.Context, _ string, req api.CallLogMediaRecoveryRequest) (api.CallLogMediaRecoveryResult, error) {
	f.single = append(f.single, req)
	return f.singleR, f.singleErr
}

func (f *fakeRecoveryAdmin) RecoverMediaBatch(_ context.Context, _ string, req api.CallLogMediaRecoveryBatchRequest) (api.CallLogMediaRecoveryBatchResult, error) {
	f.batch = append(f.batch, req)
	return f.batchR, f.batchErr
}

type fakeUpstreamQuerier struct {
	req    api.UpstreamTaskQueryRequest
	result api.UpstreamTaskQueryResult
	err    error
	calls  int
}

func (f *fakeUpstreamQuerier) QueryUpstreamTask(_ context.Context, req api.UpstreamTaskQueryRequest) (api.UpstreamTaskQueryResult, error) {
	f.calls++
	f.req = req
	return f.result, f.err
}

func newRecoveryTestModule(t *testing.T, recovery api.CallLogMediaRecoveryAdmin, querier api.UpstreamTaskQuerier) (*Module, *contracttest.Memory, *recordingAudit) {
	t.Helper()
	memory := contracttest.NewMemory()
	audit := &recordingAudit{}
	store := &auditStore{Memory: memory, audit: audit}
	deps := memory.Deps()
	deps.Store = store
	deps.Audit = audit
	deps.MediaRecovery = recovery
	deps.UpstreamTaskQuery = querier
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
	m, memory, audit := newRecoveryTestModule(t, recovery, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-1", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.RecoverMedia(ctx, "admin-1", "l1", api.CallLogMediaRecoveryRequest{
		Decision:           api.MediaRecoveryDecisionRestoreCharge,
		AmountMicrocredits: 120,
		Reason:             "refunded video needs rerun",
	})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if result.LogID != "l1" || result.TaskID != "t1" || result.OrderID != "o1" || result.Replayed {
		t.Fatalf("result = %+v", result)
	}
	if len(recovery.single) != 1 || recovery.single[0].TaskID != "t1" || recovery.single[0].Decision != api.MediaRecoveryDecisionRestoreCharge {
		t.Fatalf("recovery request = %+v", recovery.single)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("audits = %d, want 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.action != api.AuditActionRecoverMedia || entry.targetType != api.AuditTargetTypeCallLog || entry.targetID != "l1" {
		t.Fatalf("audit entry = %+v", entry)
	}
	if entry.metadata["decision"] != api.MediaRecoveryDecisionRestoreCharge || entry.metadata["log_id"] != "l1" {
		t.Fatalf("audit metadata = %+v", entry.metadata)
	}
}

func TestRecoverMediaValidationFailures(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	cases := []struct {
		name string
		req  api.CallLogMediaRecoveryRequest
	}{
		{"bad decision", api.CallLogMediaRecoveryRequest{Decision: "refund", Reason: "x"}},
		{"restore charge without amount", api.CallLogMediaRecoveryRequest{Decision: api.MediaRecoveryDecisionRestoreCharge, Reason: "x"}},
		{"waive with amount", api.CallLogMediaRecoveryRequest{Decision: api.MediaRecoveryDecisionWaive, AmountMicrocredits: 10, Reason: "x"}},
		{"missing reason", api.CallLogMediaRecoveryRequest{Decision: api.MediaRecoveryDecisionWaive}},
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

	if _, err := m.RecoverMedia(ctx, "", "l1", api.CallLogMediaRecoveryRequest{Decision: api.MediaRecoveryDecisionWaive, Reason: "x"}); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("actor err = %v", err)
	}
	if _, err := m.RecoverMedia(ctx, "admin-1", "", api.CallLogMediaRecoveryRequest{Decision: api.MediaRecoveryDecisionWaive, Reason: "x"}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty log id err = %v", err)
	}
}

func TestRecoverMediaNotFoundAndNoTask(t *testing.T) {
	ctx := context.Background()
	recovery := &fakeRecoveryAdmin{}
	m, memory, _ := newRecoveryTestModule(t, recovery, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l-no-task", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.RecoverMedia(ctx, "admin-1", "missing", api.CallLogMediaRecoveryRequest{
		Decision: api.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing log err = %v, want ErrNotFound", err)
	}
	if _, err := m.RecoverMedia(ctx, "admin-1", "l-no-task", api.CallLogMediaRecoveryRequest{
		Decision: api.MediaRecoveryDecisionWaive, Reason: "x",
	}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("no task err = %v, want ErrInvalidCallLog", err)
	}
	if len(recovery.single) != 0 {
		t.Fatalf("local failures must not reach the port")
	}
}

func TestRecoverMediaNilPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newRecoveryTestModule(t, nil, nil)
	_, err := m.RecoverMedia(ctx, "admin-1", "l1", api.CallLogMediaRecoveryRequest{
		Decision: api.MediaRecoveryDecisionWaive, Reason: "x",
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
	m, memory, audit := newRecoveryTestModule(t, recovery, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l2", TaskID: "t2", Status: "failed", CreatedAt: time.Now().UTC()})
	seedLog(t, memory, api.ApiCallLog{ID: "l3", Status: "failed", CreatedAt: time.Now().UTC()})

	req := api.CallLogMediaRecoveryBatchRequest{Items: []api.CallLogMediaRecoveryBatchItem{
		{LogID: "l1", Decision: api.MediaRecoveryDecisionWaive, Reason: "a"},
		{LogID: "l2", Decision: api.MediaRecoveryDecisionRestoreCharge, AmountMicrocredits: 50, Reason: "b"},
		{LogID: "l3", Decision: api.MediaRecoveryDecisionWaive, Reason: "c"}, // no task_id
		{LogID: "missing", Decision: api.MediaRecoveryDecisionWaive, Reason: "d"},
		{LogID: "", Decision: api.MediaRecoveryDecisionWaive, Reason: "e"},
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
	m, _, _ := newRecoveryTestModule(t, recovery, nil)

	if _, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("empty batch err = %v", err)
	}
	items := make([]api.CallLogMediaRecoveryBatchItem, api.MaxMediaRecoveryBatchSize+1)
	for i := range items {
		items[i] = api.CallLogMediaRecoveryBatchItem{LogID: "x", Decision: api.MediaRecoveryDecisionWaive, Reason: "y"}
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
	m, _, _ := newRecoveryTestModule(t, nil, nil)
	_, err := m.RecoverMediaBatch(ctx, "admin-1", api.CallLogMediaRecoveryBatchRequest{
		Items: []api.CallLogMediaRecoveryBatchItem{{LogID: "l1", Decision: api.MediaRecoveryDecisionWaive, Reason: "x"}},
	})
	if !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("err = %v, want ErrOutboundUnavailable", err)
	}
}

func TestQueryUpstreamTaskSuccess(t *testing.T) {
	ctx := context.Background()
	querier := &fakeUpstreamQuerier{result: api.UpstreamTaskQueryResult{
		TaskID: "t1", Status: "succeeded", Stage: "render", ProviderStatus: "done", PollCount: 3,
	}}
	m, memory, audit := newRecoveryTestModule(t, nil, querier)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", ProviderRequestID: "pr-1", Model: "m1", Capability: "video", Status: "failed", CreatedAt: time.Now().UTC()})

	result, err := m.QueryUpstreamTask(ctx, "admin-1", "l1", api.UpstreamTaskQueryRequest{})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if result.TaskID != "t1" || result.PollCount != 3 {
		t.Fatalf("result = %+v", result)
	}
	if querier.req.TaskID != "t1" || querier.req.ProviderRequestID != "pr-1" || querier.req.LogID != "l1" {
		t.Fatalf("querier request = %+v", querier.req)
	}
	if len(audit.entries) != 1 || audit.entries[0].action != api.AuditActionQueryUpstreamTask {
		t.Fatalf("audit = %+v", audit.entries)
	}
}

func TestQueryUpstreamTaskOverrideProviderRequestID(t *testing.T) {
	ctx := context.Background()
	querier := &fakeUpstreamQuerier{}
	m, memory, _ := newRecoveryTestModule(t, nil, querier)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	_, err := m.QueryUpstreamTask(ctx, "admin-1", "l1", api.UpstreamTaskQueryRequest{ProviderRequestID: "pr-override"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if querier.req.ProviderRequestID != "pr-override" {
		t.Fatalf("provider request id = %q", querier.req.ProviderRequestID)
	}
}

func TestQueryUpstreamTaskRejectsLogWithoutTaskFacts(t *testing.T) {
	ctx := context.Background()
	querier := &fakeUpstreamQuerier{}
	m, memory, _ := newRecoveryTestModule(t, nil, querier)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.QueryUpstreamTask(ctx, "admin-1", "l1", api.UpstreamTaskQueryRequest{}); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("err = %v, want ErrInvalidCallLog", err)
	}
	if querier.calls != 0 {
		t.Fatalf("local failure must not reach the querier")
	}
}

func TestQueryUpstreamTaskNilPortAndErrorPropagation(t *testing.T) {
	ctx := context.Background()
	m, memory, _ := newRecoveryTestModule(t, nil, nil)
	seedLog(t, memory, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})

	if _, err := m.QueryUpstreamTask(ctx, "admin-1", "l1", api.UpstreamTaskQueryRequest{}); !errors.Is(err, api.ErrOutboundUnavailable) {
		t.Fatalf("nil querier err = %v", err)
	}

	querier := &fakeUpstreamQuerier{err: errors.New("upstream down")}
	m2, memory2, _ := newRecoveryTestModule(t, nil, querier)
	seedLog(t, memory2, api.ApiCallLog{ID: "l1", TaskID: "t1", Status: "failed", CreatedAt: time.Now().UTC()})
	_, err := m2.QueryUpstreamTask(ctx, "admin-1", "l1", api.UpstreamTaskQueryRequest{})
	if !errors.Is(err, querier.err) {
		t.Fatalf("err = %v, want propagation", err)
	}
}
