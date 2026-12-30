package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// The platform execution routes under test are the five B02 §3.1 endpoints:
// control/submit, control/claim, control/renew, control/release and model-step.
// Every test uses narrow fakes for Identity, Task and the model-step runner so
// the tests stay deterministic and never touch a database or provider.

const (
	execTestServiceToken  = "exec-test-platform-service-token"
	execTestDelegationKey = "exec-test-delegation-signing-key"
	execTestApprovalKey   = "exec-test-approval-signing-key"
	execTestOwner         = "alice"
	execTestOtherOwner    = "bob"
	execTestWorkerID      = "worker-1"
	execTestRunID         = "run_1"
	execTestLeaseID       = "task-1"
	execTestFence         = int64(7)
	execTestLeaseTTL      = 90 * time.Second
	execTestClockSkew     = 5 * time.Second
)

func execTestNow() time.Time {
	return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
}

// --- call log shared by the fake Task store and the fake model-step runner ---

type execTestLog struct {
	mu      sync.Mutex
	entries []string
}

func (l *execTestLog) add(entry string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *execTestLog) snapshot() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.entries...)
}

// --- Identity fake ---

type execTestIdentity struct {
	mu            sync.Mutex
	principals    map[string]identityapi.Principal
	lookupErr     map[string]error
	authorizeErr  error
	lookupCalls   []string
	authorizeReqs []identityapi.AccessRequest
	authorizeSubs []identityapi.Principal
}

func newExecTestIdentity(now time.Time) *execTestIdentity {
	return &execTestIdentity{
		principals: map[string]identityapi.Principal{
			execTestOwner:      execTestActivePrincipal(execTestOwner, now),
			execTestOtherOwner: execTestActivePrincipal(execTestOtherOwner, now),
		},
		lookupErr: map[string]error{},
	}
}

func execTestActivePrincipal(userID string, now time.Time) identityapi.Principal {
	return identityapi.Principal{
		UserID: userID, SessionID: "session-" + userID, OwnerKind: "user", Actor: "user",
		Role: "user", Status: "active", Capabilities: []identityapi.Capability{"read", "write"},
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
	}
}

func execTestTaskPrincipal(userID string, now time.Time) taskapi.Principal {
	return taskapi.Principal{
		UserID: userID, SessionID: "session-" + userID, OwnerKind: "user", Actor: "user",
		Role: "user", Status: "active", Capabilities: []identityapi.Capability{"read", "write"},
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
	}
}

func (i *execTestIdentity) TaskPrincipal(_ context.Context, userID string) (identityapi.Principal, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.lookupCalls = append(i.lookupCalls, userID)
	if err, ok := i.lookupErr[userID]; ok {
		return identityapi.Principal{}, err
	}
	principal, ok := i.principals[userID]
	if !ok {
		return identityapi.Principal{}, identityapi.ErrUnauthenticated
	}
	return principal, nil
}

func (i *execTestIdentity) Authorize(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.authorizeReqs = append(i.authorizeReqs, request)
	i.authorizeSubs = append(i.authorizeSubs, principal)
	return i.authorizeErr
}

func (i *execTestIdentity) lookups() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]string(nil), i.lookupCalls...)
}

func (i *execTestIdentity) authorizes() []identityapi.AccessRequest {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]identityapi.AccessRequest(nil), i.authorizeReqs...)
}

func (i *execTestIdentity) authorizePrincipals() []identityapi.Principal {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]identityapi.Principal(nil), i.authorizeSubs...)
}

func (i *execTestIdentity) setStatus(userID, status string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	principal := i.principals[userID]
	principal.UserID = userID
	principal.Status = status
	i.principals[userID] = principal
}

func (i *execTestIdentity) setPrincipal(userID string, principal identityapi.Principal) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.principals[userID] = principal
}

func (i *execTestIdentity) setLookupError(userID string, err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.lookupErr[userID] = err
}

func (i *execTestIdentity) setAuthorizeError(err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.authorizeErr = err
}

// --- Task fake ---

type execTestSubmitCall struct {
	principal  taskapi.Principal
	submission taskapi.Submission
}

type execTestClaimCall struct {
	consumerKind string
	capability   string
	taskType     string
	workerID     string
	lease        time.Duration
}

type execTestFenceCall struct {
	taskID   string
	workerID string
}

type execTestRenewCall struct {
	lease  taskapi.Lease
	extend time.Duration
}

type execTestCompleteCall struct {
	lease      taskapi.Lease
	completion taskapi.Completion
}

type execTestFailCall struct {
	lease  taskapi.Lease
	status string
	reason string
}

type execTestSnapshotCall struct {
	principal taskapi.Principal
	taskID    string
}

type execTestTasks struct {
	mu  sync.Mutex
	log *execTestLog

	submitFn   func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error)
	claimFn    func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error)
	fenceFn    func(context.Context, string, string) (taskapi.Lease, error)
	renewFn    func(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error)
	completeFn func(context.Context, taskapi.Lease, taskapi.Completion) error
	failFn     func(context.Context, taskapi.Lease, string, string) error
	snapshotFn func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error)

	submitCalls   []execTestSubmitCall
	claimCalls    []execTestClaimCall
	fenceCalls    []execTestFenceCall
	renewCalls    []execTestRenewCall
	completeCalls []execTestCompleteCall
	failCalls     []execTestFailCall
	snapshotCalls []execTestSnapshotCall
	callNames     []string
}

func (f *execTestTasks) record(name string) {
	f.mu.Lock()
	f.callNames = append(f.callNames, name)
	f.mu.Unlock()
	f.log.add(name)
}

func (f *execTestTasks) SubmitControlLease(ctx context.Context, principal taskapi.Principal, submission taskapi.Submission) (taskapi.Handle, error) {
	f.mu.Lock()
	f.submitCalls = append(f.submitCalls, execTestSubmitCall{principal: principal, submission: submission})
	fn := f.submitFn
	f.mu.Unlock()
	f.record("submit")
	if fn == nil {
		return taskapi.Handle{}, errors.New("unexpected Task.SubmitControlLease call")
	}
	return fn(ctx, principal, submission)
}

func (f *execTestTasks) ClaimScoped(ctx context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error) {
	f.mu.Lock()
	f.claimCalls = append(f.claimCalls, execTestClaimCall{
		consumerKind: consumerKind, capability: capability, taskType: taskType, workerID: workerID, lease: lease,
	})
	fn := f.claimFn
	f.mu.Unlock()
	f.record("claim")
	if fn == nil {
		return taskapi.Claim{}, errors.New("unexpected Task.ClaimScoped call")
	}
	return fn(ctx, consumerKind, capability, taskType, workerID, lease)
}

func (f *execTestTasks) FenceClaimed(ctx context.Context, taskID, workerID string) (taskapi.Lease, error) {
	f.mu.Lock()
	f.fenceCalls = append(f.fenceCalls, execTestFenceCall{taskID: taskID, workerID: workerID})
	fn := f.fenceFn
	f.mu.Unlock()
	f.record("fence")
	if fn == nil {
		return taskapi.Lease{}, errors.New("unexpected Task.FenceClaimed call")
	}
	return fn(ctx, taskID, workerID)
}

func (f *execTestTasks) RenewClaimed(ctx context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error) {
	f.mu.Lock()
	f.renewCalls = append(f.renewCalls, execTestRenewCall{lease: lease, extend: extend})
	fn := f.renewFn
	f.mu.Unlock()
	f.record("renew")
	if fn == nil {
		return taskapi.Lease{}, errors.New("unexpected Task.RenewClaimed call")
	}
	return fn(ctx, lease, extend)
}

func (f *execTestTasks) CompleteClaimed(ctx context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	f.mu.Lock()
	f.completeCalls = append(f.completeCalls, execTestCompleteCall{lease: lease, completion: completion})
	fn := f.completeFn
	f.mu.Unlock()
	f.record("complete")
	if fn == nil {
		return errors.New("unexpected Task.CompleteClaimed call")
	}
	return fn(ctx, lease, completion)
}

func (f *execTestTasks) FailClaimed(ctx context.Context, lease taskapi.Lease, status, reason string) error {
	f.mu.Lock()
	f.failCalls = append(f.failCalls, execTestFailCall{lease: lease, status: status, reason: reason})
	fn := f.failFn
	f.mu.Unlock()
	f.record("fail")
	if fn == nil {
		return errors.New("unexpected Task.FailClaimed call")
	}
	return fn(ctx, lease, status, reason)
}

func (f *execTestTasks) Snapshot(ctx context.Context, principal taskapi.Principal, taskID string) (taskapi.TaskSnapshot, error) {
	f.mu.Lock()
	f.snapshotCalls = append(f.snapshotCalls, execTestSnapshotCall{principal: principal, taskID: taskID})
	fn := f.snapshotFn
	f.mu.Unlock()
	f.record("snapshot")
	if fn == nil {
		return taskapi.TaskSnapshot{}, errors.New("unexpected Task.Snapshot call")
	}
	return fn(ctx, principal, taskID)
}

func (f *execTestTasks) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.callNames...)
}

func (f *execTestTasks) submits() []execTestSubmitCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestSubmitCall(nil), f.submitCalls...)
}

func (f *execTestTasks) claims() []execTestClaimCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestClaimCall(nil), f.claimCalls...)
}

func (f *execTestTasks) fences() []execTestFenceCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestFenceCall(nil), f.fenceCalls...)
}

func (f *execTestTasks) renews() []execTestRenewCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestRenewCall(nil), f.renewCalls...)
}

func (f *execTestTasks) completes() []execTestCompleteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestCompleteCall(nil), f.completeCalls...)
}

func (f *execTestTasks) fails() []execTestFailCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestFailCall(nil), f.failCalls...)
}

func (f *execTestTasks) snapshots() []execTestSnapshotCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]execTestSnapshotCall(nil), f.snapshotCalls...)
}

func (f *execTestTasks) setSubmitFn(fn func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitFn = fn
}

func (f *execTestTasks) setClaimFn(fn func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimFn = fn
}

func (f *execTestTasks) setFenceFn(fn func(context.Context, string, string) (taskapi.Lease, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fenceFn = fn
}

func (f *execTestTasks) setRenewFn(fn func(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renewFn = fn
}

func (f *execTestTasks) setCompleteFn(fn func(context.Context, taskapi.Lease, taskapi.Completion) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completeFn = fn
}

func (f *execTestTasks) setFailFn(fn func(context.Context, taskapi.Lease, string, string) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failFn = fn
}

func (f *execTestTasks) setSnapshotFn(fn func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshotFn = fn
}

// --- model-step runner fake ---

type execTestModelSteps struct {
	mu   sync.Mutex
	log  *execTestLog
	fn   func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error)
	seen []agentWorkerModelStepInput
}

func (m *execTestModelSteps) ModelStep(ctx context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
	m.mu.Lock()
	m.seen = append(m.seen, in)
	fn := m.fn
	m.mu.Unlock()
	m.log.add("model-step")
	if fn == nil {
		return agentWorkerModelStepOutput{}, errors.New("unexpected model-step backend call")
	}
	return fn(ctx, in)
}

func (m *execTestModelSteps) inputs() []agentWorkerModelStepInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentWorkerModelStepInput, len(m.seen))
	for i, in := range m.seen {
		copied := in
		copied.RequestJSON = append([]byte(nil), in.RequestJSON...)
		out[i] = copied
	}
	return out
}

func (m *execTestModelSteps) setFn(fn func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fn = fn
}

// --- test environment ---

type execTestEnv struct {
	t        *testing.T
	handler  *AgentWorkerExecutionHandler
	mux      *http.ServeMux
	now      time.Time
	log      *execTestLog
	identity *execTestIdentity
	tasks    *execTestTasks
	steps    *execTestModelSteps
}

func newExecTestEnv(t *testing.T) *execTestEnv {
	t.Helper()
	now := execTestNow()
	env := &execTestEnv{
		t: t, now: now, log: &execTestLog{},
		identity: newExecTestIdentity(now),
	}
	env.tasks = &execTestTasks{log: env.log}
	env.steps = &execTestModelSteps{log: env.log}
	handler, err := newAgentWorkerExecutionHandler(agentWorkerExecutionPorts{
		platformToken: execTestServiceToken,
		delegationKey: execTestDelegationKey,
		leaseTTL:      execTestLeaseTTL,
		clockSkew:     execTestClockSkew,
		now:           func() time.Time { return env.now },
		identity:      env.identity,
		tasks:         env.tasks,
		modelSteps:    env.steps,
	})
	if err != nil {
		t.Fatalf("newAgentWorkerExecutionHandler: %v", err)
	}
	mux := http.NewServeMux()
	if err := handler.Register(mux); err != nil {
		t.Fatalf("AgentWorkerExecutionHandler.Register: %v", err)
	}
	env.handler = handler
	env.mux = mux
	return env
}

func (e *execTestEnv) delegation(subject string, expires time.Time) string {
	e.t.Helper()
	token, err := agentgateway.SignDelegation([]byte(execTestDelegationKey), agentgateway.DelegationClaims{
		Sub: subject, Iat: e.now.Unix(), Exp: expires.Unix(),
	})
	if err != nil {
		e.t.Fatalf("sign delegation: %v", err)
	}
	return token
}

// signedHeaders returns a service-token + contract-version header set with a
// valid user delegation for subject.
func (e *execTestEnv) signedHeaders(subject string) map[string]string {
	headers := e.serviceHeaders()
	headers[agentgateway.DelegationHeader] = e.delegation(subject, e.now.Add(time.Hour))
	return headers
}

// serviceHeaders returns only the shared service identity and contract version.
func (e *execTestEnv) serviceHeaders() map[string]string {
	return map[string]string{
		"Authorization":                    "Bearer " + execTestServiceToken,
		agentgateway.ContractVersionHeader: agentgateway.ContractVersion,
	}
}

