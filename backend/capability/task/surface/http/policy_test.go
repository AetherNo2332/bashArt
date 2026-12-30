package http

// Administrator task-policy HTTP contract: GET/PUT on /admin/policy and POST on
// /admin/policy/reset. The tests pin the wire shape, the CAS conflict and
// validation mapping, the auth-first 401/403 admin gate and the forwarded actor.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
)

type fakePolicyAdmin struct {
	policy   api.TaskPolicy
	revision int64

	getCalls   int
	saveCalls  int
	resetCalls int

	getErr   error
	saveErr  error
	resetErr error

	lastSaveActor     string
	lastSavePolicy    api.TaskPolicy
	lastSaveExpected  int64
	lastResetActor    string
	lastResetExpected int64
}

func (f *fakePolicyAdmin) GetTaskPolicy(context.Context) (api.TaskPolicy, int64, error) {
	f.getCalls++
	if f.getErr != nil {
		return api.TaskPolicy{}, 0, f.getErr
	}
	return f.policy, f.revision, nil
}

func (f *fakePolicyAdmin) SaveTaskPolicy(_ context.Context, actorID string, policy api.TaskPolicy, expectedRevision int64) (int64, error) {
	f.saveCalls++
	f.lastSaveActor, f.lastSavePolicy, f.lastSaveExpected = actorID, policy, expectedRevision
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	f.policy = policy
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func (f *fakePolicyAdmin) ResetTaskPolicy(_ context.Context, actorID string, expectedRevision int64) (int64, error) {
	f.resetCalls++
	f.lastResetActor, f.lastResetExpected = actorID, expectedRevision
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	f.policy = defaultTaskPolicy()
	f.revision = expectedRevision + 1
	return f.revision, nil
}

func defaultTaskPolicy() api.TaskPolicy {
	return api.TaskPolicy{
		WorkerConcurrency:     api.DefaultWorkerConcurrency,
		ActiveTaskLimit:       api.DefaultActiveTaskLimit,
		ImageTimeoutMinutes:   api.DefaultImageTimeoutMinutes,
		TextTimeoutMinutes:    api.DefaultTextTimeoutMinutes,
		AudioTimeoutMinutes:   api.DefaultAudioTimeoutMinutes,
		VideoTimeoutMinutes:   api.DefaultVideoTimeoutMinutes,
		DefaultTimeoutMinutes: api.DefaultDefaultTimeoutMinutes,
	}
}

func newPolicyHandler(t *testing.T, tasks *fakeTasks, policy api.TaskPolicyAdmin, caller, actor string, actorErr error) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Tasks: tasks,
		UserID: func(*http.Request) (string, bool) {
			if caller == "" {
				return "", false
			}
			return caller, true
		},
		AdminTasks: tasks,
		AdminActor: func(*http.Request) (string, error) { return actor, actorErr },
		Policy:     policy,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestAdminPolicy_RequiresAuthenticationThenAdministrator(t *testing.T) {
	endpoints := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, "/admin/policy", ""},
		{http.MethodPut, "/admin/policy", `{"policy":{"worker_concurrency":12},"expected_revision":0}`},
		{http.MethodPost, "/admin/policy/reset", `{"expected_revision":0}`},
	}

	t.Run("anonymous is 401 before authorization", func(t *testing.T) {
		for _, ep := range endpoints {
			spy := &fakePolicyAdmin{}
			handler := newPolicyHandler(t, &fakeTasks{}, spy, "", "admin-1", nil)
			rec := serve(handler, ep.method, ep.target, ep.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s status=%d want=401 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.unauthenticated" {
				t.Fatalf("%s %s code=%q want=task.unauthenticated", ep.method, ep.target, env.Code)
			}
			if spy.getCalls+spy.saveCalls+spy.resetCalls != 0 {
				t.Fatalf("%s %s reached the policy port: get=%d save=%d reset=%d", ep.method, ep.target,
					spy.getCalls, spy.saveCalls, spy.resetCalls)
			}
		}
	})

	t.Run("signed-in non-administrator is 403", func(t *testing.T) {
		for _, ep := range endpoints {
			spy := &fakePolicyAdmin{}
			handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "", errors.New("not an administrator"))
			rec := serve(handler, ep.method, ep.target, ep.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s status=%d want=403 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
			}
			if env := decodeError(t, rec); env.Code != "task.forbidden" {
				t.Fatalf("%s %s code=%q want=task.forbidden", ep.method, ep.target, env.Code)
			}
			if spy.getCalls+spy.saveCalls+spy.resetCalls != 0 {
				t.Fatalf("%s %s reached the policy port: get=%d save=%d reset=%d", ep.method, ep.target,
					spy.getCalls, spy.saveCalls, spy.resetCalls)
			}
		}
	})

	t.Run("blank actor is 403", func(t *testing.T) {
		for _, ep := range endpoints {
			spy := &fakePolicyAdmin{}
			handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "   ", nil)
			rec := serve(handler, ep.method, ep.target, ep.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s status=%d want=403 body=%s", ep.method, ep.target, rec.Code, rec.Body.String())
			}
			if spy.getCalls+spy.saveCalls+spy.resetCalls != 0 {
				t.Fatalf("%s %s reached the policy port", ep.method, ep.target)
			}
		}
	})
}

