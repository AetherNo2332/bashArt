package workbench_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/modules/workbench"
	"bashart/backend/modules/workbench/api"
)

// countingStore is a fake Store that records every write so the policy tests
// can prove a denied request never persists a catalog or submission row.
type countingStore struct {
	writes      int
	tools       map[string]api.Tool
	presets     map[string]api.Preset
	submissions []api.Submission
}

func newCountingStore() *countingStore {
	return &countingStore{tools: map[string]api.Tool{}, presets: map[string]api.Preset{}}
}

func (s *countingStore) ListTools(_ context.Context, includeDisabled bool) ([]api.Tool, error) {
	out := make([]api.Tool, 0, len(s.tools))
	for _, tool := range s.tools {
		if includeDisabled || tool.Enabled {
			out = append(out, tool)
		}
	}
	return out, nil
}
func (s *countingStore) Tool(_ context.Context, id string) (api.Tool, error) {
	tool, ok := s.tools[id]
	if !ok {
		return api.Tool{}, api.ErrNotFound
	}
	return tool, nil
}
func (s *countingStore) SaveTool(_ context.Context, tool api.Tool, _ time.Time) (api.Tool, error) {
	s.writes++
	s.tools[tool.ID] = tool
	return tool, nil
}
func (s *countingStore) DeleteTool(_ context.Context, id string) error {
	s.writes++
	if _, ok := s.tools[id]; !ok {
		return api.ErrNotFound
	}
	delete(s.tools, id)
	for presetID, preset := range s.presets {
		if preset.ToolID == id {
			delete(s.presets, presetID)
		}
	}
	return nil
}
func (s *countingStore) ListPresets(_ context.Context, toolID string, includeDisabled bool) ([]api.Preset, error) {
	out := make([]api.Preset, 0, len(s.presets))
	for _, preset := range s.presets {
		if (toolID == "" || preset.ToolID == toolID) && (includeDisabled || preset.Enabled) {
			out = append(out, preset)
		}
	}
	return out, nil
}
func (s *countingStore) Preset(_ context.Context, id string) (api.Preset, error) {
	preset, ok := s.presets[id]
	if !ok {
		return api.Preset{}, api.ErrNotFound
	}
	return preset, nil
}
func (s *countingStore) SavePreset(_ context.Context, preset api.Preset, _ time.Time) (api.Preset, error) {
	s.writes++
	s.presets[preset.ID] = preset
	return preset, nil
}
func (s *countingStore) DeletePreset(_ context.Context, id string) error {
	s.writes++
	if _, ok := s.presets[id]; !ok {
		return api.ErrNotFound
	}
	delete(s.presets, id)
	return nil
}
func (s *countingStore) SubmissionByBatch(_ context.Context, userID, batchID string, index int) (api.Submission, bool, error) {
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
func (s *countingStore) SaveSubmission(_ context.Context, submission api.Submission) (api.Submission, bool, error) {
	s.writes++
	s.submissions = append(s.submissions, submission)
	return submission, true, nil
}
func (s *countingStore) ListSubmissions(_ context.Context, userID string, limit, offset int) ([]api.Submission, int, error) {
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

type countingTasks struct {
	calls int
}

func (t *countingTasks) Submit(_ context.Context, _ api.Principal, _ api.TaskSubmission) (api.TaskHandle, error) {
	t.calls++
	id := "task-" + strconv.Itoa(t.calls)
	return api.TaskHandle{TaskID: id, OrderID: "order-" + id, Status: "queued"}, nil
}
func (t *countingTasks) Snapshot(context.Context, api.Principal, string) (api.TaskView, error) {
	return api.TaskView{}, api.ErrNotFound
}
func (t *countingTasks) Quote(context.Context, api.Principal, api.TaskRequest) (api.AgentQuote, error) {
	return api.AgentQuote{}, nil
}

type testAccess struct{ allow bool }

func (a *testAccess) AllowAdmin(context.Context, api.Principal) error {
	if !a.allow {
		return errors.New("not admin")
	}
	return nil
}

type testResources struct{}

func (testResources) CheckReference(context.Context, string, string, string) error { return nil }

type testFeatures struct {
	values map[string]bool
	errs   map[string]error
	calls  []string
}

func newTestFeatures() *testFeatures {
	return &testFeatures{
		values: map[string]bool{
			policysettingsapi.KeyWorkbenchEnabled:      true,
			policysettingsapi.KeyWorkbenchImageEnabled: true,
			policysettingsapi.KeyWorkbenchVideoEnabled: true,
		},
		errs: map[string]error{},
	}
}

func (f *testFeatures) Enabled(_ context.Context, key string) (bool, error) {
	f.calls = append(f.calls, key)
	if err := f.errs[key]; err != nil {
		return false, err
	}
	value, ok := f.values[key]
	if !ok {
		return false, errors.New("setting " + key + " is missing")
	}
	return value, nil
}

type testAudit struct{ calls int }

func (a *testAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	a.calls++
	return nil
}

type policyFixture struct {
	deps     api.Deps
	store    *countingStore
	tasks    *countingTasks
	access   *testAccess
	features *testFeatures
	audit    *testAudit
}

func newPolicyFixture() *policyFixture {
	store := newCountingStore()
	tasks := &countingTasks{}
	access := &testAccess{allow: true}
	features := newTestFeatures()
	audit := &testAudit{}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	seq := 0
	deps := api.Deps{
		Store: store, Tasks: tasks, Access: access, Resources: testResources{},
		Features: features, Audit: audit,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "id-" + strconv.Itoa(seq), nil },
	}
	return &policyFixture{deps: deps, store: store, tasks: tasks, access: access, features: features, audit: audit}
}

func policyPrincipal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user"}
}