func (e *execTestEnv) request(method, path string, headers map[string]string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var payload []byte
	switch typed := body.(type) {
	case nil:
	case []byte:
		payload = typed
	case string:
		payload = []byte(typed)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		payload = raw
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *execTestEnv) post(path string, headers map[string]string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.request(http.MethodPost, path, headers, body)
}

func execCloneHeaders(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func execRequireError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string, retryable bool) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("error body is not JSON (status %d): %q: %v", rec.Code, rec.Body.String(), err)
	}
	if len(raw) != 1 {
		t.Fatalf("error envelope keys = %v, want only error: %s", raw, rec.Body.String())
	}
	obj, ok := raw["error"].(map[string]any)
	if !ok || len(obj) != 3 {
		t.Fatalf("error envelope inner shape = %v, want code/message/retryable: %s", raw["error"], rec.Body.String())
	}
	gotCode, _ := obj["code"].(string)
	message, _ := obj["message"].(string)
	gotRetryable, _ := obj["retryable"].(bool)
	if gotCode != code {
		t.Fatalf("error code = %q, want %q; body=%s", gotCode, code, rec.Body.String())
	}
	if message == "" {
		t.Fatalf("error message is empty; body=%s", rec.Body.String())
	}
	if gotRetryable != retryable {
		t.Fatalf("retryable = %v, want %v; body=%s", gotRetryable, retryable, rec.Body.String())
	}
}

func execRequireJSON(t *testing.T, rec *httptest.ResponseRecorder, want any) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var got any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response body is not JSON %q: %v", rec.Body.String(), err)
	}
	rawWant, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal expected response: %v", err)
	}
	var wantValue any
	if err := json.Unmarshal(rawWant, &wantValue); err != nil {
		t.Fatalf("unmarshal expected response: %v", err)
	}
	if !reflect.DeepEqual(got, wantValue) {
		t.Fatalf("response = %s, want %s", rec.Body.String(), rawWant)
	}
}

func execRequireNoCalls(t *testing.T, env *execTestEnv) {
	t.Helper()
	if calls := env.tasks.calls(); len(calls) != 0 {
		t.Fatalf("Task calls = %v, want none", calls)
	}
	if lookups := env.identity.lookups(); len(lookups) != 0 {
		t.Fatalf("Identity TaskPrincipal calls = %v, want none", lookups)
	}
	if auths := env.identity.authorizes(); len(auths) != 0 {
		t.Fatalf("Identity Authorize calls = %v, want none", auths)
	}
	if inputs := env.steps.inputs(); len(inputs) != 0 {
		t.Fatalf("model-step backend calls = %d, want 0", len(inputs))
	}
}

func execRequireTaskCalls(t *testing.T, env *execTestEnv, want ...string) {
	t.Helper()
	if got := env.tasks.calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Task calls = %v, want %v", got, want)
	}
	if env.steps.inputs() != nil && len(env.steps.inputs()) != 0 {
		t.Fatalf("model-step backend calls = %d, want 0", len(env.steps.inputs()))
	}
}

// execRequireTaskOrder asserts Task call order without constraining whether the
// model-step backend ran; model-step tests use it together with explicit
// backend call-count assertions.
func execRequireTaskOrder(t *testing.T, env *execTestEnv, want ...string) {
	t.Helper()
	if got := env.tasks.calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Task calls = %v, want %v", got, want)
	}
}

func execRequireNoModelStepCalls(t *testing.T, env *execTestEnv) {
	t.Helper()
	if inputs := env.steps.inputs(); len(inputs) != 0 {
		t.Fatalf("model-step backend calls = %d, want 0", len(inputs))
	}
}

func execRequireIdentitySuccess(t *testing.T, env *execTestEnv, owner string) {
	t.Helper()
	if got, want := env.identity.lookups(), []string{owner}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Identity TaskPrincipal calls = %v, want %v", got, want)
	}
	auths := env.identity.authorizes()
	if len(auths) != 1 {
		t.Fatalf("Identity Authorize calls = %d, want 1", len(auths))
	}
	wantAuth := identityapi.AccessRequest{Kind: "agent", Capability: "write", Owners: []string{owner}}
	if !reflect.DeepEqual(auths[0], wantAuth) {
		t.Fatalf("Identity Authorize request = %+v, want %+v", auths[0], wantAuth)
	}
	subs := env.identity.authorizePrincipals()
	if len(subs) != 1 || subs[0].UserID != owner {
		t.Fatalf("Identity Authorize subjects = %+v, want owner %q", subs, owner)
	}
}

// --- fake Task data builders ---

func execTestLease(owner string, expires time.Time, epoch int64) taskapi.Lease {
	return taskapi.Lease{
		TaskID: execTestLeaseID, WorkerID: execTestWorkerID, UserID: owner,
		ConsumerKind: "agent", TargetKind: "agent", TargetID: owner,
		Epoch: epoch, ExpiresAt: expires,
	}
}

func execTestExecutionTask(owner string) taskapi.ExecutionTask {
	return taskapi.ExecutionTask{
		TaskID: execTestLeaseID, UserID: owner, OwnerKind: "user",
		Capability: "agent.run", Operation: "run", TaskType: "agent_run",
		ConsumerKind: "agent", TargetKind: "agent", TargetID: owner,
		BusinessRef: execTestRunID, InputJSON: json.RawMessage(`{"run_id":"run_1","options":{"scope":{"type":"home","id":"self"}}}`), Unbilled: true,
		TaskEpoch: execTestFence, BindingEpoch: execTestFence, Status: "running",
	}
}

func execTestClaim(owner string, expires time.Time) taskapi.Claim {
	return taskapi.Claim{Lease: execTestLease(owner, expires, execTestFence), Task: execTestExecutionTask(owner)}
}

func execTestSnapshot(owner, runID string) taskapi.TaskSnapshot {
	return taskapi.TaskSnapshot{
		ID: execTestLeaseID, UserID: owner, Type: "agent_run",
		ConsumerKind: "agent", TargetKind: "agent", TargetID: owner,
		BusinessRef: runID, Input: json.RawMessage(`{"run_id":"run_1","options":{"scope":{"type":"home","id":"self"}}}`),
		Execution: taskapi.Execution{Status: "running", Unbilled: true},
	}
}

func execTestClaimResponse(owner string, expires time.Time, cancelRequested bool) map[string]any {
	return map[string]any{
		"claim": map[string]any{
			"task_id": execTestLeaseID, "lease_id": execTestLeaseID, "fence": execTestFence,
			"run_id": execTestRunID, "owner_user_id": owner,
			"scope":      map[string]any{"type": "home", "id": "self"},
			"expires_at": expires.UTC().Format(time.RFC3339Nano), "cancel_requested": cancelRequested,
		},
		"retry_after_ms": 0,
	}
}

// --- request builders ---

func execSubmitBody() map[string]any {
	return map[string]any{
		"owner_user_id":   execTestOwner,
		"run_id":          execTestRunID,
		"scope":           map[string]any{"type": "home", "id": "self"},
		"idempotency_key": "agent.run:" + execTestRunID,
	}
}

func execClaimBody() map[string]any {
	return map[string]any{"worker_id": execTestWorkerID, "slots_free": 1}
}

func execRenewBody() map[string]any {
	return map[string]any{
		"worker_id": execTestWorkerID, "run_id": execTestRunID,
		"scope":    map[string]any{"type": "home", "id": "self"},
		"lease_id": execTestLeaseID, "fence": execTestFence,
	}
}

func execReleaseBody(status, reason string) map[string]any {
	return map[string]any{
		"worker_id": execTestWorkerID, "run_id": execTestRunID,
		"scope":    map[string]any{"type": "home", "id": "self"},
		"lease_id": execTestLeaseID, "fence": execTestFence,
		"status": status, "reason": reason,
	}
}

func execModelStepBody() map[string]any {
	return map[string]any{
		"owner_user_id": execTestOwner, "run_id": execTestRunID,
		"step_id": "ms_1", "step_index": int64(0), "model_id": "model-a",
		"max_output_tokens": int64(128),
		"control": map[string]any{
			"worker_id": execTestWorkerID, "lease_id": execTestLeaseID, "fence": execTestFence,
		},
		"request": map[string]any{
			"messages": []any{map[string]any{"role": "user", "content": "hello"}},
			"system":   "sys",
			"tools":    []any{"t1"},
		},
	}
}

const execModelStepBodyPrefix = `{"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","lease_id":"task-1","fence":7},"request":`

func execModelStepRawBody(requestJSON string) string {
	return execModelStepBodyPrefix + requestJSON + "}"
}

func TestAgentWorkerExecutionAuth(t *testing.T) {
	type endpoint struct {
		name    string
		path    string
		body    func() any
		headers func(*execTestEnv) map[string]string
	}
	endpoints := []endpoint{
		{
			name: "control_submit", path: agentWorkerExecutionPathSubmit,
			body:    func() any { return execSubmitBody() },
			headers: func(e *execTestEnv) map[string]string { return e.signedHeaders(execTestOwner) },
		},
		{
			name: "control_claim", path: agentWorkerExecutionPathClaim,
			body:    func() any { return execClaimBody() },
			headers: func(e *execTestEnv) map[string]string { return e.serviceHeaders() },
		},
		{
			name: "control_renew", path: agentWorkerExecutionPathRenew,
			body:    func() any { return execRenewBody() },
			headers: func(e *execTestEnv) map[string]string { return e.serviceHeaders() },
		},
		{
			name: "control_release", path: agentWorkerExecutionPathRelease,
			body:    func() any { return execReleaseBody("succeeded", "done") },
			headers: func(e *execTestEnv) map[string]string { return e.serviceHeaders() },
		},
		{
			name: "model_step", path: agentWorkerExecutionPathModelStep,
			body:    func() any { return execModelStepBody() },
			headers: func(e *execTestEnv) map[string]string { return e.signedHeaders(execTestOwner) },
		},
	}

	for _, ep := range endpoints {
		ep := ep
		t.Run(ep.name+"/service_token_required", func(t *testing.T) {
			cases := []struct {
				name   string
				mutate func(map[string]string)
			}{
				{"missing", func(h map[string]string) { delete(h, "Authorization") }},
				{"wrong_bearer", func(h map[string]string) { h["Authorization"] = "Bearer wrong-service-token" }},
				{"wrong_scheme", func(h map[string]string) { h["Authorization"] = "Basic " + execTestServiceToken }},
				{"empty_bearer", func(h map[string]string) { h["Authorization"] = "Bearer " }},
			}
			for _, tc := range cases {
				tc := tc
				t.Run(tc.name, func(t *testing.T) {
					env := newExecTestEnv(t)
					headers := ep.headers(env)
					tc.mutate(headers)
					rec := env.post(ep.path, headers, ep.body())
					execRequireError(t, rec, http.StatusUnauthorized, "unauthorized", false)
					execRequireNoCalls(t, env)
				})
			}
		})

		t.Run(ep.name+"/contract_version_required", func(t *testing.T) {
			cases := []struct {
				name   string
				mutate func(map[string]string)
			}{
				{"missing", func(h map[string]string) { delete(h, agentgateway.ContractVersionHeader) }},
				{"version_2", func(h map[string]string) { h[agentgateway.ContractVersionHeader] = "2" }},
				{"version_1_0", func(h map[string]string) { h[agentgateway.ContractVersionHeader] = "1.0" }},
				{"empty", func(h map[string]string) { h[agentgateway.ContractVersionHeader] = "" }},
			}
			for _, tc := range cases {
				tc := tc
				t.Run(tc.name, func(t *testing.T) {
					env := newExecTestEnv(t)
					headers := ep.headers(env)
					tc.mutate(headers)
					rec := env.post(ep.path, headers, ep.body())
					execRequireError(t, rec, http.StatusUpgradeRequired, "contract_version_unsupported", false)
					execRequireNoCalls(t, env)
				})
			}
		})
	}

	t.Run("delegation_required_routes", func(t *testing.T) {
		required := []endpoint{endpoints[0], endpoints[len(endpoints)-1]}
		for _, ep := range required {
			ep := ep
			t.Run(ep.name, func(t *testing.T) {
				valid := func(env *execTestEnv) map[string]string {
					return execCloneHeaders(env.signedHeaders(execTestOwner))
				}
				badTokens := []struct {
					name  string
					apply func(*testing.T, *execTestEnv, map[string]string)
				}{
					{"missing", func(_ *testing.T, _ *execTestEnv, h map[string]string) {
						delete(h, agentgateway.DelegationHeader)
					}},
					{"whitespace", func(_ *testing.T, _ *execTestEnv, h map[string]string) {
						h[agentgateway.DelegationHeader] = "   "
					}},
					{"expired", func(_ *testing.T, env *execTestEnv, h map[string]string) {
						h[agentgateway.DelegationHeader] = env.delegation(execTestOwner, env.now.Add(-time.Minute))
					}},
					{"wrong_key", func(t *testing.T, env *execTestEnv, h map[string]string) {
						token, err := agentgateway.SignDelegation([]byte("a-different-delegation-key"), agentgateway.DelegationClaims{
							Sub: execTestOwner, Iat: env.now.Unix(), Exp: env.now.Add(time.Hour).Unix(),
						})
						if err != nil {
							t.Fatalf("sign wrong-key delegation: %v", err)
						}
						h[agentgateway.DelegationHeader] = token
					}},
					{"tampered_payload", func(t *testing.T, env *execTestEnv, h map[string]string) {
						token := env.delegation(execTestOwner, env.now.Add(time.Hour))
						parts := strings.Split(token, ".")
						if len(parts) != 3 {
							t.Fatalf("signed delegation has %d parts, want 3", len(parts))
						}
						payload := parts[1]
						if payload == "" {
							t.Fatal("signed delegation has an empty payload")
						}
						last := byte('A')
						if payload[0] == 'A' {
							last = 'B'
						}
						parts[1] = string(last) + payload[1:]
						h[agentgateway.DelegationHeader] = strings.Join(parts, ".")
					}},
					{"approval_token_as_delegation", func(t *testing.T, env *execTestEnv, h map[string]string) {
						token, err := agentgateway.SignApproval([]byte(execTestDelegationKey), agentgateway.ApprovalClaims{
							ApprovalID: "approval-1", OwnerUserID: execTestOwner, RunID: execTestRunID,
							OperationID: "op-1", Target: agentgateway.ApprovalTarget{Type: "asset", ID: "asset-1"},
							DefinitionID: "platform.agent", DefinitionVersion: 1, ToolName: "critique.review.cancel",
							ToolVersion: 1, CallDigest: "digest", Iat: env.now.Unix(), Exp: env.now.Add(time.Hour).Unix(),
						})
						if err != nil {
							t.Fatalf("sign approval: %v", err)
						}
						h[agentgateway.DelegationHeader] = token
					}},
					{"wrong_audience", func(t *testing.T, env *execTestEnv, h map[string]string) {
						token, err := agentgateway.SignToken(agentgateway.DelegationTokenType, agentgateway.DelegationClaims{
							V: 1, Aud: "agent-platform", Sub: execTestOwner, Scope: "agent",
							Iat: env.now.Unix(), Exp: env.now.Add(time.Hour).Unix(),
						}, []byte(execTestDelegationKey))
						if err != nil {
							t.Fatalf("sign wrong-audience delegation: %v", err)
						}
						h[agentgateway.DelegationHeader] = token
					}},
					{"wrong_scope", func(t *testing.T, env *execTestEnv, h map[string]string) {
						token, err := agentgateway.SignToken(agentgateway.DelegationTokenType, agentgateway.DelegationClaims{
							V: 1, Aud: agentgateway.DelegationAudience, Sub: execTestOwner, Scope: "admin",
							Iat: env.now.Unix(), Exp: env.now.Add(time.Hour).Unix(),
						}, []byte(execTestDelegationKey))
						if err != nil {
							t.Fatalf("sign wrong-scope delegation: %v", err)
						}
						h[agentgateway.DelegationHeader] = token
					}},
				}
				for _, tc := range badTokens {
					tc := tc
					t.Run(tc.name, func(t *testing.T) {
						env := newExecTestEnv(t)
						headers := valid(env)
						tc.apply(t, env, headers)
						rec := env.post(ep.path, headers, ep.body())
						execRequireError(t, rec, http.StatusUnauthorized, "unauthorized", false)
						execRequireNoCalls(t, env)
					})
				}
				t.Run("wrong_owner", func(t *testing.T) {
					env := newExecTestEnv(t)
					headers := env.signedHeaders(execTestOtherOwner)
					rec := env.post(ep.path, headers, ep.body())
					execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
					execRequireNoCalls(t, env)
				})
			})
		}
	})

	t.Run("optional_delegation_is_still_verified", func(t *testing.T) {
		optional := []endpoint{endpoints[1], endpoints[2], endpoints[3]}
		for _, ep := range optional {
			ep := ep
			t.Run(ep.name, func(t *testing.T) {
				for _, token := range []string{"not-a-token", "a.b.c"} {
					token := token
					t.Run(strings.ReplaceAll(token, ".", "_"), func(t *testing.T) {
						env := newExecTestEnv(t)
						headers := ep.headers(env)
						headers[agentgateway.DelegationHeader] = token
						rec := env.post(ep.path, headers, ep.body())
						execRequireError(t, rec, http.StatusUnauthorized, "unauthorized", false)
						execRequireNoCalls(t, env)
					})
				}
				t.Run("expired", func(t *testing.T) {
					env := newExecTestEnv(t)
					headers := ep.headers(env)
					headers[agentgateway.DelegationHeader] = env.delegation(execTestOwner, env.now.Add(-time.Minute))
					rec := env.post(ep.path, headers, ep.body())
					execRequireError(t, rec, http.StatusUnauthorized, "unauthorized", false)
					execRequireNoCalls(t, env)
				})
			})
		}
	})
}

