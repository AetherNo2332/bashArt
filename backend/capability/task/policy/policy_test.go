package policy

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/capability/task/policy/internal"
)

type fakeStore struct {
	policy     api.TaskPolicy
	rev        int64
	loadErr    error
	saveErr    error
	resetErr   error
	loadCalls  int
	saveCalls  int
	resetCalls int
	saved      api.TaskPolicy
	savedActor string
	savedRev   int64
}

func (f *fakeStore) Load(context.Context) (api.TaskPolicy, int64, error) {
	f.loadCalls++
	if f.loadErr != nil {
		return api.TaskPolicy{}, 0, f.loadErr
	}
	return f.policy, f.rev, nil
}

func (f *fakeStore) Save(_ context.Context, actorID string, policy api.TaskPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.saved = policy
	f.savedActor = actorID
	f.savedRev = expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.rev = expectedRevision + 1
	return f.rev, nil
}

func (f *fakeStore) Reset(_ context.Context, _ string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = internal.DefaultPolicy()
	f.rev = expectedRevision + 1
	return f.rev, nil
}

// TestDefaultPolicyMatchesLegacyCaliber pins the built-in defaults to the
// legacy policy defaults for the task group: worker concurrency 8, active task
// limit 5, image/text/audio 8 minutes, video 60 minutes, default 10 minutes.
func TestDefaultPolicyMatchesLegacyCaliber(t *testing.T) {
	if api.KeyTaskPolicy != "task.policy" {
		t.Fatalf("policy key = %q, want task.policy", api.KeyTaskPolicy)
	}
	policy := DefaultPolicy()
	want := api.TaskPolicy{
		WorkerConcurrency:     8,
		ActiveTaskLimit:       5,
		ImageTimeoutMinutes:   8,
		TextTimeoutMinutes:    8,
		AudioTimeoutMinutes:   8,
		VideoTimeoutMinutes:   60,
		DefaultTimeoutMinutes: 10,
	}
	if policy != want {
		t.Fatalf("default policy = %+v, want %+v", policy, want)
	}
	if policy != internal.DefaultPolicy() {
		t.Fatalf("facade default drifted from internal default")
	}
}