func TestAdminPolicy_GetDefaultAndExistingRow(t *testing.T) {
	t.Run("missing row returns defaults at revision 0", func(t *testing.T) {
		spy := &fakePolicyAdmin{policy: defaultTaskPolicy(), revision: 0}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodGet, "/admin/policy", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		var envelope struct {
			Policy   map[string]int `json:"policy"`
			Revision int64          `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode GET body: %v", err)
		}
		if envelope.Revision != 0 {
			t.Fatalf("revision=%d want=0", envelope.Revision)
		}
		want := map[string]int{
			"worker_concurrency":      api.DefaultWorkerConcurrency,
			"active_task_limit":       api.DefaultActiveTaskLimit,
			"image_timeout_minutes":   api.DefaultImageTimeoutMinutes,
			"text_timeout_minutes":    api.DefaultTextTimeoutMinutes,
			"audio_timeout_minutes":   api.DefaultAudioTimeoutMinutes,
			"video_timeout_minutes":   api.DefaultVideoTimeoutMinutes,
			"default_timeout_minutes": api.DefaultDefaultTimeoutMinutes,
		}
		for key, value := range want {
			got, ok := envelope.Policy[key]
			if !ok {
				t.Fatalf("policy missing %q: %+v", key, envelope.Policy)
			}
			if got != value {
				t.Fatalf("policy[%q]=%d want=%d", key, got, value)
			}
		}
		if spy.getCalls != 1 {
			t.Fatalf("getCalls=%d want=1", spy.getCalls)
		}
	})

	t.Run("stored row projects values and revision", func(t *testing.T) {
		spy := &fakePolicyAdmin{
			policy: api.TaskPolicy{
				WorkerConcurrency:     12,
				ActiveTaskLimit:       7,
				ImageTimeoutMinutes:   20,
				TextTimeoutMinutes:    15,
				AudioTimeoutMinutes:   11,
				VideoTimeoutMinutes:   45,
				DefaultTimeoutMinutes: 9,
			},
			revision: 3,
		}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodGet, "/admin/policy/", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		var envelope struct {
			Policy   api.TaskPolicy `json:"policy"`
			Revision int64          `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode GET body: %v", err)
		}
		if envelope.Revision != 3 {
			t.Fatalf("revision=%d want=3", envelope.Revision)
		}
		if envelope.Policy != spy.policy {
			t.Fatalf("policy=%+v want=%+v", envelope.Policy, spy.policy)
		}
	})
}