func TestAgentWorkerExecutionRoutes(t *testing.T) {
	env := newExecTestEnv(t)
	for _, path := range []string{
		agentWorkerExecutionPathSubmit,
		agentWorkerExecutionPathClaim,
		agentWorkerExecutionPathRenew,
		agentWorkerExecutionPathRelease,
		agentWorkerExecutionPathModelStep,
	} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			rec := env.request(method, path, env.serviceHeaders(), nil)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s status = %d, want 405; body=%s", method, path, rec.Code, rec.Body.String())
			}
		}
	}
	for _, path := range []string{
		agentgateway.PlatformBasePath + "/unknown",
		agentWorkerExecutionPathSubmit + "/extra",
		agentWorkerExecutionPathClaim + "s",
		agentgateway.PlatformBasePath + "/control",
		"/agent/control/claim",
	} {
		rec := env.post(path, env.signedHeaders(execTestOwner), map[string]any{})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST %s status = %d, want 404; body=%s", path, rec.Code, rec.Body.String())
		}
	}
	execRequireNoCalls(t, env)

	// The handler's own ServeHTTP entry classifies method and path errors in
	// the platform JSON envelope as well.
	req := httptest.NewRequest(http.MethodGet, agentWorkerExecutionPathSubmit, nil)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	execRequireError(t, rec, http.StatusMethodNotAllowed, "invalid", false)

	req = httptest.NewRequest(http.MethodPost, agentgateway.PlatformBasePath+"/unknown", nil)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	execRequireError(t, rec, http.StatusNotFound, "not_found", false)
	execRequireNoCalls(t, env)
}

func TestAgentWorkerExecutionHandlerConstruction(t *testing.T) {
	if _, err := newAgentWorkerExecutionHandler(agentWorkerExecutionPorts{}); err == nil {
		t.Fatal("newAgentWorkerExecutionHandler accepted empty ports")
	}
	now := execTestNow()
	identity := newExecTestIdentity(now)
	tasks := &execTestTasks{}
	steps := &execTestModelSteps{}
	base := agentWorkerExecutionPorts{
		platformToken: execTestServiceToken, delegationKey: execTestDelegationKey,
		leaseTTL: execTestLeaseTTL, clockSkew: execTestClockSkew,
		identity: identity, tasks: tasks, modelSteps: steps,
	}
	cases := []struct {
		name   string
		mutate func(*agentWorkerExecutionPorts)
	}{
		{"missing_platform_token", func(p *agentWorkerExecutionPorts) { p.platformToken = "" }},
		{"whitespace_platform_token", func(p *agentWorkerExecutionPorts) { p.platformToken = "  " }},
		{"missing_delegation_key", func(p *agentWorkerExecutionPorts) { p.delegationKey = "" }},
		{"missing_identity", func(p *agentWorkerExecutionPorts) { p.identity = nil }},
		{"missing_tasks", func(p *agentWorkerExecutionPorts) { p.tasks = nil }},
		{"missing_model_steps", func(p *agentWorkerExecutionPorts) { p.modelSteps = nil }},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ports := base
			tc.mutate(&ports)
			if _, err := newAgentWorkerExecutionHandler(ports); err == nil {
				t.Fatalf("newAgentWorkerExecutionHandler accepted %s", tc.name)
			}
		})
	}
	handler, err := newAgentWorkerExecutionHandler(base)
	if err != nil {
		t.Fatalf("newAgentWorkerExecutionHandler(valid): %v", err)
	}
	if err := handler.Register(nil); err == nil {
		t.Fatal("Register(nil) returned nil error")
	}
	var nilHandler *AgentWorkerExecutionHandler
	if err := nilHandler.Register(http.NewServeMux()); err == nil {
		t.Fatal("nil handler Register returned nil error")
	}
	if _, err := NewAgentWorkerExecutionHandler(AgentWorkerExecutionDeps{}); err == nil {
		t.Fatal("NewAgentWorkerExecutionHandler accepted nil Workbench")
	}
}

func TestAgentWorkerExecutionConfigFromEnv(t *testing.T) {
	base := map[string]string{
		agentWorkerExecutionEnvPlatformToken: execTestServiceToken,
		agentWorkerExecutionEnvDelegationKey: execTestDelegationKey,
	}
	lookup := func(overrides map[string]string) func(string) string {
		return func(key string) string {
			if value, ok := overrides[key]; ok {
				return value
			}
			return base[key]
		}
	}
	cfg, err := AgentWorkerExecutionConfigFromEnv(lookup(nil))
	if err != nil {
		t.Fatalf("AgentWorkerExecutionConfigFromEnv(defaults): %v", err)
	}
	if cfg.PlatformToken != execTestServiceToken || cfg.DelegationKey != execTestDelegationKey ||
		cfg.ControlLeaseTTL != 120*time.Second || cfg.ClockSkew != 5*time.Second {
		t.Fatalf("default config = %+v, want token/key with 120s TTL and 5s skew", cfg)
	}
	cfg, err = AgentWorkerExecutionConfigFromEnv(lookup(map[string]string{
		agentWorkerExecutionEnvLeaseTTL: "45", agentWorkerExecutionEnvClockSkew: "1500",
	}))
	if err != nil || cfg.ControlLeaseTTL != 45*time.Second || cfg.ClockSkew != 1500*time.Millisecond {
		t.Fatalf("overridden config = %+v, err=%v", cfg, err)
	}
	// An explicit zero is a valid value and must not be replaced by the
	// unset-env default of 5s.
	cfg, err = AgentWorkerExecutionConfigFromEnv(lookup(map[string]string{
		agentWorkerExecutionEnvClockSkew: "0",
	}))
	if err != nil || cfg.ClockSkew != 0 {
		t.Fatalf("explicit zero clock skew config = %+v, err=%v, want 0", cfg, err)
	}
	if cfg, err := AgentWorkerExecutionConfigFromEnv(nil); err == nil || cfg.PlatformToken != "" || cfg.DelegationKey != "" {
		t.Fatalf("nil lookup config = %+v, err=%v, want error", cfg, err)
	}
	cases := []struct {
		name      string
		overrides map[string]string
	}{
		{"missing_platform_token", map[string]string{agentWorkerExecutionEnvPlatformToken: "  "}},
		{"missing_delegation_key", map[string]string{agentWorkerExecutionEnvDelegationKey: ""}},
		{"non_numeric_ttl", map[string]string{agentWorkerExecutionEnvLeaseTTL: "soon"}},
		{"zero_ttl", map[string]string{agentWorkerExecutionEnvLeaseTTL: "0"}},
		{"negative_ttl", map[string]string{agentWorkerExecutionEnvLeaseTTL: "-3"}},
		{"non_numeric_skew", map[string]string{agentWorkerExecutionEnvClockSkew: "fast"}},
		{"negative_skew", map[string]string{agentWorkerExecutionEnvClockSkew: "-1"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if _, err := AgentWorkerExecutionConfigFromEnv(lookup(tc.overrides)); err == nil {
				t.Fatalf("AgentWorkerExecutionConfigFromEnv accepted %s", tc.name)
			} else if strings.Contains(err.Error(), execTestServiceToken) || strings.Contains(err.Error(), execTestDelegationKey) {
				t.Fatalf("config error leaks a secret value: %v", err)
			}
		})
	}
}

