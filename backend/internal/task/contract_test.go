package task

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

type contractSinkStub struct {
	calls    int
	lease    ExecutionLease
	envelope ResultEnvelope
}

func (s *contractSinkStub) Deliver(_ context.Context, lease ExecutionLease, envelope ResultEnvelope) error {
	s.calls++
	s.lease = lease
	s.envelope = envelope
	return nil
}

type contractControlPlaneStub struct{}

func (contractControlPlaneStub) Submit(context.Context, identity.Principal, Submission) (Handle, error) {
	return Handle{TaskID: "task-1", Status: StatusQueued}, nil
}

func (contractControlPlaneStub) Get(context.Context, identity.Principal, TaskID) (View, error) {
	return View{}, nil
}

func (contractControlPlaneStub) List(context.Context, identity.Principal, Filter) (Page, error) {
	return Page{}, nil
}

func (contractControlPlaneStub) Cancel(context.Context, identity.Principal, TaskID) error {
	return nil
}

func (contractControlPlaneStub) Retry(context.Context, identity.Principal, TaskID) error {
	return nil
}

func (contractControlPlaneStub) Subscribe(context.Context, identity.Principal, Filter) (<-chan Event, error) {
	return nil, nil
}

type contractExecutionControlStub struct{}

func (contractExecutionControlStub) ClaimNext(context.Context, string) (*ExecutionLease, error) {
	return nil, nil
}

func (contractExecutionControlStub) TaskForExecution(context.Context, ExecutionLease) (ExecutionTask, error) {
	return ExecutionTask{}, nil
}

var (
	_ ControlPlane     = contractControlPlaneStub{}
	_ ExecutionControl = contractExecutionControlStub{}
)

func TestContractSubmissionRejectsEmptyTarget(t *testing.T) {
	submission := contractValidSubmission()
	if err := submission.Validate(); err != nil {
		t.Fatalf("valid submission rejected: %v", err)
	}

	cases := []struct {
		name   string
		target TargetRef
	}{
		{name: "missing kind and id", target: TargetRef{}},
		{name: "missing kind", target: TargetRef{ID: "canvas-1"}},
		{name: "missing id", target: TargetRef{Kind: "canvas"}},
		{name: "blank kind", target: TargetRef{Kind: " ", ID: "canvas-1"}},
		{name: "blank id", target: TargetRef{Kind: "canvas", ID: " "}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := submission
			candidate.Target = testCase.target
			if err := candidate.Validate(); !errors.Is(err, ErrTargetRequired) {
				t.Fatalf("Validate() error = %v, want ErrTargetRequired", err)
			}
		})
	}
}

func TestContractSubmissionRejectsInvalidSpecPayload(t *testing.T) {
	submission := contractValidSubmission()
	submission.Spec.Payload = json.RawMessage(`{"broken"`)
	if err := submission.Validate(); !errors.Is(err, ErrSpecPayloadInvalid) {
		t.Fatalf("Validate() error = %v, want ErrSpecPayloadInvalid", err)
	}
}

