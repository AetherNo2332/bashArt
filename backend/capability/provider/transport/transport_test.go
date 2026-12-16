package transport

import (
	"context"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/provider/api"
)

type fakeFetch struct {
	request api.FetchRequest
	respond api.FetchResponse
	err     error
	calls   int
}

func (f *fakeFetch) Do(_ context.Context, req api.FetchRequest) (api.FetchResponse, error) {
	f.calls++
	f.request = req
	return f.respond, f.err
}

func TestExecute_BuildsBoundedRequestAndStripsSecurityHeaders(t *testing.T) {
	fetch := &fakeFetch{respond: api.FetchResponse{Status: 200, Body: []byte(`{"ok":true}`), Headers: map[string]string{
		"Content-Type": "application/json", "Set-Cookie": "sid=secret", "WWW-Authenticate": "Basic realm=x",
		"X-Request-Id": "req-1",
	}}}
	g, err := New(Deps{Fetch: fetch})
	if err != nil {
		t.Fatal(err)
	}
	result, err := g.Execute(context.Background(), api.ExecuteRequest{
		BaseURL: "https://api.example.com/base",
		Spec: api.RequestSpec{Method: "post", Path: "/v1/videos", Query: map[string][]string{"q": {"x"}},
			Headers: map[string]string{"X-Test": "1", "authorization": "old"}, ContentType: "application/json",
			Body: map[string]any{"model": "m1"}},
		ExtraHeaders: map[string]string{"Authorization": "Bearer trusted"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != 200 || string(result.Body) != `{"ok":true}` {
		t.Fatalf("result = %+v", result)
	}
	if _, ok := result.Headers["Set-Cookie"]; ok {
		t.Fatalf("Set-Cookie not stripped: %v", result.Headers)
	}
	if _, ok := result.Headers["WWW-Authenticate"]; ok {
		t.Fatalf("WWW-Authenticate not stripped: %v", result.Headers)
	}
	got := fetch.request
	if got.Method != "POST" || got.URL != "https://api.example.com/base/v1/videos?q=x" {
		t.Fatalf("request line = %s %s", got.Method, got.URL)
	}
	if got.Headers["X-Test"] != "1" || got.Headers["Authorization"] != "Bearer trusted" {
		t.Fatalf("headers = %v", got.Headers)
	}
	authCount := 0
	for key := range got.Headers {
		if strings.EqualFold(key, "authorization") {
			authCount++
		}
	}
	if authCount != 1 {
		t.Fatalf("authorization was duplicated: %v", got.Headers)
	}
	if !strings.Contains(string(got.Body), `"model":"m1"`) || got.Headers["Content-Type"] != "application/json" {
		t.Fatalf("body/type = %s %q", got.Body, got.Headers["Content-Type"])
	}
}

func TestExecute_RefusesOversizeAndRedactsErrorSummary(t *testing.T) {
	huge := make([]byte, 64<<20+1)
	g, _ := New(Deps{Fetch: &fakeFetch{respond: api.FetchResponse{Status: 200, Body: huge}}})
	if _, err := g.Execute(context.Background(), api.ExecuteRequest{BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "GET", Path: "/x"}}); !errors.Is(err, api.ErrResponseTooLarge) {
		t.Fatalf("oversize = %v", err)
	}
	body := []byte(strings.Repeat("x", 70<<10) + " api_key=secret Authorization: Bearer hidden")
	g, _ = New(Deps{Fetch: &fakeFetch{respond: api.FetchResponse{Status: 401, Body: body}}})
	_, err := g.Execute(context.Background(), api.ExecuteRequest{BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "GET", Path: "/x"}})
	if !errors.Is(err, api.ErrUpstreamStatus) {
		t.Fatalf("upstream status err = %v", err)
	}
	message := err.Error()
	if len(message) > 66<<10 {
		t.Fatalf("error was not truncated: len=%d", len(message))
	}
	for _, secret := range []string{"api_key=secret", "hidden"} {
		if strings.Contains(message, secret) {
			t.Fatalf("error leaked %q: %s", secret, message)
		}
	}
}

func TestExecute_RejectsAbsoluteSpecPathAndBadMethod(t *testing.T) {
	fetch := &fakeFetch{respond: api.FetchResponse{Status: 200}}
	g, _ := New(Deps{Fetch: fetch})
	if _, err := g.Execute(context.Background(), api.ExecuteRequest{BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "GET", Path: "https://evil.example/x"}}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("absolute path = %v", err)
	}
	if _, err := g.Execute(context.Background(), api.ExecuteRequest{BaseURL: "https://api.example.com", Spec: api.RequestSpec{Method: "TRACE", Path: "/x"}}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("bad method = %v", err)
	}
	if fetch.calls != 0 {
		t.Fatal("invalid request reached Fetch")
	}
}