func TestSubmitPolicySwitches_FailClosedBeforeTaskOrWrite(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		kind      string
		configure func(*testFeatures)
		want      error
	}{
		{name: "global_disabled_image", kind: "image", want: api.ErrDenied, configure: func(f *testFeatures) {
			f.values[policysettingsapi.KeyWorkbenchEnabled] = false
		}},
		{name: "global_disabled_video", kind: "video", want: api.ErrDenied, configure: func(f *testFeatures) {
			f.values[policysettingsapi.KeyWorkbenchEnabled] = false
		}},
		{name: "global_missing", kind: "image", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			delete(f.values, policysettingsapi.KeyWorkbenchEnabled)
		}},
		{name: "global_error", kind: "video", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			f.errs[policysettingsapi.KeyWorkbenchEnabled] = errors.New("settings unavailable")
		}},
		{name: "image_disabled", kind: "image", want: api.ErrDenied, configure: func(f *testFeatures) {
			f.values[policysettingsapi.KeyWorkbenchImageEnabled] = false
		}},
		{name: "image_missing", kind: "image", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			delete(f.values, policysettingsapi.KeyWorkbenchImageEnabled)
		}},
		{name: "image_error", kind: "image", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			f.errs[policysettingsapi.KeyWorkbenchImageEnabled] = errors.New("settings unavailable")
		}},
		{name: "video_disabled", kind: "video", want: api.ErrDenied, configure: func(f *testFeatures) {
			f.values[policysettingsapi.KeyWorkbenchVideoEnabled] = false
		}},
		{name: "video_missing", kind: "video", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			delete(f.values, policysettingsapi.KeyWorkbenchVideoEnabled)
		}},
		{name: "video_error", kind: "video", want: api.ErrUnavailable, configure: func(f *testFeatures) {
			f.errs[policysettingsapi.KeyWorkbenchVideoEnabled] = errors.New("settings unavailable")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFixture()
			tc.configure(f.features)
			mod, err := workbench.New(f.deps)
			if err != nil {
				t.Fatal(err)
			}
			req := api.TaskRequest{Kind: tc.kind, Prompt: "a cat", Model: tc.kind + "-logical"}
			if _, err := mod.Submit(ctx, policyPrincipal(), req); !errors.Is(err, tc.want) {
				t.Fatalf("submit err=%v want=%v", err, tc.want)
			}
			if f.tasks.calls != 0 {
				t.Fatalf("denied submit called task %d times", f.tasks.calls)
			}
			if f.store.writes != 0 {
				t.Fatalf("denied submit wrote %d store rows", f.store.writes)
			}
			if f.audit.calls != 0 {
				t.Fatalf("denied submit wrote audit %d times", f.audit.calls)
			}
		})
	}
}

