package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/toolapi"
)

type fakeGuard struct {
	denied map[string]bool
	calls  []toolapi.Call
}
type fakeSearch struct {
	queries []string
	limits  []int
}
type fakeFiles struct {
	read []string
	list []string
}
type fakeHTTP struct {
	urls []string
}
type fakeMemory struct{ data map[string]string }

func (g *fakeGuard) Authorize(_ context.Context, call toolapi.Call) error {
	g.calls = append(g.calls, call)
	if g.denied[call.Caller.UserID] {
		return errors.New("denied by policy detail must not leak")
	}
	return nil
}
func (s *fakeSearch) Search(_ context.Context, query string, limit int) (string, error) {
	s.queries = append(s.queries, query)
	s.limits = append(s.limits, limit)
	return "results:" + query, nil
}
func (f *fakeFiles) Read(_ context.Context, p string) (string, error) {
	f.read = append(f.read, p)
	return "content:" + p, nil
}
func (f *fakeFiles) List(_ context.Context, p string) (string, error) {
	f.list = append(f.list, p)
	return "entries:" + p, nil
}
func (h *fakeHTTP) Fetch(_ context.Context, u string) (int, string, error) {
	h.urls = append(h.urls, u)
	return 200, "ok", nil
}
func (m *fakeMemory) Get(_ context.Context, key string) (string, bool, error) {
	v, ok := m.data[key]
	return v, ok, nil
}
func (m *fakeMemory) Put(_ context.Context, key, value string) error {
	if m.data == nil {
		m.data = map[string]string{}
	}
	m.data[key] = value
	return nil
}

func fullDeps() (Deps, *fakeGuard, *fakeSearch, *fakeFiles, *fakeHTTP, *fakeMemory) {
	g := &fakeGuard{denied: map[string]bool{"blocked": true}}
	s := &fakeSearch{}
	f := &fakeFiles{}
	h := &fakeHTTP{}
	m := &fakeMemory{data: map[string]string{}}
	return Deps{
		Guard: g, Now: func() time.Time { return time.Date(2026, 12, 17, 1, 2, 3, 4, time.UTC) },
		Search: s, Files: f, HTTP: h, HTTPHosts: []string{"example.com"}, Memory: m,
	}, g, s, f, h, m
}

func invokeCall(name string, user string, args string) toolapi.Call {
	return toolapi.Call{
		Name:   toolapi.Name(name),
		Run:    toolapi.RunRef{RunID: "run_01", LeaseID: "lease_01", Surface: "agent", ScopeID: "canvas_01"},
		Caller: toolapi.PrincipalView{UserID: user}, Args: json.RawMessage(args),
	}
}

func toolErrorClass(t *testing.T, err error) toolapi.ErrorClass {
	t.Helper()
	var te *toolapi.Error
	if !errors.As(err, &te) {
		t.Fatalf("want *toolapi.Error, got %T %v", err, err)
	}
	return te.Class
}

func TestToolsOnlyDiscloseEnabledClasses(t *testing.T) {
	all, _, _, _, _, _ := fullDeps()
	t0, err := New(all)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := len(t0.Tools()); got != 7 {
		t.Fatalf("full catalog tools = %d, want 7", got)
	}
	if _, err := New(Deps{Now: func() time.Time { return time.Now() }}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Guard must be required, got %v", err)
	}
	only := Deps{Guard: &fakeGuard{}}
	t1, err := New(only)
	if err != nil {
		t.Fatalf("New minimal: %v", err)
	}
	if len(t1.Tools()) != 0 {
		t.Fatalf("nil capability ports must disclose nothing: %+v", t1.Tools())
	}
	res, err := t1.Invoke(context.Background(), invokeCall(toolSearch, "user_01", `{"query":"x"}`))
	if err == nil || len(res.Content) != 0 {
		t.Fatal("disabled tool must not be invokable")
	}
	if got := toolErrorClass(t, err); got != toolapi.ErrDenied {
		t.Fatalf("disabled class = %v", got)
	}
	if strings.Contains(err.Error(), "search") {
		t.Fatalf("disabled error must not reveal the tool: %v", err)
	}
}