func TestAgentWorkerExecutionSubmit(t *testing.T) {
	t.Run("success_builds_exact_control_lease_submission", func(t *testing.T) {
		env := newExecTestEnv(t)
		env.tasks.setSubmitFn(func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
			return taskapi.Handle{TaskID: "task-1", Status: "queued"}, nil
		})
		rec := env.post(agentWorkerExecutionPathSubmit, env.signedHeaders(execTestOwner), execSubmitBody())
		execRequireJSON(t, rec, map[string]any{
			"task_id": "task-1", "run_id": execTestRunID, "owner_user_id": execTestOwner,
			"scope": map[string]any{"type": "home", "id": "self"},
		})

		submits := env.tasks.submits()
		if len(submits) != 1 {
			t.Fatalf("SubmitControlLease calls = %d, want 1", len(submits))
		}
		wantPrincipal := execTestTaskPrincipal(execTestOwner, env.now)
		if !reflect.DeepEqual(submits[0].principal, wantPrincipal) {
			t.Fatalf("submission principal = %+v, want %+v", submits[0].principal, wantPrincipal)
		}
		wantSubmission := taskapi.Submission{
			Target:         taskapi.Target{Kind: "agent", ID: execTestOwner},
			ConsumerKind:   "agent",
			BusinessRef:    execTestRunID,
			IdempotencyKey: "agent.run:" + execTestRunID,
			OperationID:    "run",
			Intent:         taskapi.Intent{Capability: "agent.run", Operation: "run", Options: map[string]any{"scope": map[string]any{"type": "home", "id": "self"}}},
		}
		if !reflect.DeepEqual(submits[0].submission, wantSubmission) {
			t.Fatalf("submission = %+v, want %+v", submits[0].submission, wantSubmission)
		}
		execRequireIdentitySuccess(t, env, execTestOwner)
		execRequireTaskCalls(t, env, "submit")
	})

	t.Run("validation", func(t *testing.T) {
		tooLarge := `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"agent.run:run_1","pad":"` +
			strings.Repeat("x", 70<<10) + `"}`
		cases := []struct {
			name       string
			body       any
			wantStatus int
			wantCode   string
		}{
			{"missing_owner", `{"run_id":"run_1","idempotency_key":"agent.run:run_1"}`, 400, "invalid"},
			{"empty_owner", `{"owner_user_id":"","run_id":"run_1","idempotency_key":"agent.run:run_1"}`, 400, "invalid"},
			{"whitespace_owner", `{"owner_user_id":" alice ","run_id":"run_1","idempotency_key":"agent.run:run_1"}`, 400, "invalid"},
			{"missing_run", `{"owner_user_id":"alice","idempotency_key":"agent.run:"}`, 400, "invalid"},
			{"empty_run", `{"owner_user_id":"alice","run_id":"","idempotency_key":"agent.run:"}`, 400, "invalid"},
			{"whitespace_run", `{"owner_user_id":"alice","run_id":"run_1 ","idempotency_key":"agent.run:run_1 "}`, 400, "invalid"},
			{"missing_idempotency_key", `{"owner_user_id":"alice","run_id":"run_1"}`, 400, "invalid"},
			{"wrong_idempotency_prefix", `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"image.run:run_1"}`, 400, "invalid"},
			{"idempotency_for_other_run", `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"agent.run:run_2"}`, 400, "invalid"},
			{"bare_idempotency_key", `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"run_1"}`, 400, "invalid"},
			{"unknown_field", `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"agent.run:run_1","extra":1}`, 400, "invalid"},
			{"non_string_owner", `{"owner_user_id":7,"run_id":"run_1","idempotency_key":"agent.run:run_1"}`, 400, "invalid"},
			{"malformed_json", `{"owner_user_id":`, 400, "invalid"},
			{"missing_body", nil, 400, "invalid"},
			{"empty_body", "", 400, "invalid"},
			{"null_body", "null", 400, "invalid"},
			{"array_body", "[]", 400, "invalid"},
			{"trailing_json", `{"owner_user_id":"alice","run_id":"run_1","idempotency_key":"agent.run:run_1"} {}`, 400, "invalid"},
			{"too_large", tooLarge, 413, "invalid"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				env.tasks.setSubmitFn(func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
					t.Fatal("Task.SubmitControlLease called for invalid request")
					return taskapi.Handle{}, nil
				})
				rec := env.post(agentWorkerExecutionPathSubmit, env.signedHeaders(execTestOwner), tc.body)
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, false)
				execRequireNoCalls(t, env)
			})
		}
	})

	t.Run("owner_state_denials", func(t *testing.T) {
		cases := []struct {
			name       string
			setup      func(*execTestEnv)
			wantStatus int
			wantCode   string
			wantRetry  bool
			wantLookup int
			wantAuth   int
		}{
			{
				name:       "inactive_owner",
				setup:      func(e *execTestEnv) { e.identity.setStatus(execTestOwner, "suspended") },
				wantStatus: 403, wantCode: "owner_inactive", wantLookup: 1,
			},
			{
				name: "empty_principal_user_id",
				setup: func(e *execTestEnv) {
					e.identity.setPrincipal(execTestOwner, identityapi.Principal{Status: "active"})
				},
				wantStatus: 403, wantCode: "owner_inactive", wantLookup: 1,
			},
			{
				name: "principal_user_id_mismatch",
				setup: func(e *execTestEnv) {
					e.identity.setPrincipal(execTestOwner, execTestActivePrincipal(execTestOtherOwner, e.now))
				},
				wantStatus: 403, wantCode: "owner_inactive", wantLookup: 1,
			},
			{
				name:       "lookup_unauthenticated",
				setup:      func(e *execTestEnv) { e.identity.setLookupError(execTestOwner, identityapi.ErrUnauthenticated) },
				wantStatus: 403, wantCode: "owner_inactive", wantLookup: 1,
			},
			{
				name: "lookup_denied",
				setup: func(e *execTestEnv) {
					e.identity.setLookupError(execTestOwner, fmt.Errorf("identity: %w", identityapi.ErrDenied))
				},
				wantStatus: 403, wantCode: "owner_inactive", wantLookup: 1,
			},
			{
				name: "lookup_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setLookupError(execTestOwner, fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true, wantLookup: 1,
			},
			{
				name:       "authorize_denied",
				setup:      func(e *execTestEnv) { e.identity.setAuthorizeError(identityapi.ErrDenied) },
				wantStatus: 403, wantCode: "forbidden", wantLookup: 1, wantAuth: 1,
			},
			{
				name: "authorize_wrapped_denied",
				setup: func(e *execTestEnv) {
					e.identity.setAuthorizeError(fmt.Errorf("identity: %w", identityapi.ErrDenied))
				},
				wantStatus: 403, wantCode: "forbidden", wantLookup: 1, wantAuth: 1,
			},
			{
				name: "authorize_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setAuthorizeError(fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true, wantLookup: 1, wantAuth: 1,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				env.tasks.setSubmitFn(func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
					t.Fatal("Task.SubmitControlLease called after owner/target denial")
					return taskapi.Handle{}, nil
				})
				tc.setup(env)
				rec := env.post(agentWorkerExecutionPathSubmit, env.signedHeaders(execTestOwner), execSubmitBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if got := len(env.identity.lookups()); got != tc.wantLookup {
					t.Fatalf("Identity TaskPrincipal calls = %d, want %d", got, tc.wantLookup)
				}
				if got := len(env.identity.authorizes()); got != tc.wantAuth {
					t.Fatalf("Identity Authorize calls = %d, want %d", got, tc.wantAuth)
				}
				if len(env.tasks.submits()) != 0 {
					t.Fatal("Task.SubmitControlLease was called after denial")
				}
				if len(env.steps.inputs()) != 0 {
					t.Fatal("model-step backend was called during submit")
				}
			})
		}
	})

	t.Run("task_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{
				name: "fingerprint_mismatch", err: fmt.Errorf("task: %w", taskapi.ErrFingerprintMismatch),
				wantStatus: 409, wantCode: "idempotency_conflict",
			},
			{
				name: "conflict", err: fmt.Errorf("task: %w", taskapi.ErrConflict),
				wantStatus: 409, wantCode: "idempotency_conflict",
			},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "charge_limit", err: taskapi.ErrChargeLimitExceeded, wantStatus: 400, wantCode: "invalid"},
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 503, wantCode: "unavailable", wantRetry: true},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				env.tasks.setSubmitFn(func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
					return taskapi.Handle{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathSubmit, env.signedHeaders(execTestOwner), execSubmitBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if len(env.tasks.submits()) != 1 {
					t.Fatalf("SubmitControlLease calls = %d, want 1", len(env.tasks.submits()))
				}
				execRequireIdentitySuccess(t, env, execTestOwner)
				if len(env.steps.inputs()) != 0 {
					t.Fatal("model-step backend was called during submit")
				}
			})
		}
	})

	t.Run("empty_task_id_from_task_is_internal_error", func(t *testing.T) {
		env := newExecTestEnv(t)
		env.tasks.setSubmitFn(func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
			return taskapi.Handle{TaskID: "   "}, nil
		})
		rec := env.post(agentWorkerExecutionPathSubmit, env.signedHeaders(execTestOwner), execSubmitBody())
		execRequireError(t, rec, http.StatusInternalServerError, "internal", false)
		if len(env.tasks.submits()) != 1 {
			t.Fatalf("SubmitControlLease calls = %d, want 1", len(env.tasks.submits()))
		}
	})
}

func TestAgentWorkerExecutionClaim(t *testing.T) {
	t.Run("success_returns_fenced_claim", func(t *testing.T) {
		cases := []struct {
			name            string
			cancelRequested bool
			expires         time.Time
		}{
			{"plain", false, execTestNow().Add(execTestLeaseTTL)},
			{"cancel_requested_with_nanosecond_expiry", true, execTestNow().Add(95*time.Second + 123456789*time.Nanosecond)},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				claim := execTestClaim(execTestOwner, tc.expires)
				claim.Lease.CancelRequested = tc.cancelRequested
				env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
					return claim, nil
				})
				rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), execClaimBody())
				execRequireJSON(t, rec, execTestClaimResponse(execTestOwner, tc.expires, tc.cancelRequested))

				claims := env.tasks.claims()
				if len(claims) != 1 {
					t.Fatalf("ClaimScoped calls = %d, want 1", len(claims))
				}
				want := execTestClaimCall{
					consumerKind: "agent", capability: "agent.run", taskType: "agent_run",
					workerID: execTestWorkerID, lease: execTestLeaseTTL,
				}
				if !reflect.DeepEqual(claims[0], want) {
					t.Fatalf("ClaimScoped args = %+v, want %+v", claims[0], want)
				}
				execRequireIdentitySuccess(t, env, execTestOwner)
				execRequireTaskCalls(t, env, "claim")
				if len(env.steps.inputs()) != 0 {
					t.Fatal("model-step backend was called during claim")
				}
			})
		}
	})

	t.Run("matching_delegation_allowed", func(t *testing.T) {
		env := newExecTestEnv(t)
		claim := execTestClaim(execTestOwner, env.now.Add(execTestLeaseTTL))
		env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
			return claim, nil
		})
		rec := env.post(agentWorkerExecutionPathClaim, env.signedHeaders(execTestOwner), execClaimBody())
		execRequireJSON(t, rec, execTestClaimResponse(execTestOwner, env.now.Add(execTestLeaseTTL), false))
		if len(env.tasks.claims()) != 1 {
			t.Fatalf("ClaimScoped calls = %d, want 1", len(env.tasks.claims()))
		}
		execRequireIdentitySuccess(t, env, execTestOwner)
		execRequireTaskCalls(t, env, "claim")
	})

	t.Run("no_task_returns_null_claim_and_retry", func(t *testing.T) {
		env := newExecTestEnv(t)
		env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
			return taskapi.Claim{}, taskapi.ErrNoTask
		})
		rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), execClaimBody())
		execRequireJSON(t, rec, map[string]any{"claim": nil, "retry_after_ms": 1000})
		execRequireTaskCalls(t, env, "claim")
		if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
			t.Fatal("Identity was called when Task had no claimable task")
		}
	})

	t.Run("slots_free_is_a_claim_admission_gate", func(t *testing.T) {
		t.Run("zero_free_slots_returns_retry_without_claiming", func(t *testing.T) {
			env := newExecTestEnv(t)
			env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
				t.Fatal("Task.ClaimScoped must not be called when slots_free is zero")
				return taskapi.Claim{}, nil
			})
			body := execClaimBody()
			body["slots_free"] = 0
			rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), body)
			execRequireJSON(t, rec, map[string]any{"claim": nil, "retry_after_ms": 1000})
			execRequireNoCalls(t, env)
		})

		t.Run("positive_free_slots_claims", func(t *testing.T) {
			env := newExecTestEnv(t)
			claim := execTestClaim(execTestOwner, env.now.Add(execTestLeaseTTL))
			env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
				return claim, nil
			})
			body := execClaimBody()
			body["slots_free"] = 4
			rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), body)
			execRequireJSON(t, rec, execTestClaimResponse(execTestOwner, env.now.Add(execTestLeaseTTL), false))
			if claims := env.tasks.claims(); len(claims) != 1 {
				t.Fatalf("ClaimScoped calls = %d, want 1", len(claims))
			}
			execRequireIdentitySuccess(t, env, execTestOwner)
			execRequireTaskCalls(t, env, "claim")
		})
	})

	t.Run("delegation_for_other_owner_rejected_before_lease_returned", func(t *testing.T) {
		env := newExecTestEnv(t)
		claim := execTestClaim(execTestOwner, env.now.Add(execTestLeaseTTL))
		env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
			return claim, nil
		})
		rec := env.post(agentWorkerExecutionPathClaim, env.signedHeaders(execTestOtherOwner), execClaimBody())
		execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
		if len(env.tasks.claims()) != 1 {
			t.Fatalf("ClaimScoped calls = %d, want 1", len(env.tasks.claims()))
		}
		execRequireTaskCalls(t, env, "claim")
		if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
			t.Fatal("Identity was called after delegation/owner mismatch")
		}
	})

	t.Run("owner_state_denials_do_not_return_lease", func(t *testing.T) {
		cases := []struct {
			name       string
			setup      func(*execTestEnv)
			wantStatus int
			wantCode   string
			wantRetry  bool
			wantAuth   int
		}{
			{
				name:       "inactive_owner",
				setup:      func(e *execTestEnv) { e.identity.setStatus(execTestOwner, "suspended") },
				wantStatus: 403, wantCode: "owner_inactive",
			},
			{
				name: "lookup_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setLookupError(execTestOwner, fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true,
			},
			{
				name:       "authorize_denied",
				setup:      func(e *execTestEnv) { e.identity.setAuthorizeError(identityapi.ErrDenied) },
				wantStatus: 403, wantCode: "forbidden", wantAuth: 1,
			},
			{
				name: "authorize_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setAuthorizeError(fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true, wantAuth: 1,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				claim := execTestClaim(execTestOwner, env.now.Add(execTestLeaseTTL))
				env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
					return claim, nil
				})
				tc.setup(env)
				rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), execClaimBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if len(env.tasks.claims()) != 1 {
					t.Fatalf("ClaimScoped calls = %d, want 1", len(env.tasks.claims()))
				}
				execRequireTaskCalls(t, env, "claim")
				if got := len(env.identity.lookups()); got != 1 {
					t.Fatalf("Identity TaskPrincipal calls = %d, want 1", got)
				}
				if got := len(env.identity.authorizes()); got != tc.wantAuth {
					t.Fatalf("Identity Authorize calls = %d, want %d", got, tc.wantAuth)
				}
			})
		}
	})

	t.Run("claim_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: fmt.Errorf("task: %w", taskapi.ErrInvalid), wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
					return taskapi.Claim{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), execClaimBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskCalls(t, env, "claim")
				if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
					t.Fatal("Identity was called after ClaimScoped failed")
				}
			})
		}
	})

	t.Run("invalid_claimed_task_is_not_handed_out", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Claim)
		}{
			{"wrong_capability", func(c *taskapi.Claim) { c.Task.Capability = "image.generate" }},
			{"empty_capability", func(c *taskapi.Claim) { c.Task.Capability = "" }},
			{"wrong_task_type", func(c *taskapi.Claim) { c.Task.TaskType = "canvas_text" }},
			{"empty_business_ref", func(c *taskapi.Claim) { c.Task.BusinessRef = "" }},
			{"task_not_unbilled", func(c *taskapi.Claim) { c.Task.Unbilled = false }},
			{"task_billing_order_set", func(c *taskapi.Claim) { c.Task.BillingOrderID = "order-1" }},
			{"task_authorized_credits", func(c *taskapi.Claim) { c.Task.AuthorizedMicrocredits = 1 }},
			{"wrong_owner_kind", func(c *taskapi.Claim) { c.Task.OwnerKind = "org" }},
			{"empty_task_user", func(c *taskapi.Claim) { c.Task.UserID = "" }},
			{"task_target_id_mismatch", func(c *taskapi.Claim) { c.Task.TargetID = execTestOtherOwner }},
			{"task_target_kind_mismatch", func(c *taskapi.Claim) { c.Task.TargetKind = "org" }},
			{"task_consumer_mismatch", func(c *taskapi.Claim) { c.Task.ConsumerKind = "canvas" }},
			{"task_id_empty", func(c *taskapi.Claim) { c.Task.TaskID = "" }},
			{"lease_task_id_mismatch", func(c *taskapi.Claim) { c.Lease.TaskID = "task-2" }},
			{"lease_task_id_empty", func(c *taskapi.Claim) { c.Lease.TaskID = "" }},
			{"task_epoch_zero", func(c *taskapi.Claim) { c.Task.TaskEpoch = 0 }},
			{"task_epoch_mismatch", func(c *taskapi.Claim) { c.Task.TaskEpoch = 8 }},
			{"lease_epoch_mismatch", func(c *taskapi.Claim) { c.Lease.Epoch = 8 }},
			{"lease_epoch_zero", func(c *taskapi.Claim) { c.Lease.Epoch = 0 }},
			{"lease_worker_mismatch", func(c *taskapi.Claim) { c.Lease.WorkerID = "worker-2" }},
			{"lease_user_mismatch", func(c *taskapi.Claim) { c.Lease.UserID = execTestOtherOwner }},
			{"lease_consumer_mismatch", func(c *taskapi.Claim) { c.Lease.ConsumerKind = "canvas" }},
			{"lease_target_kind_mismatch", func(c *taskapi.Claim) { c.Lease.TargetKind = "org" }},
			{"lease_target_id_mismatch", func(c *taskapi.Claim) { c.Lease.TargetID = execTestOtherOwner }},
			{"lease_billing_order_set", func(c *taskapi.Claim) { c.Lease.BillingOrderID = "order-1" }},
			{"lease_authorized_credits", func(c *taskapi.Claim) { c.Lease.AuthorizedMicrocredits = 1 }},
			{"lease_expiry_zero", func(c *taskapi.Claim) { c.Lease.ExpiresAt = time.Time{} }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				claim := execTestClaim(execTestOwner, env.now.Add(execTestLeaseTTL))
				tc.mutate(&claim)
				env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
					return claim, nil
				})
				rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), execClaimBody())
				execRequireError(t, rec, http.StatusInternalServerError, "internal", false)
				execRequireTaskCalls(t, env, "claim")
				if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
					t.Fatal("Identity was called for an invalid claimed task")
				}
			})
		}
	})

	t.Run("validation", func(t *testing.T) {
		tooLarge := `{"worker_id":"worker-1","slots_free":1,"pad":"` + strings.Repeat("x", 70<<10) + `"}`
		cases := []struct {
			name       string
			body       any
			wantStatus int
			wantCode   string
		}{
			{"missing_worker_id", `{"slots_free":1}`, 400, "invalid"},
			{"empty_worker_id", `{"worker_id":"","slots_free":1}`, 400, "invalid"},
			{"whitespace_worker_id", `{"worker_id":" worker-1","slots_free":1}`, 400, "invalid"},
			{"negative_slots", `{"worker_id":"worker-1","slots_free":-1}`, 400, "invalid"},
			{"string_slots", `{"worker_id":"worker-1","slots_free":"1"}`, 400, "invalid"},
			{"fractional_slots", `{"worker_id":"worker-1","slots_free":1.5}`, 400, "invalid"},
			{"unknown_field", `{"worker_id":"worker-1","slots_free":1,"extra":true}`, 400, "invalid"},
			{"malformed_json", `{"worker_id":`, 400, "invalid"},
			{"missing_body", nil, 400, "invalid"},
			{"empty_body", "", 400, "invalid"},
			{"trailing_json", `{"worker_id":"worker-1","slots_free":1} {}`, 400, "invalid"},
			{"too_large", tooLarge, 413, "invalid"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				env.tasks.setClaimFn(func(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
					t.Fatal("Task.ClaimScoped called for invalid request")
					return taskapi.Claim{}, nil
				})
				rec := env.post(agentWorkerExecutionPathClaim, env.serviceHeaders(), tc.body)
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, false)
				execRequireNoCalls(t, env)
			})
		}
	})
}