// TestTaskPolicyJSONShape pins the snake_case wire shape of the document.
func TestTaskPolicyJSONShape(t *testing.T) {
	encoded, err := json.Marshal(DefaultPolicy())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"worker_concurrency":8,"active_task_limit":5,"image_timeout_minutes":8,"text_timeout_minutes":8,"audio_timeout_minutes":8,"video_timeout_minutes":60,"default_timeout_minutes":10}`
	if string(encoded) != want {
		t.Fatalf("json = %s, want %s", encoded, want)
	}
	var decoded api.TaskPolicy
	if err := json.Unmarshal([]byte(want), &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded != DefaultPolicy() {
		t.Fatalf("round trip = %+v, want %+v", decoded, DefaultPolicy())
	}
}

// TestValidateBoundaries pins range validation: a zero leaf is absent and
// accepted, in-range leaves pass, and negative, over-ceiling or below-floor
// leaves are rejected with ErrInvalidPolicy.
func TestValidateBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		policy  api.TaskPolicy
		wantErr bool
	}{
		{"all zero is absent", api.TaskPolicy{}, false},
		{"defaults are valid", internal.DefaultPolicy(), false},
		{"minima", api.TaskPolicy{
			WorkerConcurrency: 1, ActiveTaskLimit: 1,
			ImageTimeoutMinutes: 1, TextTimeoutMinutes: 1, AudioTimeoutMinutes: 1,
			VideoTimeoutMinutes: 5, DefaultTimeoutMinutes: 1,
		}, false},
		{"maxima", api.TaskPolicy{
			WorkerConcurrency: 999, ActiveTaskLimit: 999,
			ImageTimeoutMinutes: 9999, TextTimeoutMinutes: 9999, AudioTimeoutMinutes: 9999,
			VideoTimeoutMinutes: 9999, DefaultTimeoutMinutes: 9999,
		}, false},
		{"worker concurrency negative", api.TaskPolicy{WorkerConcurrency: -1}, true},
		{"worker concurrency over ceiling", api.TaskPolicy{WorkerConcurrency: 1000}, true},
		{"active task limit negative", api.TaskPolicy{ActiveTaskLimit: -1}, true},
		{"active task limit over ceiling", api.TaskPolicy{ActiveTaskLimit: 1000}, true},
		{"image timeout negative", api.TaskPolicy{ImageTimeoutMinutes: -1}, true},
		{"image timeout over ceiling", api.TaskPolicy{ImageTimeoutMinutes: 10000}, true},
		{"text timeout over ceiling", api.TaskPolicy{TextTimeoutMinutes: 10000}, true},
		{"audio timeout negative", api.TaskPolicy{AudioTimeoutMinutes: -2}, true},
		{"video timeout below safety floor", api.TaskPolicy{VideoTimeoutMinutes: 4}, true},
		{"video timeout at floor", api.TaskPolicy{VideoTimeoutMinutes: 5}, false},
		{"video timeout over ceiling", api.TaskPolicy{VideoTimeoutMinutes: 10000}, true},
		{"default timeout over ceiling", api.TaskPolicy{DefaultTimeoutMinutes: 10000}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := internal.Validate(tc.policy)
			if tc.wantErr {
				if !errors.Is(err, api.ErrInvalidPolicy) {
					t.Fatalf("err = %v, want ErrInvalidPolicy", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}
}

// TestNormalizeFallsBackPerLeaf proves absent and out-of-range leaves fall back
// to the built-in defaults while valid leaves keep their configured value; a
// sub-floor video bound is lifted to the 5 minute safety floor.
func TestNormalizeFallsBackPerLeaf(t *testing.T) {
	defaults := internal.DefaultPolicy()

	if got := internal.Normalize(api.TaskPolicy{}); got != defaults {
		t.Fatalf("all-zero normalize = %+v, want %+v", got, defaults)
	}

	got := internal.Normalize(api.TaskPolicy{
		WorkerConcurrency:     12,
		ActiveTaskLimit:       0,
		ImageTimeoutMinutes:   20,
		TextTimeoutMinutes:    -3,
		AudioTimeoutMinutes:   7,
		VideoTimeoutMinutes:   3,
		DefaultTimeoutMinutes: 10000,
	})
	want := api.TaskPolicy{
		WorkerConcurrency:     12,
		ActiveTaskLimit:       5,
		ImageTimeoutMinutes:   20,
		TextTimeoutMinutes:    8,
		AudioTimeoutMinutes:   7,
		VideoTimeoutMinutes:   5,
		DefaultTimeoutMinutes: 10,
	}
	if got != want {
		t.Fatalf("normalize = %+v, want %+v", got, want)
	}

	over := internal.Normalize(api.TaskPolicy{WorkerConcurrency: 1000, ActiveTaskLimit: 1000, VideoTimeoutMinutes: 10000})
	if over.WorkerConcurrency != defaults.WorkerConcurrency || over.ActiveTaskLimit != defaults.ActiveTaskLimit ||
		over.VideoTimeoutMinutes != defaults.VideoTimeoutMinutes {
		t.Fatalf("over-ceiling normalize = %+v, want defaults", over)
	}
}

// TestExecutionTimeoutByTaskType mirrors the legacy ExecutionTimeoutWithPolicy
// selection: video (canvas_video / video_) with a 5 minute safety floor, then
// image, audio, text and the default bound for every other task type.
func TestExecutionTimeoutByTaskType(t *testing.T) {
	custom := api.TaskPolicy{
		ImageTimeoutMinutes:   11,
		TextTimeoutMinutes:    12,
		AudioTimeoutMinutes:   13,
		VideoTimeoutMinutes:   45,
		DefaultTimeoutMinutes: 14,
	}
	cases := []struct {
		name     string
		policy   api.TaskPolicy
		taskType string
		want     time.Duration
	}{
		{"canvas_video", custom, "canvas_video", 45 * time.Minute},
		{"video prefix", custom, "video_generate", 45 * time.Minute},
		{"video uppercase", custom, "CANVAS_VIDEO_HD", 45 * time.Minute},
		{"canvas_image", custom, "canvas_image", 11 * time.Minute},
		{"image prefix", custom, "image_edit", 11 * time.Minute},
		{"canvas_audio", custom, "canvas_audio", 13 * time.Minute},
		{"audio prefix", custom, "audio_tts", 13 * time.Minute},
		{"canvas_text", custom, "canvas_text", 12 * time.Minute},
		{"text prefix", custom, "text_chat", 12 * time.Minute},
		{"unknown type uses default", custom, "timeline_render", 14 * time.Minute},
		{"agent run uses default", custom, "agent_run", 14 * time.Minute},
		{"empty type uses default", custom, "", 14 * time.Minute},
		{"video floor lifts sub-floor bound", api.TaskPolicy{VideoTimeoutMinutes: 2}, "canvas_video", 5 * time.Minute},
		{"video floor lifts configured floor", api.TaskPolicy{VideoTimeoutMinutes: 4}, "video_x", 5 * time.Minute},
		{"video absent falls to default", api.TaskPolicy{}, "canvas_video", 60 * time.Minute},
		{"video over ceiling falls to default", api.TaskPolicy{VideoTimeoutMinutes: 10000}, "canvas_video", 60 * time.Minute},
		{"image absent falls to default", api.TaskPolicy{}, "canvas_image", 8 * time.Minute},
		{"default absent falls to default", api.TaskPolicy{}, "timeline_render", 10 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := internal.ExecutionTimeout(tc.policy, tc.taskType); got != tc.want {
				t.Fatalf("timeout(%q) = %v, want %v", tc.taskType, got, tc.want)
			}
		})
	}
}

// TestFacadeNilStoreServesDefaults proves the un-injected fallback behaves like
// the built-in default policy through the facade.
func TestFacadeNilStoreServesDefaults(t *testing.T) {
	facade, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	policy, revision, err := facade.Policy(ctx)
	if err != nil || revision != 0 {
		t.Fatalf("policy = (%+v, %d, %v)", policy, revision, err)
	}
	if policy != internal.DefaultPolicy() {
		t.Fatalf("policy = %+v, want defaults", policy)
	}
	if v, err := facade.WorkerConcurrency(ctx); err != nil || v != 8 {
		t.Fatalf("worker concurrency = (%d, %v), want 8", v, err)
	}
	if v, err := facade.ActiveTaskLimit(ctx); err != nil || v != 5 {
		t.Fatalf("active task limit = (%d, %v), want 5", v, err)
	}
	if d, err := facade.ExecutionTimeout(ctx, "canvas_image"); err != nil || d != 8*time.Minute {
		t.Fatalf("image timeout = (%v, %v), want 8m", d, err)
	}
	if _, err := facade.SavePolicy(ctx, "admin-1", policy, 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("save nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
	if _, err := facade.ResetPolicy(ctx, "admin-1", 0); !errors.Is(err, api.ErrPolicyStoreUnavailable) {
		t.Fatalf("reset nil store = %v, want ErrPolicyStoreUnavailable", err)
	}
}

// TestFacadeSaveValidatesThenNormalizes proves an invalid document is refused
// before the store is touched and a partial valid document is normalized
// before it is persisted with the caller's actor and expected revision.
func TestFacadeSaveValidatesThenNormalizes(t *testing.T) {
	store := &fakeStore{rev: 3}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()

	if _, err := facade.SavePolicy(ctx, "admin-1", api.TaskPolicy{VideoTimeoutMinutes: 3}, 3); !errors.Is(err, api.ErrInvalidPolicy) {
		t.Fatalf("invalid save = %v, want ErrInvalidPolicy", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("invalid policy reached the store")
	}

	rev, err := facade.SavePolicy(ctx, "admin-1", api.TaskPolicy{WorkerConcurrency: 12}, 3)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if rev != 4 || store.savedRev != 3 || store.savedActor != "admin-1" {
		t.Fatalf("rev=%d expected=%d actor=%q", rev, store.savedRev, store.savedActor)
	}
	want := internal.DefaultPolicy()
	want.WorkerConcurrency = 12
	if store.saved != want {
		t.Fatalf("persisted = %+v, want %+v", store.saved, want)
	}
}

// TestFacadeEvaluatesStoredPolicy proves the facade evaluates the injected
// document, falls back to defaults on a load failure and normalizes an invalid
// stored document leaf by leaf.
func TestFacadeEvaluatesStoredPolicy(t *testing.T) {
	ctx := context.Background()

	store := &fakeStore{policy: api.TaskPolicy{
		WorkerConcurrency:   16,
		ActiveTaskLimit:     9,
		ImageTimeoutMinutes: 4,
		VideoTimeoutMinutes: 30,
	}, rev: 7}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	policy, rev, err := facade.Policy(ctx)
	if err != nil || rev != 7 {
		t.Fatalf("policy = (%+v, %d, %v)", policy, rev, err)
	}
	if policy.TextTimeoutMinutes != 8 || policy.AudioTimeoutMinutes != 8 || policy.DefaultTimeoutMinutes != 10 {
		t.Fatalf("absent leaves were not defaulted: %+v", policy)
	}
	if v, err := facade.WorkerConcurrency(ctx); err != nil || v != 16 {
		t.Fatalf("worker concurrency = (%d, %v), want 16", v, err)
	}
	if v, err := facade.ActiveTaskLimit(ctx); err != nil || v != 9 {
		t.Fatalf("active task limit = (%d, %v), want 9", v, err)
	}
	if d, err := facade.ExecutionTimeout(ctx, "canvas_image"); err != nil || d != 4*time.Minute {
		t.Fatalf("image timeout = (%v, %v), want 4m", d, err)
	}
	if d, err := facade.ExecutionTimeout(ctx, "canvas_video"); err != nil || d != 30*time.Minute {
		t.Fatalf("video timeout = (%v, %v), want 30m", d, err)
	}

	store.loadErr = errors.New("store down")
	policy, rev, err = facade.Policy(ctx)
	if err != nil || rev != 0 || policy != internal.DefaultPolicy() {
		t.Fatalf("load failure policy = (%+v, %d, %v), want defaults at rev 0", policy, rev, err)
	}

	store.loadErr = nil
	store.policy = api.TaskPolicy{WorkerConcurrency: -5, VideoTimeoutMinutes: 2, ImageTimeoutMinutes: 10000}
	if v, err := facade.WorkerConcurrency(ctx); err != nil || v != 8 {
		t.Fatalf("invalid stored concurrency = (%d, %v), want default 8", v, err)
	}
	if d, err := facade.ExecutionTimeout(ctx, "canvas_video"); err != nil || d != 5*time.Minute {
		t.Fatalf("sub-floor stored video = (%v, %v), want 5m floor", d, err)
	}
	if d, err := facade.ExecutionTimeout(ctx, "canvas_image"); err != nil || d != 8*time.Minute {
		t.Fatalf("over-ceiling stored image = (%v, %v), want default 8m", d, err)
	}
}

// TestFacadeResetForwardsToStore proves reset restores through the injected
// store and reports its error unchanged.
func TestFacadeResetForwardsToStore(t *testing.T) {
	store := &fakeStore{policy: api.TaskPolicy{WorkerConcurrency: 20}, rev: 2}
	facade, err := New(Deps{Store: store})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	rev, err := facade.ResetPolicy(context.Background(), "admin-1", 2)
	if err != nil || rev != 3 || store.resetCalls != 1 {
		t.Fatalf("reset = (%d, %v) calls=%d", rev, err, store.resetCalls)
	}
	policy, _, err := facade.Policy(context.Background())
	if err != nil || policy != internal.DefaultPolicy() {
		t.Fatalf("policy after reset = (%+v, %v), want defaults", policy, err)
	}
	store.resetErr = errors.New("reset failed")
	if _, err := facade.ResetPolicy(context.Background(), "admin-1", 3); err == nil {
		t.Fatal("reset error was swallowed")
	}
}
