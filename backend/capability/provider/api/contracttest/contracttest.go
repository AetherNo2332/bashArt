// Package contracttest proves the neutral executor contract with a fake Fetch
// port. Adapter enumeration is asserted by the capability module test because
// protocol adapter DTOs live in capability/protocol/api.
package contracttest

import (
	"context"
	"strings"
	"testing"

	"bashart/backend/capability/provider/api"
)

// MemoryFetch is a fake neutral Fetch port.
type MemoryFetch struct {
	Request api.FetchRequest
	Body    []byte
}

func (m *MemoryFetch) Do(_ context.Context, request api.FetchRequest) (api.FetchResponse, error) {
	m.Request = request
	return api.FetchResponse{Status: 200, Body: m.Body, Headers: map[string]string{"Content-Type": "application/json", "Set-Cookie": "sid=secret"}}, nil
}

// Run runs the provider executor contract against any implementation.
func Run[T api.Executor](t *testing.T, newService func(api.Deps) (T, error)) {
	t.Helper()
	fetch := &MemoryFetch{Body: []byte(`{"ok":true}`)}
	service, err := newService(api.Deps{Fetch: fetch})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	t.Run("transport_executes_request_and_strips_set_cookie", func(t *testing.T) {
		result, err := service.Execute(context.Background(), api.ExecuteRequest{
			BaseURL:      "https://api.example.com",
			Spec:         api.RequestSpec{Method: "POST", Path: "/v1/test", ContentType: "application/json", Body: map[string]any{"a": 1}},
			ExtraHeaders: map[string]string{"Authorization": "Bearer test-secret"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != 200 || string(result.Body) != `{"ok":true}` {
			t.Fatalf("result = %+v", result)
		}
		if _, leaked := result.Headers["Set-Cookie"]; leaked {
			t.Fatalf("Set-Cookie leaked: %v", result.Headers)
		}
		if fetch.Request.Method != "POST" || fetch.Request.URL != "https://api.example.com/v1/test" ||
			!strings.Contains(string(fetch.Request.Body), `"a":1`) {
			t.Fatalf("fetch request = %+v body=%s", fetch.Request, fetch.Request.Body)
		}
	})
	t.Run("upstream_oversize_body_is_refused", func(t *testing.T) {
		big := &MemoryFetch{Body: make([]byte, 64<<20+1)}
		service, err := newService(DepsWithFetch(big))
		if err != nil {
			t.Fatal(err)
		}
		_, err = service.Execute(context.Background(), api.ExecuteRequest{BaseURL: "https://api.example.com",
			Spec: api.RequestSpec{Method: "GET", Path: "/x"}})
		if err == nil || !strings.Contains(err.Error(), "64 MiB") {
			t.Fatalf("oversize body err = %v", err)
		}
	})
}

// DepsWithFetch keeps api/deps.go names out of capability tests (G3).
func DepsWithFetch(fetch api.Fetch) api.Deps { return api.Deps{Fetch: fetch} }

// DepsWithPolicy keeps api/deps.go names out of capability tests (G3) while injecting a policy store for module-level policy tests.
func DepsWithPolicy(fetch api.Fetch, store api.PolicyStore) api.Deps {
	return api.Deps{Fetch: fetch, Policy: store}
}