func TestTimeToolAndStrictArguments(t *testing.T) {
	deps, guard, _, _, _, _ := fullDeps()
	toolbox, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := toolbox.Invoke(context.Background(), invokeCall(toolTime, "user_01", `{}`))
	if err != nil {
		t.Fatalf("time: %v", err)
	}
	if len(res.Content) != 1 || !strings.Contains(res.Content[0].Text, "2026-12-17T01:02:03.000000004Z") {
		t.Fatalf("unexpected time content: %+v", res.Content)
	}
	if len(res.Cost) == 0 || res.Cost[0].Ledger != "platform.tools" {
		t.Fatalf("cost record missing: %+v", res.Cost)
	}
	if len(guard.calls) != 1 || guard.calls[0].Caller.UserID != "user_01" {
		t.Fatal("guard did not receive the trusted call")
	}
	if _, err := toolbox.Invoke(context.Background(), invokeCall(toolTime, "user_01", `{"extra":1}`)); toolErrorClass(t, err) != toolapi.ErrInvalid {
		t.Fatalf("unknown arg field must be invalid: %v", err)
	}
	// A call frame without a subject is rejected before dispatch.
	bad := invokeCall(toolTime, "", `{}`)
	if _, err := toolbox.Invoke(context.Background(), bad); !errors.Is(err, toolapi.ErrWire) {
		t.Fatalf("missing caller must fail the call contract: %v", err)
	}
	if guard.denied["blocked"] {
		t.Fatal("unreachable")
	}
	if _, err := toolbox.Invoke(context.Background(), invokeCall(toolTime, "blocked", `{}`)); toolErrorClass(t, err) != toolapi.ErrDenied {
		t.Fatalf("denied guard must stop the call: %v", err)
	} else if strings.Contains(err.Error(), "policy detail") {
		t.Fatal("guard detail must not leak")
	}
}

func TestSearchBounds(t *testing.T) {
	deps, _, search, _, _, _ := fullDeps()
	toolbox, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	res, err := toolbox.Invoke(ctx, invokeCall(toolSearch, "user_01", `{"query":"hello"}`))
	if err != nil || len(res.Content) != 1 || res.Content[0].Text != "results:hello" {
		t.Fatalf("search result: %+v %v", res, err)
	}
	if len(search.limits) != 1 || search.limits[0] != 5 {
		t.Fatalf("default limit not applied: %+v", search.limits)
	}
	if _, err := toolbox.Invoke(ctx, invokeCall(toolSearch, "user_01", `{"query":"hello","limit":10}`)); err != nil {
		t.Fatalf("limit 10: %v", err)
	}
	for _, args := range []string{
		`{"query":""}`, `{"query":"hello","limit":11}`, `{"query":"hello","limit":-1}`,
		`{"query":"hello","extra":true}`, `{"limit":3}`,
	} {
		if _, err := toolbox.Invoke(ctx, invokeCall(toolSearch, "user_01", args)); toolErrorClass(t, err) != toolapi.ErrInvalid {
			t.Fatalf("args %s: want invalid, got %v", args, err)
		}
	}
	if _, err := toolbox.Invoke(ctx, invokeCall(toolSearch, "user_01", `{"query":"`+strings.Repeat("x", 501)+`"}`)); toolErrorClass(t, err) != toolapi.ErrInvalid {
		t.Fatalf("too long query must be invalid: %v", err)
	}
}

func TestFileAndWorkspacePathsStayInWorkspace(t *testing.T) {
	deps, _, _, files, _, _ := fullDeps()
	toolbox, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	res, err := toolbox.Invoke(ctx, invokeCall(toolFileRead, "user_01", `{"path":"docs/a.txt"}`))
	if err != nil || res.Content[0].Text != "content:docs/a.txt" {
		t.Fatalf("file read: %+v %v", res, err)
	}
	for _, p := range []string{"../secret", "..", "/etc/passwd", `a\\b`, "a/../../b"} {
		if _, err := toolbox.Invoke(ctx, invokeCall(toolFileRead, "user_01", `{"path":"`+p+`"}`)); toolErrorClass(t, err) != toolapi.ErrInvalid {
			t.Fatalf("path %q must be invalid, got %v", p, err)
		}
	}
	res, err = toolbox.Invoke(ctx, invokeCall(toolWorkspace, "user_01", `{}`))
	if err != nil || res.Content[0].Text != "entries:." {
		t.Fatalf("workspace list default: %+v %v", res, err)
	}
	if len(files.read) != 1 || files.read[0] != "docs/a.txt" || len(files.list) != 1 {
		t.Fatalf("ports not called with cleaned path: %+v %+v", files.read, files.list)
	}
}