func TestSubmitPolicySwitches_EnabledProceedsAndChecksBothKeys(t *testing.T) {
	ctx := context.Background()
	f := newPolicyFixture()
	mod, err := workbench.New(f.deps)
	if err != nil {
		t.Fatal(err)
	}
	image, err := mod.Submit(ctx, policyPrincipal(), api.TaskRequest{Kind: "image", Prompt: "a cat", Model: "image-logical"})
	if err != nil || image.TaskID == "" {
		t.Fatalf("image submit=%+v err=%v", image, err)
	}
	video, err := mod.Submit(ctx, policyPrincipal(), api.TaskRequest{Kind: "video", Prompt: "a clip", Model: "video-logical"})
	if err != nil || video.TaskID == "" {
		t.Fatalf("video submit=%+v err=%v", video, err)
	}
	if f.tasks.calls != 2 || len(f.store.submissions) != 2 {
		t.Fatalf("task calls=%d submissions=%d", f.tasks.calls, len(f.store.submissions))
	}
	wantKeys := []string{
		policysettingsapi.KeyWorkbenchEnabled, policysettingsapi.KeyWorkbenchImageEnabled,
		policysettingsapi.KeyWorkbenchEnabled, policysettingsapi.KeyWorkbenchVideoEnabled,
	}
	if !reflect.DeepEqual(f.features.calls, wantKeys) {
		t.Fatalf("feature keys checked = %v, want %v", f.features.calls, wantKeys)
	}
}

func TestAdminWritesRequireGlobalSwitchAndAccess(t *testing.T) {
	ctx := context.Background()
	f := newPolicyFixture()
	mod, err := workbench.New(f.deps)
	if err != nil {
		t.Fatal(err)
	}
	tool := api.Tool{ID: "tool-1", Kind: "image", Name: "Image", Enabled: true, CapabilityJSON: `{"capability":"image"}`}
	saved, err := mod.SaveTool(ctx, policyPrincipal(), tool)
	if err != nil || saved.ID != "tool-1" || f.store.writes != 1 || f.audit.calls != 1 {
		t.Fatalf("saved=%+v err=%v writes=%d audit=%d", saved, err, f.store.writes, f.audit.calls)
	}

	// Admin writes need the global switch only, not a media-kind switch.
	f.features.values[policysettingsapi.KeyWorkbenchImageEnabled] = false
	f.features.values[policysettingsapi.KeyWorkbenchVideoEnabled] = false
	if _, err := mod.SaveTool(ctx, policyPrincipal(), tool); err != nil {
		t.Fatalf("admin save with media switches disabled: %v", err)
	}
	if f.store.writes != 2 || f.audit.calls != 2 {
		t.Fatalf("admin save writes=%d audit=%d", f.store.writes, f.audit.calls)
	}

	f.features.values[policysettingsapi.KeyWorkbenchEnabled] = false
	if _, err := mod.SaveTool(ctx, policyPrincipal(), tool); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled global switch save err=%v", err)
	}
	if err := mod.DeleteTool(ctx, policyPrincipal(), "tool-1"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled global switch delete err=%v", err)
	}
	if f.store.writes != 2 || f.audit.calls != 2 {
		t.Fatalf("disabled admin writes persisted: writes=%d audit=%d", f.store.writes, f.audit.calls)
	}

	f.features.values[policysettingsapi.KeyWorkbenchEnabled] = true
	f.features.errs[policysettingsapi.KeyWorkbenchEnabled] = errors.New("settings unavailable")
	if _, err := mod.SaveTool(ctx, policyPrincipal(), tool); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("unavailable global switch save err=%v", err)
	}
	if f.store.writes != 2 || f.audit.calls != 2 {
		t.Fatalf("unavailable admin writes persisted: writes=%d audit=%d", f.store.writes, f.audit.calls)
	}
	delete(f.features.errs, policysettingsapi.KeyWorkbenchEnabled)

	f.access.allow = false
	if _, err := mod.SaveTool(ctx, policyPrincipal(), tool); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("non-admin save err=%v", err)
	}
	if f.store.writes != 2 || f.audit.calls != 2 {
		t.Fatalf("non-admin writes persisted: writes=%d audit=%d", f.store.writes, f.audit.calls)
	}
}
