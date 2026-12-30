// Package contracttest exercises the workbench service contract with in-memory
// fakes: catalog validation, batch slot replay/conflict, admin governance and
// read-side task projection. It depends only on modules/workbench/api.
package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/modules/workbench/api"
)

type memoryStore struct {
	tools       map[string]api.Tool
	presets     map[string]api.Preset
	submissions []api.Submission
}

func newMemoryStore() *memoryStore {
	return &memoryStore{tools: map[string]api.Tool{}, presets: map[string]api.Preset{}}
}

func (s *memoryStore) ListTools(_ context.Context, includeDisabled bool) ([]api.Tool, error) {
	out := []api.Tool{}
	for _, tool := range s.tools {
		if includeDisabled || tool.Enabled {
			out = append(out, tool)
		}
	}
	return out, nil
}
func (s *memoryStore) Tool(_ context.Context, id string) (api.Tool, error) {
	tool, ok := s.tools[id]
	if !ok {
		return api.Tool{}, api.ErrNotFound
	}
	return tool, nil
}
func (s *memoryStore) SaveTool(_ context.Context, tool api.Tool, _ time.Time) (api.Tool, error) {
	s.tools[tool.ID] = tool
	return tool, nil
}
func (s *memoryStore) DeleteTool(_ context.Context, id string) error {
	if _, ok := s.tools[id]; !ok {
		return api.ErrNotFound
	}
	delete(s.tools, id)
	return nil
}
func (s *memoryStore) ListPresets(_ context.Context, toolID string, includeDisabled bool) ([]api.Preset, error) {
	out := []api.Preset{}
	for _, preset := range s.presets {
		if (toolID == "" || preset.ToolID == toolID) && (includeDisabled || preset.Enabled) {
			out = append(out, preset)
		}
	}
	return out, nil
}
func (s *memoryStore) Preset(_ context.Context, id string) (api.Preset, error) {
	preset, ok := s.presets[id]
	if !ok {
		return api.Preset{}, api.ErrNotFound
	}
	return preset, nil
}
func (s *memoryStore) SavePreset(_ context.Context, preset api.Preset, _ time.Time) (api.Preset, error) {
	s.presets[preset.ID] = preset
	return preset, nil
}
func (s *memoryStore) DeletePreset(_ context.Context, id string) error {
	if _, ok := s.presets[id]; !ok {
		return api.ErrNotFound
	}
	delete(s.presets, id)
	return nil
}
func (s *memoryStore) SubmissionByBatch(_ context.Context, userID, batchID string, index int) (api.Submission, bool, error) {
	if batchID == "" {
		return api.Submission{}, false, nil
	}
	for _, row := range s.submissions {
		if row.UserID == userID && row.BatchID == batchID && row.BatchIndex == index {
			return row, true, nil
		}
	}
	return api.Submission{}, false, nil
}
func (s *memoryStore) SaveSubmission(_ context.Context, submission api.Submission) (api.Submission, bool, error) {
	for _, row := range s.submissions {
		if row.UserID == submission.UserID && submission.BatchID != "" &&
			row.BatchID == submission.BatchID && row.BatchIndex == submission.BatchIndex {
			return row, false, nil
		}
		if row.TaskID == submission.TaskID {
			return row, false, nil
		}
	}
	s.submissions = append(s.submissions, submission)
	return submission, true, nil
}
func (s *memoryStore) ListSubmissions(_ context.Context, userID string, limit, offset int) ([]api.Submission, int, error) {
	out := []api.Submission{}
	for _, row := range s.submissions {
		if row.UserID == userID {
			out = append(out, row)
		}
	}
	total := len(out)
	if offset >= len(out) {
		return []api.Submission{}, total, nil
	}
	out = out[offset:]
	if limit > 0 && limit < len(out) {
		out = out[:limit]
	}
	return out, total, nil
}

type memoryTasks struct {
	calls     int
	nextID    int
	byKey     map[string]string
	snapshots map[string]api.TaskView
}

func newMemoryTasks() *memoryTasks {
	return &memoryTasks{byKey: map[string]string{}, snapshots: map[string]api.TaskView{}}
}

