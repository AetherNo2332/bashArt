package creationplatform

import (
	"context"
	"testing"
)

type fakeGeneration struct {
	prepare func(caller Caller, application string, req GenerationRequest) (string, error)
	quote   func(caller Caller, req GenerationRequest) (Quote, error)
	catalog func(caller Caller, capability Capability) (ModelCatalog, error)
	calls   []string
}

func (f *fakeGeneration) PrepareSubmission(caller Caller, application string, req GenerationRequest) (string, error) {
	f.calls = append(f.calls, "prepare")
	if f.prepare == nil {
		return "", NewError(CodeUnavailable, "prepare not configured")
	}
	return f.prepare(caller, application, req)
}

func (f *fakeGeneration) QuoteFor(caller Caller, req GenerationRequest) (Quote, error) {
	f.calls = append(f.calls, "quote")
	if f.quote == nil {
		return Quote{}, NewError(CodeUnavailable, "quote not configured")
	}
	return f.quote(caller, req)
}

func (f *fakeGeneration) ModelCatalogFor(caller Caller, capability Capability) (ModelCatalog, error) {
	f.calls = append(f.calls, "catalog")
	if f.catalog == nil {
		return ModelCatalog{}, NewError(CodeUnavailable, "catalog not configured")
	}
	return f.catalog(caller, capability)
}

func validGenerationRequest(key string) GenerationRequest {
	return GenerationRequest{
		ContractVersion: ContractVersion,
		Capability:      CapabilityImage,
		Model:           ModelSelection{ChannelID: "channel-1", ModelKey: "model-1"},
		Prompt:          "prompt",
		Business:        BusinessRef{Application: "canvas", ProjectID: "project-1"},
		IdempotencyKey:  key,
	}
}

// seedSubmitted 模拟生成网关落库：写入任务事实、提交记录与任务内提交记录。
func seedSubmitted(f *platformFixture, caller Caller, application string, req GenerationRequest, taskID string) {
	f.seed(caller.UserID, taskID, TaskFacts{TaskID: taskID, State: TaskStateQueued}, 1)
	f.submissions.byKey[scopedKey(caller.UserID, application+"|"+req.IdempotencyKey)] = SubmissionFacts{
		TaskID: taskID, Fingerprint: req.Fingerprint(), Capability: req.Capability, Business: req.Business,
	}
}