func TestAgentWorkerExecutionRenew(t *testing.T) {
	primeRenew := func(t *testing.T, env *execTestEnv, cancel bool) (taskapi.Lease, taskapi.Lease) {
		t.Helper()
		fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
		renewed := fenced
		renewed.ExpiresAt = env.now.Add(5*time.Minute + 987654321*time.Nanosecond)
		renewed.CancelRequested = cancel
		snapshot := execTestSnapshot(execTestOwner, execTestRunID)
		env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
		env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
			return snapshot, nil
		})
		env.tasks.setRenewFn(func(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
			return renewed, nil
		})
		return fenced, renewed
	}

	t.Run("success_returns_extended_claim", func(t *testing.T) {
		for _, cancel := range []bool{false, true} {
			cancel := cancel
			t.Run(fmt.Sprintf("cancel_requested_%v", cancel), func(t *testing.T) {
				env := newExecTestEnv(t)
				_, renewed := primeRenew(t, env, cancel)
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireJSON(t, rec, map[string]any{
					"task_id": execTestLeaseID, "lease_id": execTestLeaseID, "fence": execTestFence,
					"run_id": execTestRunID, "owner_user_id": execTestOwner,
					"scope":            map[string]any{"type": "home", "id": "self"},
					"expires_at":       renewed.ExpiresAt.UTC().Format(time.RFC3339Nano),
					"cancel_requested": cancel,
				})
				renews := env.tasks.renews()
				if len(renews) != 1 {
					t.Fatalf("RenewClaimed calls = %d, want 1", len(renews))
				}
				wantLease := taskapi.Lease{TaskID: execTestLeaseID, WorkerID: execTestWorkerID, Epoch: execTestFence}
				if !reflect.DeepEqual(renews[0].lease, wantLease) || renews[0].extend != execTestLeaseTTL {
					t.Fatalf("RenewClaimed args = {%+v, %v}, want {%+v, %v}", renews[0].lease, renews[0].extend, wantLease, execTestLeaseTTL)
				}
				fences := env.tasks.fences()
				if len(fences) != 1 || fences[0].taskID != execTestLeaseID || fences[0].workerID != execTestWorkerID {
					t.Fatalf("FenceClaimed calls = %+v, want task-1/worker-1", fences)
				}
				snapshots := env.tasks.snapshots()
				wantSnapshotCall := execTestSnapshotCall{principal: execTestTaskPrincipal(execTestOwner, env.now), taskID: execTestLeaseID}
				if len(snapshots) != 1 || !reflect.DeepEqual(snapshots[0], wantSnapshotCall) {
					t.Fatalf("Snapshot calls = %+v, want %+v", snapshots, wantSnapshotCall)
				}
				execRequireIdentitySuccess(t, env, execTestOwner)
				execRequireTaskCalls(t, env, "fence", "snapshot", "renew")
				if len(env.steps.inputs()) != 0 {
					t.Fatal("model-step backend was called during renew")
				}
			})
		}
	})

	t.Run("matching_delegation_allowed", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeRenew(t, env, false)
		rec := env.post(agentWorkerExecutionPathRenew, env.signedHeaders(execTestOwner), execRenewBody())
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if len(env.tasks.renews()) != 1 {
			t.Fatalf("RenewClaimed calls = %d, want 1", len(env.tasks.renews()))
		}
		execRequireIdentitySuccess(t, env, execTestOwner)
	})

	t.Run("delegation_for_other_owner_denied_without_renewal", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeRenew(t, env, false)
		rec := env.post(agentWorkerExecutionPathRenew, env.signedHeaders(execTestOtherOwner), execRenewBody())
		execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
		if len(env.tasks.renews()) != 0 || len(env.tasks.snapshots()) != 0 {
			t.Fatal("Snapshot/RenewClaimed was called after delegation/owner mismatch")
		}
		if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
			t.Fatal("Identity was called after delegation/owner mismatch")
		}
		execRequireTaskCalls(t, env, "fence")
	})

	t.Run("owner_state_denials_do_not_renew", func(t *testing.T) {
		cases := []struct {
			name       string
			setup      func(*execTestEnv)
			wantStatus int
			wantCode   string
			wantRetry  bool
			wantAuth   int
		}{
			{
				name:       "inactive_owner",
				setup:      func(e *execTestEnv) { e.identity.setStatus(execTestOwner, "suspended") },
				wantStatus: 403, wantCode: "owner_inactive",
			},
			{
				name: "lookup_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setLookupError(execTestOwner, fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true,
			},
			{
				name:       "authorize_denied",
				setup:      func(e *execTestEnv) { e.identity.setAuthorizeError(identityapi.ErrDenied) },
				wantStatus: 403, wantCode: "forbidden", wantAuth: 1,
			},
			{
				name: "authorize_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setAuthorizeError(fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true, wantAuth: 1,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				tc.setup(env)
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if len(env.tasks.snapshots()) != 0 || len(env.tasks.renews()) != 0 {
					t.Fatal("Snapshot/RenewClaimed was called after owner/target denial")
				}
				execRequireTaskCalls(t, env, "fence")
				if got := len(env.identity.lookups()); got != 1 {
					t.Fatalf("Identity TaskPrincipal calls = %d, want 1", got)
				}
				if got := len(env.identity.authorizes()); got != tc.wantAuth {
					t.Fatalf("Identity Authorize calls = %d, want %d", got, tc.wantAuth)
				}
			})
		}
	})

	t.Run("fence_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "lease_lost", err: taskapi.ErrLeaseLost, wantStatus: 409, wantCode: "lease_lost"},
			{name: "wrapped_lease_invalid", err: fmt.Errorf("task: %w", taskapi.ErrLeaseInvalid), wantStatus: 409, wantCode: "lease_lost"},
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 409, wantCode: "lease_lost"},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) {
					return taskapi.Lease{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskCalls(t, env, "fence")
				if len(env.identity.lookups()) != 0 || len(env.tasks.snapshots()) != 0 || len(env.tasks.renews()) != 0 {
					t.Fatal("Identity/Snapshot/RenewClaimed was called after FenceClaimed failed")
				}
			})
		}
	})

	t.Run("fence_mismatch_is_lease_lost", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"task_id", func(l *taskapi.Lease) { l.TaskID = "task-2" }},
			{"worker_id", func(l *taskapi.Lease) { l.WorkerID = "worker-2" }},
			{"epoch", func(l *taskapi.Lease) { l.Epoch = 8 }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
				execRequireTaskCalls(t, env, "fence")
				if len(env.identity.lookups()) != 0 || len(env.tasks.snapshots()) != 0 || len(env.tasks.renews()) != 0 {
					t.Fatal("Identity/Snapshot/RenewClaimed was called after fence mismatch")
				}
			})
		}
	})

	t.Run("invalid_fenced_lease_binding_denied", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"consumer_kind", func(l *taskapi.Lease) { l.ConsumerKind = "canvas" }},
			{"target_kind", func(l *taskapi.Lease) { l.TargetKind = "canvas" }},
			{"target_id", func(l *taskapi.Lease) { l.TargetID = execTestOtherOwner }},
			{"billing_order", func(l *taskapi.Lease) { l.BillingOrderID = "order-1" }},
			{"authorized_credits", func(l *taskapi.Lease) { l.AuthorizedMicrocredits = 5 }},
			{"zero_expiry", func(l *taskapi.Lease) { l.ExpiresAt = time.Time{} }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				execRequireTaskCalls(t, env, "fence")
				if len(env.identity.lookups()) != 0 || len(env.tasks.snapshots()) != 0 || len(env.tasks.renews()) != 0 {
					t.Fatal("Identity/Snapshot/RenewClaimed was called for invalid fenced lease")
				}
			})
		}
	})

	t.Run("snapshot_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 409, wantCode: "lease_lost"},
			{name: "wrapped_not_found", err: fmt.Errorf("task: %w", taskapi.ErrNotFound), wantStatus: 409, wantCode: "lease_lost"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return taskapi.TaskSnapshot{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskCalls(t, env, "fence", "snapshot")
				if len(env.tasks.renews()) != 0 {
					t.Fatal("RenewClaimed was called after Snapshot failed")
				}
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("invalid_snapshot_binding_denied_without_renewal", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.TaskSnapshot)
		}{
			{"owner", func(s *taskapi.TaskSnapshot) { s.UserID = execTestOtherOwner }},
			{"business_ref", func(s *taskapi.TaskSnapshot) { s.BusinessRef = "run_other" }},
			{"type", func(s *taskapi.TaskSnapshot) { s.Type = "agent_model_step" }},
			{"consumer_kind", func(s *taskapi.TaskSnapshot) { s.ConsumerKind = "canvas" }},
			{"target_kind", func(s *taskapi.TaskSnapshot) { s.TargetKind = "canvas" }},
			{"target_id", func(s *taskapi.TaskSnapshot) { s.TargetID = execTestOtherOwner }},
			{"unbilled", func(s *taskapi.TaskSnapshot) { s.Execution.Unbilled = false }},
			{"billing_order", func(s *taskapi.TaskSnapshot) { s.Billing.OrderID = "order-1" }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				snapshot := execTestSnapshot(execTestOwner, execTestRunID)
				tc.mutate(&snapshot)
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return snapshot, nil
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				if len(env.tasks.renews()) != 0 {
					t.Fatal("RenewClaimed was called for invalid snapshot binding")
				}
				execRequireTaskCalls(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("non_running_snapshot_is_lease_lost", func(t *testing.T) {
		for _, status := range []string{"queued", "succeeded", "failed", "canceled", ""} {
			status := status
			t.Run("status_"+status, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				snapshot := execTestSnapshot(execTestOwner, execTestRunID)
				snapshot.Execution.Status = status
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return snapshot, nil
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
				if len(env.tasks.renews()) != 0 {
					t.Fatal("RenewClaimed was called for non-running task")
				}
				execRequireTaskCalls(t, env, "fence", "snapshot")
			})
		}
	})

	t.Run("renew_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "lease_lost", err: taskapi.ErrLeaseLost, wantStatus: 409, wantCode: "lease_lost"},
			{name: "lease_invalid", err: fmt.Errorf("task: %w", taskapi.ErrLeaseInvalid), wantStatus: 409, wantCode: "lease_lost"},
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 409, wantCode: "lease_lost"},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				env.tasks.setRenewFn(func(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
					return taskapi.Lease{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if len(env.tasks.renews()) != 1 {
					t.Fatalf("RenewClaimed calls = %d, want 1", len(env.tasks.renews()))
				}
				execRequireTaskCalls(t, env, "fence", "snapshot", "renew")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("invalid_renewed_lease_is_lease_lost", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"task_id", func(l *taskapi.Lease) { l.TaskID = "task-2" }},
			{"worker_id", func(l *taskapi.Lease) { l.WorkerID = "worker-2" }},
			{"epoch", func(l *taskapi.Lease) { l.Epoch = 8 }},
			{"user_id", func(l *taskapi.Lease) { l.UserID = execTestOtherOwner }},
			{"consumer_kind", func(l *taskapi.Lease) { l.ConsumerKind = "canvas" }},
			{"target_kind", func(l *taskapi.Lease) { l.TargetKind = "canvas" }},
			{"target_id", func(l *taskapi.Lease) { l.TargetID = execTestOtherOwner }},
			{"billing_order", func(l *taskapi.Lease) { l.BillingOrderID = "order-1" }},
			{"authorized_credits", func(l *taskapi.Lease) { l.AuthorizedMicrocredits = 1 }},
			{"zero_expiry", func(l *taskapi.Lease) { l.ExpiresAt = time.Time{} }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				_, renewed := primeRenew(t, env, false)
				tc.mutate(&renewed)
				env.tasks.setRenewFn(func(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
					return renewed, nil
				})
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), execRenewBody())
				execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
				if len(env.tasks.renews()) != 1 {
					t.Fatalf("RenewClaimed calls = %d, want 1", len(env.tasks.renews()))
				}
				execRequireTaskCalls(t, env, "fence", "snapshot", "renew")
			})
		}
	})

	t.Run("request_scope_must_match_frozen_task_input", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeRenew(t, env, false)
		body := execRenewBody()
		body["scope"] = map[string]any{"type": "asset", "id": "asset-1"}
		rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), body)
		execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
		if len(env.tasks.renews()) != 0 {
			t.Fatal("renewed a lease with a caller-supplied scope that differs from the frozen task scope")
		}
	})

	t.Run("validation", func(t *testing.T) {
		tooLarge := `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"pad":"` +
			strings.Repeat("x", 70<<10) + `"}`
		cases := []struct {
			name       string
			body       any
			wantStatus int
			wantCode   string
		}{
			{"missing_worker_id", `{"run_id":"run_1","lease_id":"task-1","fence":7}`, 400, "invalid"},
			{"empty_worker_id", `{"worker_id":"","run_id":"run_1","lease_id":"task-1","fence":7}`, 400, "invalid"},
			{"whitespace_worker_id", `{"worker_id":" worker-1","run_id":"run_1","lease_id":"task-1","fence":7}`, 400, "invalid"},
			{"missing_run_id", `{"worker_id":"worker-1","lease_id":"task-1","fence":7}`, 400, "invalid"},
			{"whitespace_run_id", `{"worker_id":"worker-1","run_id":"run_1 ","lease_id":"task-1","fence":7}`, 400, "invalid"},
			{"missing_lease_id", `{"worker_id":"worker-1","run_id":"run_1","fence":7}`, 400, "invalid"},
			{"whitespace_lease_id", `{"worker_id":"worker-1","run_id":"run_1","lease_id":" task-1","fence":7}`, 400, "invalid"},
			{"zero_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":0}`, 400, "invalid"},
			{"negative_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":-1}`, 400, "invalid"},
			{"string_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":"7"}`, 400, "invalid"},
			{"unknown_field", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"owner_user_id":"alice"}`, 400, "invalid"},
			{"malformed_json", `{"worker_id":`, 400, "invalid"},
			{"missing_body", nil, 400, "invalid"},
			{"empty_body", "", 400, "invalid"},
			{"trailing_json", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7} {}`, 400, "invalid"},
			{"too_large", tooLarge, 413, "invalid"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRenew(t, env, false)
				rec := env.post(agentWorkerExecutionPathRenew, env.serviceHeaders(), tc.body)
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, false)
				execRequireNoCalls(t, env)
			})
		}
	})
}

func TestAgentWorkerExecutionRelease(t *testing.T) {
	primeRelease := func(t *testing.T, env *execTestEnv) (taskapi.Lease, taskapi.TaskSnapshot) {
		t.Helper()
		fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
		snapshot := execTestSnapshot(execTestOwner, execTestRunID)
		env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
		env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
			return snapshot, nil
		})
		return fenced, snapshot
	}

	t.Run("success_succeeded_completes_without_billing_or_live_owner_check", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeRelease(t, env)
		env.identity.setStatus(execTestOwner, "suspended")
		env.tasks.setCompleteFn(func(context.Context, taskapi.Lease, taskapi.Completion) error { return nil })
		rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
		execRequireJSON(t, rec, map[string]any{"converged": true, "already": false})

		completes := env.tasks.completes()
		if len(completes) != 1 {
			t.Fatalf("CompleteClaimed calls = %d, want 1", len(completes))
		}
		wantLease := taskapi.Lease{TaskID: execTestLeaseID, WorkerID: execTestWorkerID, Epoch: execTestFence}
		if !reflect.DeepEqual(completes[0].lease, wantLease) {
			t.Fatalf("CompleteClaimed lease = %+v, want %+v", completes[0].lease, wantLease)
		}
		wantCompletion := taskapi.Completion{Status: "succeeded"}
		if !reflect.DeepEqual(completes[0].completion, wantCompletion) {
			t.Fatalf("CompleteClaimed completion = %+v, want %+v", completes[0].completion, wantCompletion)
		}
		if len(env.tasks.fails()) != 0 {
			t.Fatal("FailClaimed called for succeeded release")
		}
		snapshots := env.tasks.snapshots()
		wantSnapshotCall := execTestSnapshotCall{
			principal: taskapi.Principal{UserID: execTestOwner, OwnerKind: "user"}, taskID: execTestLeaseID,
		}
		if len(snapshots) != 1 || !reflect.DeepEqual(snapshots[0], wantSnapshotCall) {
			t.Fatalf("Snapshot calls = %+v, want %+v", snapshots, wantSnapshotCall)
		}
		execRequireTaskCalls(t, env, "fence", "snapshot", "complete")
		if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
			t.Fatal("release must not consult live Identity owner/target state")
		}
	})

	t.Run("failed_and_canceled_use_FailClaimed", func(t *testing.T) {
		cases := []struct {
			name       string
			status     string
			reason     string
			wantReason string
		}{
			{"failed_with_trimmed_reason", "failed", "  upstream boom  ", "upstream boom"},
			{"failed_empty_reason_defaults_to_status", "failed", "", "failed"},
			{"canceled_empty_reason_defaults_to_status", "canceled", "", "canceled"},
			{"canceled_with_reason", "canceled", " user cancel ", "user cancel"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				env.tasks.setFailFn(func(context.Context, taskapi.Lease, string, string) error { return nil })
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody(tc.status, tc.reason))
				execRequireJSON(t, rec, map[string]any{"converged": true, "already": false})
				fails := env.tasks.fails()
				if len(fails) != 1 {
					t.Fatalf("FailClaimed calls = %d, want 1", len(fails))
				}
				wantLease := taskapi.Lease{TaskID: execTestLeaseID, WorkerID: execTestWorkerID, Epoch: execTestFence}
				if !reflect.DeepEqual(fails[0].lease, wantLease) {
					t.Fatalf("FailClaimed lease = %+v, want %+v", fails[0].lease, wantLease)
				}
				if fails[0].status != tc.status || fails[0].reason != tc.wantReason {
					t.Fatalf("FailClaimed args = (%q, %q), want (%q, %q)", fails[0].status, fails[0].reason, tc.status, tc.wantReason)
				}
				if len(env.tasks.completes()) != 0 {
					t.Fatal("CompleteClaimed called for failed/canceled release")
				}
				execRequireTaskCalls(t, env, "fence", "snapshot", "fail")
				if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
					t.Fatal("release must not consult live Identity owner/target state")
				}
			})
		}
	})

	t.Run("converged_fence_errors_return_already", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
		}{
			{"lease_lost", taskapi.ErrLeaseLost},
			{"wrapped_lease_invalid", fmt.Errorf("task: %w", taskapi.ErrLeaseInvalid)},
			{"conflict", taskapi.ErrConflict},
			{"wrapped_not_found", fmt.Errorf("task: %w", taskapi.ErrNotFound)},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) {
					return taskapi.Lease{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				execRequireJSON(t, rec, map[string]any{"converged": true, "already": true})
				execRequireTaskCalls(t, env, "fence")
				if len(env.tasks.snapshots()) != 0 || len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
					t.Fatal("Task was written after converged FenceClaimed error")
				}
				if len(env.identity.lookups()) != 0 || len(env.identity.authorizes()) != 0 {
					t.Fatal("release must not consult live Identity owner/target state")
				}
			})
		}
	})

	t.Run("non_converged_fence_errors", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) {
					return taskapi.Lease{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskCalls(t, env, "fence")
				if len(env.tasks.snapshots()) != 0 || len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
					t.Fatal("Task was written after FenceClaimed error")
				}
			})
		}
	})

	t.Run("stale_fence_is_already_and_never_terminates_newer_epoch", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"task_id", func(l *taskapi.Lease) { l.TaskID = "task-2" }},
			{"worker_id", func(l *taskapi.Lease) { l.WorkerID = "worker-2" }},
			{"epoch", func(l *taskapi.Lease) { l.Epoch = 8 }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				execRequireJSON(t, rec, map[string]any{"converged": true, "already": true})
				execRequireTaskCalls(t, env, "fence")
				if len(env.tasks.snapshots()) != 0 || len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
					t.Fatal("stale fence must not read snapshot or terminate a task")
				}
			})
		}
	})

	t.Run("invalid_fenced_lease_binding_denied", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"consumer_kind", func(l *taskapi.Lease) { l.ConsumerKind = "canvas" }},
			{"target_kind", func(l *taskapi.Lease) { l.TargetKind = "canvas" }},
			{"target_id", func(l *taskapi.Lease) { l.TargetID = execTestOtherOwner }},
			{"billing_order", func(l *taskapi.Lease) { l.BillingOrderID = "order-1" }},
			{"authorized_credits", func(l *taskapi.Lease) { l.AuthorizedMicrocredits = 1 }},
			{"zero_expiry", func(l *taskapi.Lease) { l.ExpiresAt = time.Time{} }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				execRequireTaskCalls(t, env, "fence")
				if len(env.tasks.snapshots()) != 0 || len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
					t.Fatal("Task was read or written for invalid fenced lease")
				}
			})
		}
	})

	t.Run("snapshot_error_is_retryable_unavailable", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeRelease(t, env)
		env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
			return taskapi.TaskSnapshot{}, errors.New("database offline")
		})
		rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
		execRequireError(t, rec, http.StatusServiceUnavailable, "unavailable", true)
		execRequireTaskCalls(t, env, "fence", "snapshot")
		if len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
			t.Fatal("Task was terminated after Snapshot failed")
		}
	})

	t.Run("invalid_snapshot_binding_denied_without_terminal_write", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.TaskSnapshot)
		}{
			{"owner", func(s *taskapi.TaskSnapshot) { s.UserID = execTestOtherOwner }},
			{"business_ref", func(s *taskapi.TaskSnapshot) { s.BusinessRef = "run_other" }},
			{"type", func(s *taskapi.TaskSnapshot) { s.Type = "agent_model_step" }},
			{"consumer_kind", func(s *taskapi.TaskSnapshot) { s.ConsumerKind = "canvas" }},
			{"target_kind", func(s *taskapi.TaskSnapshot) { s.TargetKind = "canvas" }},
			{"target_id", func(s *taskapi.TaskSnapshot) { s.TargetID = execTestOtherOwner }},
			{"unbilled", func(s *taskapi.TaskSnapshot) { s.Execution.Unbilled = false }},
			{"billing_order", func(s *taskapi.TaskSnapshot) { s.Billing.OrderID = "order-1" }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				snapshot := execTestSnapshot(execTestOwner, execTestRunID)
				tc.mutate(&snapshot)
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return snapshot, nil
				})
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				execRequireTaskCalls(t, env, "fence", "snapshot")
				if len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
					t.Fatal("Task was terminated for invalid snapshot binding")
				}
			})
		}
	})

	t.Run("complete_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
			converged  bool
		}{
			{name: "lease_lost", err: taskapi.ErrLeaseLost, wantStatus: 200, converged: true},
			{name: "wrapped_lease_invalid", err: fmt.Errorf("task: %w", taskapi.ErrLeaseInvalid), wantStatus: 200, converged: true},
			{name: "conflict", err: taskapi.ErrConflict, wantStatus: 200, converged: true},
			{name: "wrapped_not_found", err: fmt.Errorf("task: %w", taskapi.ErrNotFound), wantStatus: 200, converged: true},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				env.tasks.setCompleteFn(func(context.Context, taskapi.Lease, taskapi.Completion) error {
					return tc.err
				})
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("succeeded", "done"))
				if tc.converged {
					execRequireJSON(t, rec, map[string]any{"converged": true, "already": true})
				} else {
					execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				}
				if len(env.tasks.completes()) != 1 {
					t.Fatalf("CompleteClaimed calls = %d, want 1", len(env.tasks.completes()))
				}
				if len(env.tasks.fails()) != 0 {
					t.Fatal("FailClaimed called for failed CompleteClaimed")
				}
				execRequireTaskCalls(t, env, "fence", "snapshot", "complete")
			})
		}
	})

	t.Run("fail_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
			converged  bool
		}{
			{name: "lease_lost", err: taskapi.ErrLeaseLost, wantStatus: 200, converged: true},
			{name: "conflict", err: taskapi.ErrConflict, wantStatus: 200, converged: true},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeRelease(t, env)
				env.tasks.setFailFn(func(context.Context, taskapi.Lease, string, string) error {
					return tc.err
				})
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), execReleaseBody("failed", "boom"))
				if tc.converged {
					execRequireJSON(t, rec, map[string]any{"converged": true, "already": true})
				} else {
					execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				}
				if len(env.tasks.fails()) != 1 {
					t.Fatalf("FailClaimed calls = %d, want 1", len(env.tasks.fails()))
				}
				if len(env.tasks.completes()) != 0 {
					t.Fatal("CompleteClaimed called for failed FailClaimed")
				}
				execRequireTaskCalls(t, env, "fence", "snapshot", "fail")
			})
		}
	})

	t.Run("validation", func(t *testing.T) {
		tooLarge := `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded","pad":"` +
			strings.Repeat("x", 70<<10) + `"}`
		cases := []struct {
			name       string
			body       any
			wantStatus int
			wantCode   string
		}{
			{"missing_worker_id", `{"run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"empty_worker_id", `{"worker_id":"","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"whitespace_worker_id", `{"worker_id":" worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"missing_run_id", `{"worker_id":"worker-1","lease_id":"task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"whitespace_run_id", `{"worker_id":"worker-1","run_id":"run_1 ","lease_id":"task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"missing_lease_id", `{"worker_id":"worker-1","run_id":"run_1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"whitespace_lease_id", `{"worker_id":"worker-1","run_id":"run_1","lease_id":" task-1","fence":7,"status":"succeeded"}`, 400, "invalid"},
			{"zero_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":0,"status":"succeeded"}`, 400, "invalid"},
			{"negative_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":-1,"status":"succeeded"}`, 400, "invalid"},
			{"string_fence", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":"7","status":"succeeded"}`, 400, "invalid"},
			{"missing_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"reason":"x"}`, 400, "invalid"},
			{"empty_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":""}`, 400, "invalid"},
			{"completed_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"completed"}`, 400, "invalid"},
			{"uppercase_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"SUCCEEDED"}`, 400, "invalid"},
			{"running_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"running"}`, 400, "invalid"},
			{"leading_space_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":" succeeded"}`, 400, "invalid"},
			{"trailing_space_status", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded "}`, 400, "invalid"},
			{"unknown_field", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded","owner_user_id":"alice"}`, 400, "invalid"},
			{"malformed_json", `{"worker_id":`, 400, "invalid"},
			{"missing_body", nil, 400, "invalid"},
			{"empty_body", "", 400, "invalid"},
			{"trailing_json", `{"worker_id":"worker-1","run_id":"run_1","lease_id":"task-1","fence":7,"status":"succeeded"} {}`, 400, "invalid"},
			{"too_large", tooLarge, 413, "invalid"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				rec := env.post(agentWorkerExecutionPathRelease, env.serviceHeaders(), tc.body)
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, false)
				execRequireNoCalls(t, env)
			})
		}
	})
}