func (t *memoryTasks) Submit(_ context.Context, _ api.Principal, request api.TaskSubmission) (api.TaskHandle, error) {
	t.calls++
	fingerprint := string(mustJSON(request))
	if taskID, ok := t.byKey[request.IdempotencyKey]; ok {
		if t.snapshots[taskID].Snapshot == nil {
			return api.TaskHandle{}, api.ErrFingerprintMismatch
		}
		stored := string(t.snapshots[taskID].Snapshot)
		if stored != fingerprint {
			return api.TaskHandle{}, api.ErrFingerprintMismatch
		}
		return api.TaskHandle{TaskID: taskID, OrderID: "order-" + taskID, Status: "queued"}, nil
	}
	t.nextID++
	taskID := "task-" + string(rune('0'+t.nextID))
	t.byKey[request.IdempotencyKey] = taskID
	t.snapshots[taskID] = api.TaskView{TaskID: taskID, Status: "queued", Stage: "queued",
		Snapshot: json.RawMessage(fingerprint)}
	return api.TaskHandle{TaskID: taskID, OrderID: "order-" + taskID, Status: "queued"}, nil
}
func (t *memoryTasks) Snapshot(_ context.Context, _ api.Principal, taskID string) (api.TaskView, error) {
	view, ok := t.snapshots[taskID]
	if !ok {
		return api.TaskView{}, api.ErrNotFound
	}
	return view, nil
}
func (t *memoryTasks) Quote(_ context.Context, _ api.Principal, _ api.TaskRequest) (api.AgentQuote, error) {
	return api.AgentQuote{}, nil
}

type memoryAccess struct{ allow bool }

func (a *memoryAccess) AllowAdmin(context.Context, api.Principal) error {
	if !a.allow {
		return errors.New("not admin")
	}
	return nil
}

type memoryResources struct{}

func (*memoryResources) CheckReference(_ context.Context, _ string, resourceID, _ string) error {
	if resourceID == "foreign" {
		return api.ErrDenied
	}
	return nil
}

type memoryFeatures struct {
	enabled bool
	err     error
}

func (f *memoryFeatures) Enabled(context.Context, string) (bool, error) {
	return f.enabled, f.err
}

type memoryAudit struct{ calls int }

func (a *memoryAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	a.calls++
	return nil
}

type fixture struct {
	deps   api.Deps
	store  *memoryStore
	tasks  *memoryTasks
	access *memoryAccess
	audit  *memoryAudit
}

func newFixture() *fixture {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := newMemoryStore()
	store.tools["tool-image"] = api.Tool{ID: "tool-image", Kind: "image", Name: "Image", Enabled: true,
		Version: 1, CapabilityJSON: `{"capability":"image","operation":"text_to_image","options":["quality"],"reference_slots":[{"key":"ref","kind":"image","roles":["reference"]}]}`}
	store.tools["tool-disabled"] = api.Tool{ID: "tool-disabled", Kind: "image", Name: "Disabled", Enabled: false,
		Version: 1, CapabilityJSON: `{"capability":"image","operation":"text_to_image"}`}
	store.presets["preset-1"] = api.Preset{ID: "preset-1", ToolID: "tool-image", Name: "Preset", Enabled: true,
		DefaultParamsJSON: `{"quality":"standard"}`, PromptTemplate: `{{prompt}} in watercolor`}
	tasks := newMemoryTasks()
	access := &memoryAccess{allow: true}
	audit := &memoryAudit{}
	seq := 0
	deps := api.Deps{
		Store: store, Tasks: tasks, Access: access, Resources: &memoryResources{},
		Features: &memoryFeatures{enabled: true}, Audit: audit,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "sub-" + string(rune('0'+seq)), nil },
	}
	return &fixture{deps: deps, store: store, tasks: tasks, access: access, audit: audit}
}

func principal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user"}
}

func request() api.TaskRequest {
	return api.TaskRequest{Kind: "image", ToolID: "tool-image", PresetID: "preset-1",
		Prompt: "a cat", Model: "image-logical", Parameters: map[string]any{}}
}

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