func TestAdminPolicy_PutSuccessConflictInvalid(t *testing.T) {
	body := `{"policy":{"worker_concurrency":12,"active_task_limit":6,"image_timeout_minutes":10,"video_timeout_minutes":30},"expected_revision":3}`

	t.Run("success returns stored policy and new revision", func(t *testing.T) {
		spy := &fakePolicyAdmin{policy: defaultTaskPolicy(), revision: 3}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPut, "/admin/policy", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.saveCalls != 1 || spy.lastSaveActor != "admin-1" || spy.lastSaveExpected != 3 {
			t.Fatalf("save args = calls=%d actor=%q expected=%d", spy.saveCalls, spy.lastSaveActor, spy.lastSaveExpected)
		}
		want := api.TaskPolicy{
			WorkerConcurrency:   12,
			ActiveTaskLimit:     6,
			ImageTimeoutMinutes: 10,
			VideoTimeoutMinutes: 30,
		}
		if spy.lastSavePolicy != want {
			t.Fatalf("forwarded policy=%+v want=%+v", spy.lastSavePolicy, want)
		}
		var resp struct {
			Policy   api.TaskPolicy `json:"policy"`
			Revision int64          `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode PUT body: %v", err)
		}
		if resp.Revision != 4 {
			t.Fatalf("revision=%d want=4", resp.Revision)
		}
		if resp.Policy != want {
			t.Fatalf("response policy=%+v want=%+v", resp.Policy, want)
		}
	})

	t.Run("invalid policy is 400", func(t *testing.T) {
		spy := &fakePolicyAdmin{saveErr: fmt.Errorf("%w: video_timeout_minutes must be in [5, 9999]", api.ErrInvalidPolicy)}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPut, "/admin/policy", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want=400 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.invalid_policy" {
			t.Fatalf("code=%q want=task.invalid_policy", env.Code)
		}
	})

	t.Run("stale CAS is 409", func(t *testing.T) {
		spy := &fakePolicyAdmin{saveErr: errclass.Wrap(errclass.ClassConflict, "policysettings.conflict", "setting revision conflict", errors.New("stale"))}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPut, "/admin/policy", body)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status=%d want=409 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.revision_conflict" {
			t.Fatalf("code=%q want=task.revision_conflict", env.Code)
		}
	})

	t.Run("task revision sentinel is 409", func(t *testing.T) {
		spy := &fakePolicyAdmin{saveErr: api.ErrRevisionConflict}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPut, "/admin/policy", body)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status=%d want=409 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.revision_conflict" {
			t.Fatalf("code=%q want=task.revision_conflict", env.Code)
		}
	})

	t.Run("malformed body is 400 before the capability", func(t *testing.T) {
		cases := []string{
			`{`,
			`{"policy":{},"expected_revision":0} {}`,
			`{"policy":{},"expected_revision":0,"extra":1}`,
			"",
		}
		for _, raw := range cases {
			spy := &fakePolicyAdmin{}
			handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
			rec := serve(handler, http.MethodPut, "/admin/policy", raw)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body %q status=%d want=400", raw, rec.Code)
			}
			if env := decodeError(t, rec); env.Code != "task.body" {
				t.Fatalf("body %q code=%q want=task.body", raw, env.Code)
			}
			if spy.saveCalls != 0 {
				t.Fatalf("body %q reached SaveTaskPolicy", raw)
			}
		}
	})
}

func TestAdminPolicy_Reset(t *testing.T) {
	t.Run("explicit expected revision restores defaults", func(t *testing.T) {
		spy := &fakePolicyAdmin{policy: api.TaskPolicy{WorkerConcurrency: 20}, revision: 2}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPost, "/admin/policy/reset", `{"expected_revision":2}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.resetCalls != 1 || spy.lastResetActor != "admin-1" || spy.lastResetExpected != 2 {
			t.Fatalf("reset args = calls=%d actor=%q expected=%d", spy.resetCalls, spy.lastResetActor, spy.lastResetExpected)
		}
		var resp struct {
			Policy   api.TaskPolicy `json:"policy"`
			Revision int64          `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode reset body: %v", err)
		}
		if resp.Revision != 3 {
			t.Fatalf("revision=%d want=3", resp.Revision)
		}
		if resp.Policy != defaultTaskPolicy() {
			t.Fatalf("policy=%+v want defaults", resp.Policy)
		}
	})

	t.Run("empty body defaults expected revision to 0", func(t *testing.T) {
		spy := &fakePolicyAdmin{policy: defaultTaskPolicy(), revision: 0}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPost, "/admin/policy/reset", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d want=200 body=%s", rec.Code, rec.Body.String())
		}
		if spy.lastResetActor != "admin-1" || spy.lastResetExpected != 0 {
			t.Fatalf("reset args = actor=%q expected=%d", spy.lastResetActor, spy.lastResetExpected)
		}
	})

	t.Run("stale CAS is 409", func(t *testing.T) {
		spy := &fakePolicyAdmin{resetErr: api.ErrRevisionConflict}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPost, "/admin/policy/reset", `{"expected_revision":1}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status=%d want=409 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.revision_conflict" {
			t.Fatalf("code=%q want=task.revision_conflict", env.Code)
		}
		if spy.lastResetActor != "admin-1" || spy.lastResetExpected != 1 {
			t.Fatalf("reset args = actor=%q expected=%d", spy.lastResetActor, spy.lastResetExpected)
		}
	})

	t.Run("malformed body is 400 before the capability", func(t *testing.T) {
		spy := &fakePolicyAdmin{}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodPost, "/admin/policy/reset", `{"expected_revision":`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status=%d want=400 body=%s", rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.body" {
			t.Fatalf("code=%q want=task.body", env.Code)
		}
		if spy.resetCalls != 0 {
			t.Fatalf("malformed body reached ResetTaskPolicy")
		}
	})
}

func TestAdminPolicy_MethodNotAllowed(t *testing.T) {
	cases := []struct {
		method string
		target string
		allow  string
	}{
		{http.MethodPost, "/admin/policy", "GET, PUT"},
		{http.MethodDelete, "/admin/policy", "GET, PUT"},
		{http.MethodGet, "/admin/policy/reset", "POST"},
		{http.MethodPut, "/admin/policy/reset", "POST"},
	}
	for _, tc := range cases {
		spy := &fakePolicyAdmin{}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, tc.method, tc.target, "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s status=%d want=405 body=%s", tc.method, tc.target, rec.Code, rec.Body.String())
		}
		if allow := rec.Header().Get("Allow"); allow != tc.allow {
			t.Fatalf("%s %s Allow=%q want=%q", tc.method, tc.target, allow, tc.allow)
		}
		if env := decodeError(t, rec); env.Code != "task.method" {
			t.Fatalf("%s %s code=%q want=task.method", tc.method, tc.target, env.Code)
		}
		if spy.getCalls+spy.saveCalls+spy.resetCalls != 0 {
			t.Fatalf("%s %s reached the policy port", tc.method, tc.target)
		}
	}
}

