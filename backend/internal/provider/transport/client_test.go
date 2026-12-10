package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/outbound"
)

type transportEffectsProbe struct {
	policy, circuit, slots, results, observations, releases int
	limit                                                   int64
	observation                                             generation.RequestObservation
}

func (p *transportEffectsProbe) ResponseLimit(context.Context) (int64, error) {
	p.policy++
	return p.limit, nil
}
func (p *transportEffectsProbe) CircuitOpen(context.Context, string) (bool, error) {
	p.circuit++
	return false, nil
}
func (p *transportEffectsProbe) AcquireChannelSlot(context.Context, string, string, time.Duration) (func(), int, error) {
	p.slots++
	return func() { p.releases++ }, 3, nil
}
func (p *transportEffectsProbe) RecordChannelResult(context.Context, string, bool) error {
	p.results++
	return nil
}
func (p *transportEffectsProbe) RecordRequest(_ context.Context, _ generation.ExecutionMetadata, observation generation.RequestObservation) {
	p.observations++
	p.observation = observation
}

func TestClientMissingEffectsFailClosed(t *testing.T) {
	var typedNil *transportEffectsProbe
	for _, test := range []struct {
		name   string
		client *Client
		ctx    context.Context
	}{
		{"missing execution effects", New(nil), generation.WithExecution(context.Background(), generation.ExecutionMetadata{}, generation.Effects{})},
		{"typed nil client effects", New(typedNil), context.Background()},
		{"typed nil context override", New(&transportEffectsProbe{limit: 1024}), generation.WithExecution(context.Background(), generation.ExecutionMetadata{}, generation.Effects{Transport: typedNil})},
	} {
		t.Run(test.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(test.ctx, http.MethodGet, "https://provider.example/media", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = test.client.Do(test.ctx, req)
			if !errors.Is(err, generation.ErrExecutionUnavailable) {
				t.Fatalf("Do error = %v", err)
			}
		})
	}
}

func TestClientArkSuppressionSkipsAllExecutionEffects(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	probe := &transportEffectsProbe{} // A zero policy limit would reject normal execution.
	client := New(probe)
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{TaskID: "task", BillingOrderID: "bill", ChannelID: "channel"}, generation.Effects{Transport: probe})
	ctx = generation.WithExecutionRequestKind(generation.WithoutExecutionEffects(ctx), "cache-create")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = client.Do(ctx, req); err != nil {
		t.Fatal(err)
	}
	if probe.policy+probe.circuit+probe.slots+probe.results+probe.observations+probe.releases != 0 {
		t.Fatalf("suppressed effects were invoked: %+v", probe)
	}
	metadata, effects, ok := generation.ExecutionFromContext(ctx)
	if !ok || !effects.SuppressTransportEffects || metadata.TaskID != "" || metadata.BillingOrderID != "" || metadata.ChannelID != "" {
		t.Fatalf("suppression lost: metadata=%+v effects=%+v", metadata, effects)
	}
}

func TestClientDownloadExternalScopesProviderCredentials(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	for _, sameOrigin := range []bool{true, false} {
		t.Run(map[bool]string{true: "same origin", false: "foreign origin"}[sameOrigin], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if got := req.Header.Get("Authorization"); sameOrigin && got != "Bearer secret" || !sameOrigin && got != "" {
					t.Errorf("authorization=%q", got)
				}
				if got := req.Header.Get("X-Provider-Secret"); sameOrigin && got != "custom" || !sameOrigin && got != "" {
					t.Errorf("custom credentials=%q", got)
				}
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write([]byte("image"))
			}))
			defer server.Close()
			base := server.URL
			if !sameOrigin {
				base = "https://provider.example"
			}
			client := New(nil)
			client.Ingestor = assets.NewMediaIngestor("", 0)
			data, _, err := client.DownloadExternal(context.Background(), generation.Config{BaseURL: base, APIKey: "secret", Headers: []outbound.OutboundHeader{{Name: "X-Provider-Secret", Value: "custom"}}}, server.URL+"/image")
			if err != nil || string(data) != "image" {
				t.Fatalf("download=%q error=%v", data, err)
			}
		})
	}
	if _, _, err := New(nil).DownloadExternal(context.Background(), generation.Config{}, "https://provider.example/image"); !errors.Is(err, generation.ErrExecutionUnavailable) {
		t.Fatalf("missing ingestor error=%v", err)
	}
}

func TestClientPreservesProviderHTTPErrorAndObservation(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("retry later"))
	}))
	defer server.Close()
	probe := &transportEffectsProbe{limit: 1024}
	ctx := generation.WithExecution(context.Background(), generation.ExecutionMetadata{ChannelID: "channel"}, generation.Effects{Transport: probe})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = New(probe).Do(ctx, req)
	var httpErr generation.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTooManyRequests || httpErr.RetryAfter != 2*time.Second {
		t.Fatalf("HTTP error=%v", err)
	}
	if probe.policy != 1 || probe.circuit != 1 || probe.slots != 1 || probe.results != 1 || probe.observations != 1 || probe.releases != 1 {
		t.Fatalf("effects=%+v", probe)
	}
	if string(probe.observation.Body) != "retry later" || probe.observation.Err != err || probe.observation.Request.URL != req.URL {
		t.Fatalf("observation=%+v", probe.observation)
	}
}