func TestContractExecutionLeaseValidation(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	valid := contractValidLease(now)
	if err := valid.Validate(now); err != nil {
		t.Fatalf("valid lease rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*ExecutionLease)
		now    time.Time
		want   error
	}{
		{name: "empty task", mutate: func(l *ExecutionLease) { l.TaskID = "" }, now: now, want: ErrLeaseTaskID},
		{name: "blank task", mutate: func(l *ExecutionLease) { l.TaskID = " " }, now: now, want: ErrLeaseTaskID},
		{name: "empty owner kind", mutate: func(l *ExecutionLease) { l.Owner.Kind = "" }, now: now, want: ErrLeaseOwner},
		{name: "empty owner id", mutate: func(l *ExecutionLease) { l.Owner.ID = "" }, now: now, want: ErrLeaseOwner},
		{name: "empty worker", mutate: func(l *ExecutionLease) { l.WorkerID = "" }, now: now, want: ErrLeaseWorker},
		{name: "empty target kind", mutate: func(l *ExecutionLease) { l.Target.Kind = "" }, now: now, want: ErrLeaseTarget},
		{name: "empty target id", mutate: func(l *ExecutionLease) { l.Target.ID = "" }, now: now, want: ErrLeaseTarget},
		{name: "empty grant", mutate: func(l *ExecutionLease) { l.GrantID = "" }, now: now, want: ErrLeaseGrant},
		{name: "empty capabilities", mutate: func(l *ExecutionLease) { l.Capabilities = nil }, now: now, want: ErrLeaseCapabilities},
		{name: "blank capability", mutate: func(l *ExecutionLease) { l.Capabilities = identity.CapabilitySet{" "} }, now: now, want: ErrLeaseCapabilities},
		{name: "zero epoch", mutate: func(l *ExecutionLease) { l.Epoch = 0 }, now: now, want: ErrLeaseEpoch},
		{name: "negative epoch", mutate: func(l *ExecutionLease) { l.Epoch = -1 }, now: now, want: ErrLeaseEpoch},
		{name: "zero expiry", mutate: func(l *ExecutionLease) { l.ExpiresAt = time.Time{} }, now: now, want: ErrLeaseExpiry},
		{name: "expired at now", mutate: func(l *ExecutionLease) { l.ExpiresAt = now }, now: now, want: ErrLeaseExpiry},
		{name: "expired before now", mutate: func(l *ExecutionLease) { l.ExpiresAt = now.Add(-time.Minute) }, now: now, want: ErrLeaseExpiry},
		{name: "zero validation time", mutate: func(*ExecutionLease) {}, now: time.Time{}, want: ErrLeaseClock},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := valid
			testCase.mutate(&candidate)
			if err := candidate.Validate(testCase.now); !errors.Is(err, testCase.want) {
				t.Fatalf("Validate() error = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestContractSinkRouterFailsClosed(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	lease := contractValidLease(now)
	envelope := ResultEnvelope{
		TaskID:            lease.TaskID,
		Consumer:          "canvas",
		Result:            ResultRef{Target: TargetRef{Kind: "asset", ID: "asset-1"}},
		ResolutionVersion: 1,
		ProducedAt:        now,
	}
	sink := &contractSinkStub{}
	router := NewSinkRouter()

	if err := router.Register("", sink); !errors.Is(err, ErrSinkConsumerRequired) {
		t.Fatalf("empty consumer error = %v, want ErrSinkConsumerRequired", err)
	}
	if err := router.Register(" ", sink); !errors.Is(err, ErrSinkConsumerRequired) {
		t.Fatalf("blank consumer error = %v, want ErrSinkConsumerRequired", err)
	}
	if err := router.Register("canvas", nil); !errors.Is(err, ErrSinkRequired) {
		t.Fatalf("nil sink error = %v, want ErrSinkRequired", err)
	}
	var typedNil *contractSinkStub
	if err := router.Register("canvas", typedNil); !errors.Is(err, ErrSinkRequired) {
		t.Fatalf("typed nil sink error = %v, want ErrSinkRequired", err)
	}
	var nilRouter *SinkRouter
	if err := nilRouter.Register("canvas", sink); !errors.Is(err, ErrSinkRouterUnavailable) {
		t.Fatalf("nil router register error = %v, want ErrSinkRouterUnavailable", err)
	}
	if err := nilRouter.Route(context.Background(), lease, envelope); !errors.Is(err, ErrSinkRouterUnavailable) {
		t.Fatalf("nil router route error = %v, want ErrSinkRouterUnavailable", err)
	}

	if err := router.Register("canvas", sink); err != nil {
		t.Fatalf("register sink: %v", err)
	}
	if err := router.Register("canvas", sink); !errors.Is(err, ErrSinkAlreadyRegistered) {
		t.Fatalf("duplicate register error = %v, want ErrSinkAlreadyRegistered", err)
	}

	unknown := envelope
	unknown.Consumer = "ecommerce"
	if err := router.Route(context.Background(), lease, unknown); !errors.Is(err, ErrSinkNotRegistered) {
		t.Fatalf("unregistered consumer error = %v, want ErrSinkNotRegistered", err)
	}
	empty := envelope
	empty.Consumer = ""
	if err := router.Route(context.Background(), lease, empty); !errors.Is(err, ErrSinkConsumerRequired) {
		t.Fatalf("empty envelope consumer error = %v, want ErrSinkConsumerRequired", err)
	}
	mismatch := envelope
	mismatch.TaskID = "other-task"
	if err := router.Route(context.Background(), lease, mismatch); !errors.Is(err, ErrResultLeaseMismatch) {
		t.Fatalf("task mismatch error = %v, want ErrResultLeaseMismatch", err)
	}
	if err := router.Route(nil, lease, envelope); !errors.Is(err, ErrSinkContextRequired) {
		t.Fatalf("nil context error = %v, want ErrSinkContextRequired", err)
	}
	if err := router.Route(context.Background(), lease, envelope); err != nil {
		t.Fatalf("route registered sink: %v", err)
	}
	if sink.calls != 1 || sink.lease.TaskID != lease.TaskID || sink.envelope.Consumer != envelope.Consumer {
		t.Fatalf("sink call = %d, lease = %+v, envelope = %+v", sink.calls, sink.lease, sink.envelope)
	}
}

func TestContractControlPlaneTakesPrincipal(t *testing.T) {
	var controlPlane ControlPlane = contractControlPlaneStub{}
	if _, err := contractSubmitWithPrincipal(controlPlane); err != nil {
		t.Fatalf("submit with principal: %v", err)
	}

	principalType := reflect.TypeOf(identity.Principal{})
	contextType := reflect.TypeOf((*context.Context)(nil)).Elem()
	controlPlaneType := reflect.TypeOf((*ControlPlane)(nil)).Elem()
	for _, methodName := range []string{"Submit", "Get", "List", "Cancel", "Retry", "Subscribe"} {
		method, ok := controlPlaneType.MethodByName(methodName)
		if !ok {
			t.Fatalf("ControlPlane.%s is missing", methodName)
		}
		parameterIndex := contractParameterIndex(method.Type, contextType)
		if parameterIndex < 0 || parameterIndex+1 >= method.Type.NumIn() {
			t.Fatalf("ControlPlane.%s has no principal parameter after context: %v", methodName, method.Type)
		}
		if got := method.Type.In(parameterIndex + 1); got != principalType {
			t.Fatalf("ControlPlane.%s principal parameter = %v, want identity.Principal", methodName, got)
		}
	}
}

func TestContractExecutionControlTakesLease(t *testing.T) {
	leaseType := reflect.TypeOf(ExecutionLease{})
	contextType := reflect.TypeOf((*context.Context)(nil)).Elem()
	executionType := reflect.TypeOf((*ExecutionControl)(nil)).Elem()
	method, ok := executionType.MethodByName("TaskForExecution")
	if !ok {
		t.Fatal("ExecutionControl.TaskForExecution is missing")
	}
	parameterIndex := contractParameterIndex(method.Type, contextType)
	if parameterIndex < 0 || parameterIndex+1 >= method.Type.NumIn() {
		t.Fatalf("TaskForExecution has no lease parameter after context: %v", method.Type)
	}
	if got := method.Type.In(parameterIndex + 1); got != leaseType {
		t.Fatalf("TaskForExecution lease parameter = %v, want task.ExecutionLease", got)
	}
}

func contractSubmitWithPrincipal(controlPlane ControlPlane) (Handle, error) {
	return controlPlane.Submit(context.Background(), identity.Principal{}, contractValidSubmission())
}

func contractParameterIndex(functionType reflect.Type, parameterType reflect.Type) int {
	for index := 0; index < functionType.NumIn(); index++ {
		if functionType.In(index) == parameterType {
			return index
		}
	}
	return -1
}

func contractValidSubmission() Submission {
	return Submission{
		Kind:     "generate",
		Target:   TargetRef{Kind: "canvas", ID: "canvas-1"},
		Consumer: "canvas",
		Spec: Spec{
			Operation: "image.generate",
			Prompt:    "test prompt",
			Payload:   json.RawMessage(`{"seed":1}`),
		},
		Idempotency: IdempotencyKey{OperationID: "operation-1", ClientID: "client-1"},
	}
}

func contractValidLease(now time.Time) ExecutionLease {
	return ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-1"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: "canvas", ID: "canvas-1"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    now.Add(time.Hour),
	}
}