func TestSubmitValidatesContractBeforeGeneration(t *testing.T) {
	f := newPlatformFixture()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		caller Caller
		req    GenerationRequest
		want   ErrorCode
	}{
		"anonymous": {Caller{}, validGenerationRequest("key-1"), CodeUnauthorized},
		"invalid application": {
			Caller{UserID: "user-a"}, func() GenerationRequest {
				req := validGenerationRequest("key-1")
				req.Business.Application = "unknown"
				return req
			}(), CodeInvalidRequest,
		},
		"invalid contract": {
			Caller{UserID: "user-a"}, func() GenerationRequest {
				req := validGenerationRequest("key-1")
				req.ContractVersion = 99
				return req
			}(), CodeInvalidRequest,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.service.Submit(ctx, tc.caller, tc.req); platformCode(t, err) != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	if len(f.generation.calls) != 0 {
		t.Fatalf("generation calls = %v, want none", f.generation.calls)
	}
}

func TestSubmitRelaysGenerationFactsAndReplaysByIdempotencyKey(t *testing.T) {
	f := newPlatformFixture()
	caller := Caller{UserID: "user-a"}
	req := validGenerationRequest("key-1")
	req.TraceID = "trace-1"
	application := ""
	f.generation.prepare = func(gotCaller Caller, gotApplication string, gotRequest GenerationRequest) (string, error) {
		if gotCaller.UserID != caller.UserID || gotRequest.IdempotencyKey != req.IdempotencyKey || gotRequest.TraceID != req.TraceID {
			t.Fatalf("generation input = %+v caller=%+v", gotRequest, gotCaller)
		}
		application = gotApplication
		seedSubmitted(f, caller, gotApplication, gotRequest, "task-1")
		return "task-1", nil
	}
	receipt, err := f.service.Submit(context.Background(), caller, req)
	if err != nil {
		t.Fatal(err)
	}
	if application != "canvas" || receipt.Replayed || receipt.Snapshot.TaskID != "task-1" || receipt.Snapshot.Execution != ExecutionQueued {
		t.Fatalf("receipt = %+v, application = %q", receipt, application)
	}
	replay, err := f.service.Submit(context.Background(), caller, req)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.Replayed || replay.Snapshot.TaskID != "task-1" || len(f.generation.calls) != 1 {
		t.Fatalf("replay = %+v, calls = %v", replay, f.generation.calls)
	}
	conflict := req
	conflict.Prompt = "different prompt"
	if _, err := f.service.Submit(context.Background(), caller, conflict); platformCode(t, err) != CodeIdempotencyConflict {
		t.Fatalf("conflict = %v, want idempotency_conflict", err)
	}
}

func TestSubmitReplaysConcurrentWinnerAfterGatewayFailure(t *testing.T) {
	f := newPlatformFixture()
	caller := Caller{UserID: "user-a"}
	req := validGenerationRequest("key-1")
	seedSubmitted(f, caller, "canvas", req, "task-1")
	f.generation.prepare = func(Caller, string, GenerationRequest) (string, error) {
		return "", NewError(CodeActiveTaskLimit, "同时进行的任务已达上限")
	}
	receipt, err := f.service.Submit(context.Background(), caller, req)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Replayed || receipt.Snapshot.TaskID != "task-1" {
		t.Fatalf("concurrent replay = %+v", receipt)
	}

	conflict := req
	conflict.Prompt = "different prompt"
	if _, err := f.service.Submit(context.Background(), caller, conflict); platformCode(t, err) != CodeIdempotencyConflict {
		t.Fatalf("concurrent conflict = %v, want idempotency_conflict", err)
	}
}

func TestSubmitReturnsGatewayContractErrorWhenNoWinnerExists(t *testing.T) {
	f := newPlatformFixture()
	req := validGenerationRequest("key-1")
	f.generation.prepare = func(Caller, string, GenerationRequest) (string, error) {
		return "", NewError(CodeModelUnavailable, "模型已停用")
	}
	_, err := f.service.Submit(context.Background(), Caller{UserID: "user-a"}, req)
	if platformCode(t, err) != CodeModelUnavailable {
		t.Fatalf("error = %v, want model_unavailable", err)
	}
}

func TestQuoteValidatesAndDelegatesWithoutIdempotencyRecord(t *testing.T) {
	f := newPlatformFixture()
	caller := Caller{UserID: "user-a"}
	req := validGenerationRequest("")
	f.generation.quote = func(gotCaller Caller, gotRequest GenerationRequest) (Quote, error) {
		if gotRequest.IdempotencyKey != "quote" {
			t.Fatalf("quote key = %q, want default quote scope", gotRequest.IdempotencyKey)
		}
		return Quote{Capability: gotRequest.Capability, QuoteHash: "hash"}, nil
	}
	quote, err := f.service.Quote(context.Background(), caller, req)
	if err != nil || quote.QuoteHash != "hash" {
		t.Fatalf("quote = %+v, %v", quote, err)
	}
	if len(f.submissions.byKey) != 0 {
		t.Fatal("quote must not create an idempotency record")
	}
	invalid := req
	invalid.Business.Application = "unknown"
	if _, err := f.service.Quote(context.Background(), caller, invalid); platformCode(t, err) != CodeInvalidRequest {
		t.Fatalf("invalid application = %v", err)
	}
	if _, err := f.service.Quote(context.Background(), Caller{}, req); platformCode(t, err) != CodeUnauthorized {
		t.Fatalf("anonymous quote = %v", err)
	}
}

func TestModelsValidatesCapabilityAndDelegatesCatalog(t *testing.T) {
	f := newPlatformFixture()
	caller := Caller{UserID: "user-a"}
	f.generation.catalog = func(got Caller, capability Capability) (ModelCatalog, error) {
		if got.UserID != caller.UserID || capability != CapabilityImage {
			t.Fatalf("catalog input = %+v %q", got, capability)
		}
		return ModelCatalog{Models: []ModelOption{{Selection: ModelSelection{ChannelID: "channel-1"}, Capability: CapabilityImage, Available: true}}}, nil
	}
	catalog, err := f.service.Models(context.Background(), caller, CapabilityImage)
	if err != nil || len(catalog.Models) != 1 {
		t.Fatalf("catalog = %+v, %v", catalog, err)
	}
	if _, err := f.service.Models(context.Background(), caller, "previs"); platformCode(t, err) != CodeInvalidRequest {
		t.Fatalf("unknown capability = %v", err)
	}
	if _, err := f.service.Models(context.Background(), Caller{}, CapabilityImage); platformCode(t, err) != CodeUnauthorized {
		t.Fatalf("anonymous models = %v", err)
	}
}

func TestGenerationFailClosedWithoutGateway(t *testing.T) {
	f := newPlatformFixture()
	f.service.generation = nil
	ctx := context.Background()
	req := validGenerationRequest("key-1")
	if _, err := f.service.Submit(ctx, Caller{UserID: "user-a"}, req); platformCode(t, err) != CodeUnavailable {
		t.Fatalf("submit without gateway = %v", err)
	}
	if _, err := f.service.Quote(ctx, Caller{UserID: "user-a"}, req); platformCode(t, err) != CodeUnavailable {
		t.Fatalf("quote without gateway = %v", err)
	}
	if _, err := f.service.Models(ctx, Caller{UserID: "user-a"}, CapabilityImage); platformCode(t, err) != CodeUnavailable {
		t.Fatalf("models without gateway = %v", err)
	}
}