func TestAdminPolicy_UnwiredFailsClosed(t *testing.T) {
	cases := []struct {
		method string
		target string
		body   string
	}{
		{http.MethodGet, "/admin/policy", ""},
		{http.MethodPut, "/admin/policy", `{"policy":{},"expected_revision":0}`},
		{http.MethodPost, "/admin/policy/reset", `{"expected_revision":0}`},
	}
	for _, tc := range cases {
		handler := newPolicyHandler(t, &fakeTasks{}, nil, "user-1", "admin-1", nil)
		rec := serve(handler, tc.method, tc.target, tc.body)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s status=%d want=503 body=%s", tc.method, tc.target, rec.Code, rec.Body.String())
		}
		if env := decodeError(t, rec); env.Code != "task.unavailable" {
			t.Fatalf("%s %s code=%q want=task.unavailable", tc.method, tc.target, env.Code)
		}
	}
}

func TestAdminPolicy_ClassifiesPolicyErrors(t *testing.T) {
	body := `{"policy":{"worker_concurrency":12},"expected_revision":0}`
	cases := []struct {
		name       string
		err        error
		status     int
		code       string
		leakMarker string
	}{
		{"invalid policy", fmt.Errorf("%w: worker_concurrency must be in [1, 999]", api.ErrInvalidPolicy), http.StatusBadRequest, "task.invalid_policy", ""},
		{"revision conflict", api.ErrRevisionConflict, http.StatusConflict, "task.revision_conflict", ""},
		{"store unavailable", api.ErrPolicyStoreUnavailable, http.StatusServiceUnavailable, "task.unavailable", ""},
		{"internal", errors.New("driver exploded"), http.StatusInternalServerError, "task.internal", "driver exploded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &fakePolicyAdmin{saveErr: tc.err}
			handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
			rec := serve(handler, http.MethodPut, "/admin/policy", body)
			if rec.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			env := decodeError(t, rec)
			if env.Code != tc.code {
				t.Fatalf("code=%q want=%q", env.Code, tc.code)
			}
			if tc.leakMarker != "" && strings.Contains(env.Message, tc.leakMarker) {
				t.Fatalf("internal error detail leaked: %q", env.Message)
			}
		})
	}

	t.Run("GET store unavailable", func(t *testing.T) {
		spy := &fakePolicyAdmin{getErr: api.ErrPolicyStoreUnavailable}
		handler := newPolicyHandler(t, &fakeTasks{}, spy, "user-1", "admin-1", nil)
		rec := serve(handler, http.MethodGet, "/admin/policy", "")
		if rec.Code != http.StatusServiceUnavailable || decodeError(t, rec).Code != "task.unavailable" {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}
