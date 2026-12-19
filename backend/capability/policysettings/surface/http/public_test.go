package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"bashart/backend/capability/policysettings/api"
)

// fakeAppearanceReader satisfies the public AppearanceReader port for tests.
type fakeAppearanceReader struct {
	appearance api.PublicAppearance
	err        error
}

func (f *fakeAppearanceReader) PublicAppearance(context.Context) (api.PublicAppearance, error) {
	return f.appearance, f.err
}

// fakeWelcomeReader satisfies the public WelcomeReader port for tests.
type fakeWelcomeReader struct {
	enabled bool
	err     error
}

func (f *fakeWelcomeReader) WelcomeEnabled(context.Context) (bool, error) {
	return f.enabled, f.err
}

// fakeDrawingEngineReader satisfies the DrawingEngineReader port for tests.
type fakeDrawingEngineReader struct {
	engine string
	err    error
}

func (f *fakeDrawingEngineReader) DrawingEngine(context.Context) (string, error) {
	return f.engine, f.err
}

func newPublicHandler(t *testing.T, appearance AppearanceReader, welcome WelcomeReader, engine DrawingEngineReader) *PublicHandler {
	t.Helper()
	handler, err := NewPublic(PublicDeps{Appearance: appearance, Welcome: welcome, DrawingEngine: engine})
	if err != nil {
		t.Fatalf("new public handler: %v", err)
	}
	return handler
}

func TestPublicNew_RejectsPorts(t *testing.T) {
	appearance := &fakeAppearanceReader{}
	welcome := &fakeWelcomeReader{}
	engine := &fakeDrawingEngineReader{}
	if _, err := NewPublic(PublicDeps{Appearance: nil, Welcome: welcome, DrawingEngine: engine}); err == nil {
		t.Fatal("nil appearance accepted")
	}
	if _, err := NewPublic(PublicDeps{Appearance: appearance, Welcome: nil, DrawingEngine: engine}); err == nil {
		t.Fatal("nil welcome accepted")
	}
	if _, err := NewPublic(PublicDeps{Appearance: appearance, Welcome: welcome, DrawingEngine: nil}); err == nil {
		t.Fatal("nil drawing engine accepted")
	}
}

func TestPublicDrawingEngine_MissingRowProjectsDefault(t *testing.T) {
	handler := newPublicHandler(t, &fakeAppearanceReader{}, &fakeWelcomeReader{}, &fakeDrawingEngineReader{engine: "excalidraw"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		DefaultEngine string `json:"default_engine"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.DefaultEngine != "excalidraw" {
		t.Fatalf("default engine = %q, want excalidraw", body.DefaultEngine)
	}
}

func TestPublicDrawingEngine_ConfiguredRowIsProjected(t *testing.T) {
	handler := newPublicHandler(t, &fakeAppearanceReader{}, &fakeWelcomeReader{}, &fakeDrawingEngineReader{engine: "tldraw"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		DefaultEngine string `json:"default_engine"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.DefaultEngine != "tldraw" {
		t.Fatalf("engine = %q, want tldraw", body.DefaultEngine)
	}
}

func TestPublicDrawingEngine_ReaderFailureIsClassified(t *testing.T) {
	handler := newPublicHandler(t, &fakeAppearanceReader{}, &fakeWelcomeReader{}, &fakeDrawingEngineReader{err: errors.New("store unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/public/drawing-engine", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestPublicDrawingEngine_MethodNotAllowed(t *testing.T) {
	handler := newPublicHandler(t, &fakeAppearanceReader{}, &fakeWelcomeReader{}, &fakeDrawingEngineReader{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/public/drawing-engine", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", response.Code)
	}
	if allow := response.Header().Get("Allow"); allow != "GET" {
		t.Fatalf("allow = %q", allow)
	}
}
