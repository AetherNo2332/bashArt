package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bashart/backend/capability/observability/api"
)

// fakeReader serves the configured snapshot and records how often it was read.
type fakeReader struct {
	snapshot api.ObservabilitySnapshot
	err      error
	calls    int
}

func (f *fakeReader) ProcessSnapshot() api.ProcessSnapshot { return f.snapshot.ProcessSnapshot }

func (f *fakeReader) Snapshot(context.Context) (api.ObservabilitySnapshot, error) {
	f.calls++
	if f.err != nil {
		return api.ObservabilitySnapshot{}, f.err
	}
	return f.snapshot, nil
}

func sampleSnapshot() api.ObservabilitySnapshot {
	collected := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	return api.ObservabilitySnapshot{
		ProcessSnapshot: api.ProcessSnapshot{
			CollectedAt: collected,
			Process:     api.ProcessRuntime{UptimeSeconds: 3600, GoVersion: "go1.26", Goroutines: 12},
			Build:       api.BuildSummary{Version: "v1", Revision: "abc", BuildTime: "2026-12-24T09:00:00Z", DatabaseDriver: "sqlite"},
		},
		Status:   api.StatusHealthy,
		Database: api.DatabaseStats{Connected: true, MaxOpenConnections: 20, InUse: 3},
		Redis: api.RedisStats{
			Configured: true, Connected: true, Keys: 42, Version: "7.2.4", HitRatePercent: 75,
			Pool: api.RedisPoolStats{TotalConns: 6, IdleConns: 2, Hits: 120, Misses: 8, Timeouts: 1},
		},
	}
}

func newTestHandler(t *testing.T, reader api.SnapshotReader) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Snapshots: reader,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func serve(handler *Handler, method, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
	return body
}

func TestSnapshotRoute_ServesEveryAxis(t *testing.T) {
	reader := &fakeReader{snapshot: sampleSnapshot()}
	recorder := serve(newTestHandler(t, reader), http.MethodGet, mountPath)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	body := decodeBody(t, recorder)
	for _, axis := range []string{"collected_at", "process", "build", "status", "database", "redis", "schema"} {
		if _, ok := body[axis]; !ok {
			t.Fatalf("body %v lacks the %q axis", body, axis)
		}
	}
	if body["status"] != "healthy" {
		t.Fatalf("status = %v, want healthy", body["status"])
	}
	database, _ := body["database"].(map[string]any)
	if database["connected"] != true {
		t.Fatalf("database.connected = %v, want true", database["connected"])
	}
	redis, _ := body["redis"].(map[string]any)
	if redis["configured"] != true || redis["connected"] != true || redis["keys"] != float64(42) {
		t.Fatalf("redis = %+v, want configured/connected/keys", redis)
	}
	pool, ok := redis["pool"].(map[string]any)
	if !ok {
		t.Fatalf("redis = %+v, want a pool object", redis)
	}
	// Every pool counter keeps its explicit snake_case tag and its numeric wire
	// shape, including pending_requests = 0: the tag carries no omitempty, so an
	// idle pool is still visible.
	for field, want := range map[string]float64{
		"total_conns": 6, "idle_conns": 2, "pending_requests": 0, "hits": 120, "misses": 8, "timeouts": 1,
	} {
		if pool[field] != want {
			t.Fatalf("redis.pool.%s = %v, want %v", field, pool[field], want)
		}
	}
	if len(pool) != 6 {
		t.Fatalf("redis.pool = %+v, want exactly six counters", pool)
	}
	if reader.calls != 1 {
		t.Fatalf("snapshot reads = %d, want 1", reader.calls)
	}
}

func TestSnapshotRoute_MapsAMissingPortToA503(t *testing.T) {
	reader := &fakeReader{err: api.ErrUnavailable}
	recorder := serve(newTestHandler(t, reader), http.MethodGet, mountPath+"/")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	if code := decodeBody(t, recorder)["code"]; code != "observability.unavailable" {
		t.Fatalf("code = %v, want observability.unavailable", code)
	}
}

func TestSnapshotRoute_KeepsTheCodeOfTheFailingAxis(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"database", api.ErrDatabaseUnavailable, "observability.database.unavailable"},
		{"redis", api.ErrRedisUnavailable, "observability.redis.unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &fakeReader{err: tc.err}
			recorder := serve(newTestHandler(t, reader), http.MethodGet, mountPath)
			if recorder.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503", recorder.Code)
			}
			if code := decodeBody(t, recorder)["code"]; code != tc.code {
				t.Fatalf("code = %v, want %s", code, tc.code)
			}
		})
	}
}

func TestProcessRoute_ServesTheRuntimeWithoutAnyPort(t *testing.T) {
	reader := &fakeReader{snapshot: sampleSnapshot()}
	recorder := serve(newTestHandler(t, reader), http.MethodGet, processPath)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body.String())
	}
	process, ok := decodeBody(t, recorder)["process"].(map[string]any)
	if !ok {
		t.Fatalf("body %s lacks the process axis", recorder.Body.String())
	}
	if process["goroutines"] != float64(12) {
		t.Fatalf("goroutines = %v, want 12", process["goroutines"])
	}
	build, _ := decodeBody(t, recorder)["build"].(map[string]any)
	if build["build_time"] != "2026-12-24T09:00:00Z" {
		t.Fatalf("build.build_time = %v, want the injected build time", build["build_time"])
	}
	if reader.calls != 0 {
		t.Fatalf("the process route must not read the ports, reads = %d", reader.calls)
	}
}

func TestRoutes_RejectEveryNonAdministrator(t *testing.T) {
	reader := &fakeReader{snapshot: sampleSnapshot()}
	for _, authorize := range []func(context.Context, *http.Request) (string, error){
		func(context.Context, *http.Request) (string, error) { return "", errors.New("no session") },
		func(context.Context, *http.Request) (string, error) { return "   ", nil },
	} {
		handler, err := New(Deps{Snapshots: reader, Authorize: authorize})
		if err != nil {
			t.Fatalf("new handler: %v", err)
		}
		for _, path := range []string{mountPath, processPath, "/admin/system/unknown"} {
			recorder := serve(handler, http.MethodGet, path)
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("%s: status = %d, want 403", path, recorder.Code)
			}
			if code := decodeBody(t, recorder)["code"]; code != "observability.forbidden" {
				t.Fatalf("%s: code = %v, want observability.forbidden", path, code)
			}
		}
	}
}

func TestRoutes_AllowOnlyGet(t *testing.T) {
	handler := newTestHandler(t, &fakeReader{snapshot: sampleSnapshot()})
	for _, path := range []string{mountPath, processPath} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			recorder := serve(handler, method, path)
			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s: status = %d, want 405", method, path, recorder.Code)
			}
			if allow := recorder.Header().Get("Allow"); allow != http.MethodGet {
				t.Fatalf("%s %s: Allow = %q, want GET", method, path, allow)
			}
		}
	}
}

func TestRoutes_RejectUnknownPaths(t *testing.T) {
	recorder := serve(newTestHandler(t, &fakeReader{snapshot: sampleSnapshot()}), http.MethodGet, "/admin/system/performance/unknown")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	if code := decodeBody(t, recorder)["code"]; code != "observability.route" {
		t.Fatalf("code = %v, want observability.route", code)
	}
}

func TestNew_RequiresBothDependencies(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("New accepted a dependency statement without a reader")
	}
	if _, err := New(Deps{Snapshots: &fakeReader{}}); err == nil {
		t.Fatal("New accepted a dependency statement without an authorizer")
	}
}