// Run executes the workbench contract suite.
func Run(t *testing.T, newModule func(api.Deps) (api.Service, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("submit_batch_replay_and_conflict", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		firstReq := request()
		firstReq.Batch = &api.Batch{ID: "batch-001", Index: 0, Count: 2}
		first, err := svc.Submit(ctx, principal(), firstReq)
		if err != nil || first.Replayed || first.TaskID == "" || first.SubmissionID == "" {
			t.Fatalf("first=%+v err=%v", first, err)
		}
		if f.tasks.calls != 1 || f.audit.calls != 0 {
			t.Fatalf("task calls=%d audit=%d", f.tasks.calls, f.audit.calls)
		}
		replay, err := svc.Submit(ctx, principal(), firstReq)
		if err != nil || !replay.Replayed || replay.TaskID != first.TaskID || f.tasks.calls != 1 {
			t.Fatalf("replay=%+v err=%v taskCalls=%d", replay, err, f.tasks.calls)
		}
		changed := firstReq
		changed.Prompt = "a different cat"
		if _, err := svc.Submit(ctx, principal(), changed); !errors.Is(err, api.ErrBatchConflict) {
			t.Fatalf("different content same slot err=%v", err)
		}
		if f.tasks.calls != 1 {
			t.Fatal("conflicting slot reached task submission")
		}
	})

	t.Run("submit_idempotency_conflict_and_reference_ownership", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		req := request()
		req.IdempotencyKey = "idem-1"
		first, err := svc.Submit(ctx, principal(), req)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := svc.Submit(ctx, principal(), req)
		if err != nil || !replay.Replayed || replay.TaskID != first.TaskID {
			t.Fatalf("replay=%+v err=%v", replay, err)
		}
		changed := req
		changed.Prompt = "different"
		if _, err := svc.Submit(ctx, principal(), changed); !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("idempotency conflict err=%v", err)
		}
		foreign := request()
		foreign.References = []api.Reference{{ResourceID: "foreign", Kind: "image", Role: "reference"}}
		if _, err := svc.Submit(ctx, principal(), foreign); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("foreign reference err=%v", err)
		}
	})

	t.Run("batch_rules_are_enforced_before_task_call", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		for _, batch := range []*api.Batch{
			{ID: "short", Index: 0, Count: 1},
			{ID: "batch-001", Index: 2, Count: 2},
			{ID: "batch-001", Index: 0, Count: 21},
		} {
			req := request()
			req.Batch = batch
			if _, err := svc.Submit(ctx, principal(), req); !errors.Is(err, api.ErrInvalid) {
				t.Errorf("batch %+v err=%v", batch, err)
			}
		}
		if f.tasks.calls != 0 {
			t.Fatal("invalid batch reached task submission")
		}
	})

	t.Run("admin_tool_save_is_gated_and_audited", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		tool := api.Tool{ID: "tool-image", Kind: "image", Name: "Image v2", Enabled: true,
			CapabilityJSON: `{"capability":"image","operation":"text_to_image"}`}
		saved, err := svc.SaveTool(ctx, principal(), tool)
		if err != nil || saved.Version != 2 || f.audit.calls != 1 {
			t.Fatalf("saved=%+v err=%v audit=%d", saved, err, f.audit.calls)
		}
		f.access.allow = false
		if _, err := svc.SaveTool(ctx, principal(), tool); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("non-admin save err=%v", err)
		}
		if _, err := svc.SaveTool(ctx, principal(), api.Tool{Kind: "image", Name: "x",
			CapabilityJSON: `{broken`}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied invalid save err=%v", err)
		}
	})

	t.Run("list_tasks_joins_snapshot_and_tools_filter", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Submit(ctx, principal(), request()); err != nil {
			t.Fatal(err)
		}
		items, total, err := svc.ListTasks(ctx, principal(), 10, 0)
		if err != nil || total != 1 || len(items) != 1 || len(items[0].Task) == 0 {
			t.Fatalf("items=%+v total=%d err=%v", items, total, err)
		}
		tools, err := svc.ListTools(ctx, false)
		if err != nil || len(tools) != 1 || tools[0].ID != "tool-image" {
			t.Fatalf("tools=%+v err=%v", tools, err)
		}
	})

	t.Run("admin_tool_list_includes_disabled_and_is_gated", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		enabled, err := svc.ListTools(ctx, false)
		if err != nil || len(enabled) != 1 || enabled[0].ID != "tool-image" {
			t.Fatalf("public enabled tools=%+v err=%v", enabled, err)
		}
		all, err := svc.ListAdminTools(ctx, principal())
		if err != nil || len(all) != 2 {
			t.Fatalf("admin tools=%+v err=%v", all, err)
		}
		disabledSeen := false
		for _, tool := range all {
			if tool.ID == "tool-disabled" && !tool.Enabled {
				disabledSeen = true
			}
		}
		if !disabledSeen {
			t.Fatalf("admin tools omitted the disabled tool: %+v", all)
		}

		// A non-administrator is refused by the injected access gate.
		f.access.allow = false
		if _, err := svc.ListAdminTools(ctx, principal()); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("non-admin admin tool list err=%v", err)
		}

		// An anonymous or non-user principal is refused before the gate.
		f.access.allow = true
		for _, p := range []api.Principal{{}, {UserID: "user-1", OwnerKind: "agent"}} {
			if _, err := svc.ListAdminTools(ctx, p); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("principal %+v admin tool list err=%v", p, err)
			}
		}

		// The workbench feature switch is part of the existing admin gate: a
		// disabled switch fails closed too.
		f.deps.Features = &memoryFeatures{enabled: false}
		disabledSvc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := disabledSvc.ListAdminTools(ctx, principal()); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("feature-disabled admin tool list err=%v", err)
		}
	})
}