func TestHTTPHostAllowList(t *testing.T) {
	deps, _, _, _, h, _ := fullDeps()
	toolbox, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if _, err := toolbox.Invoke(ctx, invokeCall(toolHTTPGet, "user_01", `{"url":"https://example.com/a"}`)); err != nil {
		t.Fatalf("allowed host: %v", err)
	}
	if _, err := toolbox.Invoke(ctx, invokeCall(toolHTTPGet, "user_01", `{"url":"https://sub.example.com/a"}`)); err != nil {
		t.Fatalf("allowed subdomain: %v", err)
	}
	if len(h.urls) != 2 {
		t.Fatalf("http port calls = %v", h.urls)
	}
	for _, u := range []string{"https://evil.com/a", "https://example.com.evil.com/a"} {
		if _, err := toolbox.Invoke(ctx, invokeCall(toolHTTPGet, "user_01", `{"url":"`+u+`"}`)); toolErrorClass(t, err) != toolapi.ErrDenied {
			t.Fatalf("host %s must be denied: %v", u, err)
		}
	}
	for _, u := range []string{"ftp://example.com/a", "http://user:pw@example.com/a", "not-a-url", ""} {
		if _, err := toolbox.Invoke(ctx, invokeCall(toolHTTPGet, "user_01", `{"url":"`+u+`"}`)); toolErrorClass(t, err) != toolapi.ErrInvalid {
			t.Fatalf("url %q must be invalid: %v", u, err)
		}
	}
	// Empty allow list means the tool is not disclosed at all.
	limited := deps
	limited.HTTPHosts = nil
	t2, err := New(limited)
	if err != nil {
		t.Fatalf("New limited: %v", err)
	}
	for _, spec := range t2.Tools() {
		if string(spec.Name) == toolHTTPGet {
			t.Fatal("http tool must be hidden when the allow list is empty")
		}
	}
}

func TestMemoryIsIsolatedByOwnerAndScope(t *testing.T) {
	deps, _, _, _, _, mem := fullDeps()
	toolbox, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if _, err := toolbox.Invoke(ctx, invokeCall(toolMemoryPut, "alice", `{"key":"note","value":"alice-value"}`)); err != nil {
		t.Fatalf("alice put: %v", err)
	}
	got, err := toolbox.Invoke(ctx, invokeCall(toolMemoryGet, "alice", `{"key":"note"}`))
	if err != nil || !strings.Contains(got.Content[0].Text, `"value":"alice-value"`) {
		t.Fatalf("alice get: %+v %v", got, err)
	}
	bob, err := toolbox.Invoke(ctx, invokeCall(toolMemoryGet, "bob", `{"key":"note"}`))
	if err != nil || !strings.Contains(bob.Content[0].Text, `"found":false`) {
		t.Fatalf("bob must not read alice's memory: %+v %v", bob, err)
	}
	if len(mem.data) != 1 {
		t.Fatalf("memory entries = %d, want 1", len(mem.data))
	}
	// Same owner, different scope is also isolated.
	scoped := invokeCall(toolMemoryGet, "alice", `{"key":"note"}`)
	scoped.Run.ScopeID = "canvas_02"
	other, err := toolbox.Invoke(ctx, scoped)
	if err != nil || !strings.Contains(other.Content[0].Text, `"found":false`) {
		t.Fatalf("other scope must not read: %+v %v", other, err)
	}
	if _, err := toolbox.Invoke(ctx, invokeCall(toolMemoryGet, "alice", `{"key":""}`)); toolErrorClass(t, err) != toolapi.ErrInvalid {
		t.Fatalf("empty memory key must be invalid: %v", err)
	}
}