func TestAgentWorkerExecutionModelStep(t *testing.T) {
	primeModelStep := func(t *testing.T, env *execTestEnv) (taskapi.Lease, taskapi.TaskSnapshot) {
		t.Helper()
		fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
		snapshot := execTestSnapshot(execTestOwner, execTestRunID)
		env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
		env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
			return snapshot, nil
		})
		return fenced, snapshot
	}

	t.Run("success_checks_fence_and_snapshot_before_backend", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeModelStep(t, env)
		env.steps.setFn(func(_ context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
			return agentWorkerModelStepOutput{
				StepID: "ms_1", Text: "hello back",
				ToolCalls: []map[string]any{{
					"call_id": "call_1", "name": "tool.name", "args": map[string]any{"value": "x"},
				}},
				Usage: agentWorkerModelUsage{
					InputTokens: 12, OutputTokens: 5, CachedTokens: int64Ptr(2), CacheWriteTokens: int64Ptr(1),
				},
				StopReason: "tool_use", CostMicrocredits: 17,
			}, nil
		})
		rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
		execRequireJSON(t, rec, map[string]any{
			"step_id": "ms_1", "status": "completed",
			"message": map[string]any{
				"text": "hello back",
				"tool_calls": []any{map[string]any{
					"call_id": "call_1", "name": "tool.name", "args": map[string]any{"value": "x"},
				}},
			},
			"usage": map[string]any{
				"input_tokens": 12, "output_tokens": 5, "cached_tokens": 2, "cache_write_tokens": 1,
			},
			"stop_reason": "tool_use", "cost_microcredits": 17,
		})

		canonical := `{"max_output_tokens":128,"messages":[{"content":"hello","role":"user"}],"system":"sys","tools":["t1"]}`
		wantInput := agentWorkerModelStepInput{
			WorkerID: execTestWorkerID, OwnerUserID: execTestOwner, RunID: execTestRunID,
			StepID: "ms_1", StepIndex: 0, ModelID: "model-a", MaxOutputTokens: 128,
			RequestJSON: []byte(canonical),
		}
		inputs := env.steps.inputs()
		if len(inputs) != 1 {
			t.Fatalf("model-step backend calls = %d, want 1", len(inputs))
		}
		if !reflect.DeepEqual(inputs[0], wantInput) {
			t.Fatalf("model-step input = %+v, want %+v", inputs[0], wantInput)
		}
		execRequireTaskOrder(t, env, "fence", "snapshot")
		if got, want := env.log.snapshot(), []string{"fence", "snapshot", "model-step"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("call order = %v, want %v", got, want)
		}
		execRequireIdentitySuccess(t, env, execTestOwner)
		if len(env.tasks.renews()) != 0 || len(env.tasks.completes()) != 0 || len(env.tasks.fails()) != 0 {
			t.Fatal("model-step handler must not renew or terminate the control task")
		}
	})

	t.Run("usage_cache_field_presence_survives_response_json", func(t *testing.T) {
		cases := []struct {
			name      string
			usage     agentWorkerModelUsage
			wantUsage map[string]any
		}{
			{"both_missing_is_omitted", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5},
				map[string]any{"input_tokens": 12, "output_tokens": 5}},
			{"explicit_zero_cached_tokens", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5, CachedTokens: int64Ptr(0)},
				map[string]any{"input_tokens": 12, "output_tokens": 5, "cached_tokens": 0}},
			{"explicit_zero_cache_write_tokens", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5, CacheWriteTokens: int64Ptr(0)},
				map[string]any{"input_tokens": 12, "output_tokens": 5, "cache_write_tokens": 0}},
			{"both_explicit_zero", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5, CachedTokens: int64Ptr(0), CacheWriteTokens: int64Ptr(0)},
				map[string]any{"input_tokens": 12, "output_tokens": 5, "cached_tokens": 0, "cache_write_tokens": 0}},
			{"positive_cache_tokens", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5, CachedTokens: int64Ptr(4), CacheWriteTokens: int64Ptr(3)},
				map[string]any{"input_tokens": 12, "output_tokens": 5, "cached_tokens": 4, "cache_write_tokens": 3}},
			{"positive_cached_missing_cache_write", agentWorkerModelUsage{InputTokens: 12, OutputTokens: 5, CachedTokens: int64Ptr(4)},
				map[string]any{"input_tokens": 12, "output_tokens": 5, "cached_tokens": 4}},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.steps.setFn(func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
					return agentWorkerModelStepOutput{StepID: "ms_1", Text: "ok", Usage: tc.usage}, nil
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireJSON(t, rec, map[string]any{
					"step_id": "ms_1", "status": "completed",
					"message":           map[string]any{"text": "ok", "tool_calls": []any{}},
					"usage":             tc.wantUsage,
					"stop_reason":       "stop",
					"cost_microcredits": 0,
				})
				if len(env.steps.inputs()) != 1 {
					t.Fatalf("model-step backend calls = %d, want 1", len(env.steps.inputs()))
				}
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("canonical_request_sorts_keys_preserves_explicit_limit_and_forwards_step_index", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeModelStep(t, env)
		env.steps.setFn(func(_ context.Context, in agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
			return agentWorkerModelStepOutput{StepID: "ms_1", Text: "ok"}, nil
		})
		body := execModelStepBody()
		body["step_index"] = int64(3)
		body["request"] = map[string]any{
			"messages":          []any{map[string]any{"role": "user", "content": "hi"}},
			"max_output_tokens": int64(64),
			"alpha":             map[string]any{"z": 1, "a": 2},
		}
		rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), body)
		execRequireJSON(t, rec, map[string]any{
			"step_id": "ms_1", "status": "completed",
			"message":           map[string]any{"text": "ok", "tool_calls": []any{}},
			"usage":             map[string]any{"input_tokens": 0, "output_tokens": 0},
			"stop_reason":       "stop",
			"cost_microcredits": 0,
		})
		canonical := `{"alpha":{"a":2,"z":1},"max_output_tokens":64,"messages":[{"content":"hi","role":"user"}]}`
		wantInput := agentWorkerModelStepInput{
			WorkerID: execTestWorkerID, OwnerUserID: execTestOwner, RunID: execTestRunID,
			StepID: "ms_1", StepIndex: 3, ModelID: "model-a", MaxOutputTokens: 128,
			RequestJSON: []byte(canonical),
		}
		inputs := env.steps.inputs()
		if len(inputs) != 1 || !reflect.DeepEqual(inputs[0], wantInput) {
			t.Fatalf("model-step input = %+v, want %+v", inputs, wantInput)
		}
		execRequireTaskOrder(t, env, "fence", "snapshot")
		if got, want := env.log.snapshot(), []string{"fence", "snapshot", "model-step"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("call order = %v, want %v", got, want)
		}
		execRequireIdentitySuccess(t, env, execTestOwner)
	})

	t.Run("response_stop_reason_rules", func(t *testing.T) {
		cases := []struct {
			name          string
			stopReason    string
			toolCalls     []map[string]any
			wantStop      string
			wantToolCalls []any
		}{
			{"empty_becomes_stop", "", nil, "stop", []any{}},
			{"length_preserved", "length", nil, "length", []any{}},
			{"tool_use_without_calls_preserved", "tool_use", nil, "tool_use", []any{}},
			{"stop_with_calls_becomes_tool_use", "stop", []map[string]any{{"call_id": "c1", "name": "n"}}, "tool_use",
				[]any{map[string]any{"call_id": "c1", "name": "n"}}},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.steps.setFn(func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
					return agentWorkerModelStepOutput{
						StepID: "ms_1", Text: "text", ToolCalls: tc.toolCalls, StopReason: tc.stopReason,
					}, nil
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireJSON(t, rec, map[string]any{
					"step_id": "ms_1", "status": "completed",
					"message":           map[string]any{"text": "text", "tool_calls": tc.wantToolCalls},
					"usage":             map[string]any{"input_tokens": 0, "output_tokens": 0},
					"stop_reason":       tc.wantStop,
					"cost_microcredits": 0,
				})
				if len(env.steps.inputs()) != 1 {
					t.Fatalf("model-step backend calls = %d, want 1", len(env.steps.inputs()))
				}
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("invalid_backend_output_is_internal_error", func(t *testing.T) {
		cases := []struct {
			name   string
			output agentWorkerModelStepOutput
		}{
			{"step_id_mismatch", agentWorkerModelStepOutput{StepID: "ms_other", Text: "x"}},
			{"unsupported_stop_reason", agentWorkerModelStepOutput{StepID: "ms_1", Text: "x", StopReason: "weird"}},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.steps.setFn(func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
					return tc.output, nil
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, http.StatusInternalServerError, "internal", false)
				if len(env.steps.inputs()) != 1 {
					t.Fatalf("model-step backend calls = %d, want 1", len(env.steps.inputs()))
				}
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("canonical_request_validation", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
		}{
			{"null_request", `null`},
			{"empty_object", `{}`},
			{"array_request", `[]`},
			{"string_request", `"hello"`},
			{"number_request", `42`},
			{"bool_request", `true`},
			{"messages_missing", `{"system":"sys"}`},
			{"messages_empty", `{"messages":[]}`},
			{"messages_not_array", `{"messages":"hi"}`},
			{"message_not_object", `{"messages":["hi"]}`},
			{"message_role_missing", `{"messages":[{"content":"hi"}]}`},
			{"message_role_empty", `{"messages":[{"role":"","content":"hi"}]}`},
			{"message_role_whitespace", `{"messages":[{"role":"  ","content":"hi"}]}`},
			{"message_content_missing", `{"messages":[{"role":"user"}]}`},
			{"message_content_empty", `{"messages":[{"role":"user","content":""}]}`},
			{"message_content_whitespace", `{"messages":[{"role":"user","content":"  "}]}`},
			{"message_content_non_string", `{"messages":[{"role":"user","content":7}]}`},
			{"system_non_string", `{"messages":[{"role":"user","content":"hi"}],"system":7}`},
			{"tools_non_array", `{"messages":[{"role":"user","content":"hi"}],"tools":"t1"}`},
			{"tools_non_string_element", `{"messages":[{"role":"user","content":"hi"}],"tools":[1]}`},
			{"max_tokens_zero", `{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":0}`},
			{"max_tokens_negative", `{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":-1}`},
			{"max_tokens_over_body_limit", `{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":129}`},
			{"max_tokens_string", `{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":"64"}`},
			{"max_tokens_fractional", `{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":64.5}`},
			{"malformed_request_json", `{"messages":`},
			{"trailing_request_json", `{"messages":[{"role":"user","content":"hi"}]} {}`},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepRawBody(tc.raw))
				execRequireError(t, rec, http.StatusBadRequest, "invalid", false)
				execRequireNoCalls(t, env)
			})
		}
	})

	t.Run("body_validation", func(t *testing.T) {
		control := `"control":{"worker_id":"worker-1","lease_id":"task-1","fence":7}`
		request := `"request":{"messages":[{"role":"user","content":"hi"}]}`
		with := func(prefix string) string {
			return `{` + prefix + `}`
		}
		tooLarge := `{"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` +
			control + `,` + request + `,"pad":"` + strings.Repeat("a", 4<<20) + `"}`
		cases := []struct {
			name       string
			body       any
			wantStatus int
			wantCode   string
		}{
			{"missing_owner", with(`"run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"whitespace_owner", with(`"owner_user_id":" alice ","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"missing_run_id", with(`"owner_user_id":"alice","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"whitespace_run_id", with(`"owner_user_id":"alice","run_id":" run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"missing_step_id", with(`"owner_user_id":"alice","run_id":"run_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"whitespace_step_id", with(`"owner_user_id":"alice","run_id":"run_1","step_id":" ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"negative_step_index", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":-1,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"string_step_index", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":"0","model_id":"model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"missing_model_id", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"whitespace_model_id", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":" model-a","max_output_tokens":128,` + control + `,` + request), 400, "invalid"},
			{"zero_max_output_tokens", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":0,` + control + `,` + request), 400, "invalid"},
			{"negative_max_output_tokens", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":-1,` + control + `,` + request), 400, "invalid"},
			{"string_max_output_tokens", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":"128",` + control + `,` + request), 400, "invalid"},
			{"missing_control", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + request), 400, "invalid"},
			{"control_missing_worker", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"lease_id":"task-1","fence":7},` + request), 400, "invalid"},
			{"control_missing_lease", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","fence":7},` + request), 400, "invalid"},
			{"control_zero_fence", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","lease_id":"task-1","fence":0},` + request), 400, "invalid"},
			{"control_negative_fence", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","lease_id":"task-1","fence":-1},` + request), 400, "invalid"},
			{"control_string_fence", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","lease_id":"task-1","fence":"7"},` + request), 400, "invalid"},
			{"control_unknown_field", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,"control":{"worker_id":"worker-1","lease_id":"task-1","fence":7,"extra":1},` + request), 400, "invalid"},
			{"missing_request", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control), 400, "invalid"},
			{"unknown_field", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,` + control + `,` + request + `,"extra":1`), 400, "invalid"},
			{"malformed_json", `{"owner_user_id":`, 400, "invalid"},
			{"missing_body", nil, 400, "invalid"},
			{"empty_body", "", 400, "invalid"},
			{"trailing_json", with(`"owner_user_id":"alice","run_id":"run_1","step_id":"ms_1","step_index":0,"model_id":"model-a","max_output_tokens":128,`+control+`,`+request) + ` {}`, 400, "invalid"},
			{"too_large", tooLarge, 413, "invalid"},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), tc.body)
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, false)
				execRequireNoCalls(t, env)
			})
		}
	})

	t.Run("owner_state_denials_never_reach_backend", func(t *testing.T) {
		cases := []struct {
			name       string
			setup      func(*execTestEnv)
			wantStatus int
			wantCode   string
			wantRetry  bool
			wantAuth   int
		}{
			{
				name:       "inactive_owner",
				setup:      func(e *execTestEnv) { e.identity.setStatus(execTestOwner, "suspended") },
				wantStatus: 403, wantCode: "owner_inactive",
			},
			{
				name: "lookup_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setLookupError(execTestOwner, fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true,
			},
			{
				name:       "authorize_denied",
				setup:      func(e *execTestEnv) { e.identity.setAuthorizeError(identityapi.ErrDenied) },
				wantStatus: 403, wantCode: "forbidden", wantAuth: 1,
			},
			{
				name: "authorize_unavailable",
				setup: func(e *execTestEnv) {
					e.identity.setAuthorizeError(fmt.Errorf("identity: %w", identityapi.ErrUnavailable))
				},
				wantStatus: 503, wantCode: "unavailable", wantRetry: true, wantAuth: 1,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				tc.setup(env)
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskOrder(t, env)
				execRequireNoModelStepCalls(t, env)
				if got := len(env.identity.lookups()); got != 1 {
					t.Fatalf("Identity TaskPrincipal calls = %d, want 1", got)
				}
				if got := len(env.identity.authorizes()); got != tc.wantAuth {
					t.Fatalf("Identity Authorize calls = %d, want %d", got, tc.wantAuth)
				}
			})
		}
	})

	t.Run("fence_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "lease_lost", err: taskapi.ErrLeaseLost, wantStatus: 409, wantCode: "lease_lost"},
			{name: "wrapped_lease_invalid", err: fmt.Errorf("task: %w", taskapi.ErrLeaseInvalid), wantStatus: 409, wantCode: "lease_lost"},
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 409, wantCode: "lease_lost"},
			{name: "denied", err: taskapi.ErrDenied, wantStatus: 403, wantCode: "forbidden"},
			{name: "invalid", err: taskapi.ErrInvalid, wantStatus: 400, wantCode: "invalid"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) {
					return taskapi.Lease{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskOrder(t, env, "fence")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
				if len(env.tasks.snapshots()) != 0 {
					t.Fatal("Snapshot was read after FenceClaimed failed")
				}
			})
		}
	})

	t.Run("fence_mismatch_is_lease_lost_and_never_reaches_backend", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"task_id", func(l *taskapi.Lease) { l.TaskID = "task-2" }},
			{"worker_id", func(l *taskapi.Lease) { l.WorkerID = "worker-2" }},
			{"epoch", func(l *taskapi.Lease) { l.Epoch = 8 }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
				execRequireTaskOrder(t, env, "fence")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
				if len(env.tasks.snapshots()) != 0 {
					t.Fatal("Snapshot was read after fence mismatch")
				}
			})
		}
	})

	t.Run("invalid_fenced_lease_binding_denied_without_backend", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.Lease)
		}{
			{"consumer_kind", func(l *taskapi.Lease) { l.ConsumerKind = "canvas" }},
			{"target_kind", func(l *taskapi.Lease) { l.TargetKind = "canvas" }},
			{"target_id", func(l *taskapi.Lease) { l.TargetID = execTestOtherOwner }},
			{"billing_order", func(l *taskapi.Lease) { l.BillingOrderID = "order-1" }},
			{"authorized_credits", func(l *taskapi.Lease) { l.AuthorizedMicrocredits = 1 }},
			{"zero_expiry", func(l *taskapi.Lease) { l.ExpiresAt = time.Time{} }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
				tc.mutate(&fenced)
				env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				execRequireTaskOrder(t, env, "fence")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
				if len(env.tasks.snapshots()) != 0 {
					t.Fatal("Snapshot was read for invalid fenced lease")
				}
			})
		}
	})

	t.Run("cancel_requested_lease_is_lease_lost_before_backend", func(t *testing.T) {
		env := newExecTestEnv(t)
		primeModelStep(t, env)
		fenced := execTestLease(execTestOwner, env.now.Add(execTestLeaseTTL), execTestFence)
		fenced.CancelRequested = true
		env.tasks.setFenceFn(func(context.Context, string, string) (taskapi.Lease, error) { return fenced, nil })
		rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
		execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
		execRequireTaskOrder(t, env, "fence")
		execRequireNoModelStepCalls(t, env)
		execRequireIdentitySuccess(t, env, execTestOwner)
		if len(env.tasks.snapshots()) != 0 {
			t.Fatal("Snapshot was read for a canceled control lease")
		}
	})

	t.Run("snapshot_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{name: "not_found", err: taskapi.ErrNotFound, wantStatus: 409, wantCode: "lease_lost"},
			{name: "wrapped_not_found", err: fmt.Errorf("task: %w", taskapi.ErrNotFound), wantStatus: 409, wantCode: "lease_lost"},
			{name: "unexpected", err: errors.New("database offline"), wantStatus: 503, wantCode: "unavailable", wantRetry: true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return taskapi.TaskSnapshot{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("invalid_snapshot_binding_denied_without_backend", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*taskapi.TaskSnapshot)
		}{
			{"owner", func(s *taskapi.TaskSnapshot) { s.UserID = execTestOtherOwner }},
			{"business_ref", func(s *taskapi.TaskSnapshot) { s.BusinessRef = "run_other" }},
			{"type", func(s *taskapi.TaskSnapshot) { s.Type = "agent_model_step" }},
			{"consumer_kind", func(s *taskapi.TaskSnapshot) { s.ConsumerKind = "canvas" }},
			{"target_kind", func(s *taskapi.TaskSnapshot) { s.TargetKind = "canvas" }},
			{"target_id", func(s *taskapi.TaskSnapshot) { s.TargetID = execTestOtherOwner }},
			{"unbilled", func(s *taskapi.TaskSnapshot) { s.Execution.Unbilled = false }},
			{"billing_order", func(s *taskapi.TaskSnapshot) { s.Billing.OrderID = "order-1" }},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				snapshot := execTestSnapshot(execTestOwner, execTestRunID)
				tc.mutate(&snapshot)
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return snapshot, nil
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, http.StatusForbidden, "forbidden", false)
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("non_running_snapshot_is_lease_lost_without_backend", func(t *testing.T) {
		for _, status := range []string{"queued", "succeeded", "failed", "canceled", ""} {
			status := status
			t.Run("status_"+status, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				snapshot := execTestSnapshot(execTestOwner, execTestRunID)
				snapshot.Execution.Status = status
				env.tasks.setSnapshotFn(func(context.Context, taskapi.Principal, string) (taskapi.TaskSnapshot, error) {
					return snapshot, nil
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, http.StatusConflict, "lease_lost", false)
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireNoModelStepCalls(t, env)
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("backend_frame_error_mapping", func(t *testing.T) {
		cases := []struct {
			code       string
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{agentWorkerCodeBudgetExhausted, 402, "budget_exhausted", false},
			{agentWorkerCodeDuplicateStepMismatch, 409, "duplicate_step_mismatch", false},
			{agentWorkerCodeDuplicateID, 409, "duplicate_step_mismatch", false},
			{agentWorkerCodeLeaseLost, 409, "lease_lost", false},
			{agentWorkerCodeForbidden, 403, "forbidden", false},
			{agentWorkerCodePermissionDenied, 403, "forbidden", false},
			{agentWorkerCodeInvalidValue, 400, "invalid", false},
			{agentWorkerCodeMissingField, 400, "invalid", false},
			{agentWorkerCodeInvalidType, 400, "invalid", false},
			{agentWorkerCodeUnknownField, 400, "invalid", false},
			{agentWorkerCodeInvalidFrame, 400, "invalid", false},
			{agentWorkerCodeInvalidErrorClass, 400, "invalid", false},
			{agentWorkerCodeDefinitionMismatch, 400, "invalid", false},
			{agentWorkerCodeUnavailable, 503, "unavailable", true},
			{agentWorkerCodeRateLimited, 503, "unavailable", true},
			{agentWorkerCodeTimeout, 504, "timeout", true},
			{agentWorkerCodeStreamInterrupted, 503, "unavailable", true},
			{agentWorkerCodeCanceled, 409, "conflict", false},
			{agentWorkerCodeRunNotFound, 404, "not_found", false},
			{agentWorkerCodeUnauthenticated, 401, "unauthorized", false},
			{agentWorkerCodeUnsupportedVersion, 426, "contract_version_unsupported", false},
			{agentWorkerCodeApprovalPending, 403, "approval_required", false},
			{agentWorkerCodeScopeNotEnabled, 403, "scope_not_enabled", false},
			{agentWorkerCodeInternal, 500, "internal", false},
			{"unknown_code", 500, "internal", false},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.code, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.steps.setFn(func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
					return agentWorkerModelStepOutput{}, &agentWorkerModelStepError{
						Code: tc.code, Message: "secret upstream provider detail",
					}
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "upstream provider") {
					t.Fatalf("error response leaked backend message: %s", rec.Body.String())
				}
				if len(env.steps.inputs()) != 1 {
					t.Fatalf("model-step backend calls = %d, want 1", len(env.steps.inputs()))
				}
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})

	t.Run("backend_plain_error_mapping", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
			wantRetry  bool
		}{
			{"deadline_exceeded", fmt.Errorf("secret detail: %w", context.DeadlineExceeded), 504, "timeout", true},
			{"canceled", fmt.Errorf("secret detail: %w", context.Canceled), 409, "conflict", false},
			{"unexpected", errors.New("secret upstream failure"), 503, "unavailable", true},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				env := newExecTestEnv(t)
				primeModelStep(t, env)
				env.steps.setFn(func(context.Context, agentWorkerModelStepInput) (agentWorkerModelStepOutput, error) {
					return agentWorkerModelStepOutput{}, tc.err
				})
				rec := env.post(agentWorkerExecutionPathModelStep, env.signedHeaders(execTestOwner), execModelStepBody())
				execRequireError(t, rec, tc.wantStatus, tc.wantCode, tc.wantRetry)
				if strings.Contains(rec.Body.String(), "secret") {
					t.Fatalf("error response leaked backend error text: %s", rec.Body.String())
				}
				if len(env.steps.inputs()) != 1 {
					t.Fatalf("model-step backend calls = %d, want 1", len(env.steps.inputs()))
				}
				execRequireTaskOrder(t, env, "fence", "snapshot")
				execRequireIdentitySuccess(t, env, execTestOwner)
			})
		}
	})
}
