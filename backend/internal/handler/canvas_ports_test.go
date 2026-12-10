package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// These assertions keep root-domain DTOs compatible with HTTP consumption.
var (
	_ UserCanvasPort          = (*canvas.Service)(nil)
	_ UserAssetPort           = (*canvas.Service)(nil)
	_ CanvasHistoryPort       = (*canvas.Service)(nil)
	_ CanvasShotMigrationPort = (*canvas.Service)(nil)
	_ CanvasSharePort         = (*canvas.Service)(nil)
	_ CanvasRealtimePort      = (*canvas.RealtimeAPI)(nil)
	_ CanvasCLIPort           = (*bootstrap.Host)(nil)
	_ UserAssetLibraryPort    = boundaryTestAdapter{}
)

type canvasIdentityStub struct {
	cookie string
	err    error
}

func (s *canvasIdentityStub) CurrentUser(cookie string) (*model.User, error) {
	s.cookie = cookie
	return &model.User{ID: "canvas-http-owner"}, s.err
}

type canvasRuntimeStub struct {
	err error
}

func (s canvasRuntimeStub) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return platform.DefaultRuntimePolicy(), s.err
}

type canvasHTTPStub struct {
	UserCanvasPort
	userID        string
	canvasID      string
	projectReads  int
	operationRuns int
	operations    canvas.CanvasOperationsRequest
	receipt       *commands.CanvasEvent
	err           error
}

func (s *canvasHTTPStub) UserCanvasProjectMetadata(userID, canvasID string) (*model.CanvasProject, error) {
	s.userID, s.canvasID = userID, canvasID
	return &model.CanvasProject{ID: canvasID, Revision: 7}, nil
}

func (s *canvasHTTPStub) UserCanvasProject(userID, canvasID string) (json.RawMessage, error) {
	s.projectReads++
	return json.RawMessage(`{"id":"canvas-http","revision":7}`), nil
}

func (s *canvasHTTPStub) ApplyUserCanvasOperations(userID, canvasID string, req canvas.CanvasOperationsRequest) (canvas.UserDataSummary, error) {
	s.operationRuns++
	s.userID, s.canvasID, s.operations = userID, canvasID, req
	return canvas.UserDataSummary{ID: canvasID, Revision: 8, Receipt: s.receipt}, s.err
}

func serveCanvasPortRequest(identity CurrentUserReader, port UserCanvasPort, runtime RuntimePolicyReader, method, path, body, etag string) *httptest.ResponseRecorder {
	router := gin.New()
	RegisterUserCanvasRoutes(router.Group("/api"), identity, port, runtime)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("If-None-Match", etag)
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "canvas-http-session"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestCanvasPortConditionalReadUsesMetadataBeforeDocument(t *testing.T) {
	gin.SetMode(gin.TestMode)
	identity, port := &canvasIdentityStub{}, &canvasHTTPStub{}
	response := serveCanvasPortRequest(identity, port, canvasRuntimeStub{}, http.MethodGet, "/api/canvas-projects/canvas-http", "", `"canvas-7"`)
	if response.Code != http.StatusNotModified || response.Body.Len() != 0 || port.projectReads != 0 {
		t.Fatalf("conditional read = %d %s, document reads = %d", response.Code, response.Body.String(), port.projectReads)
	}
	if identity.cookie != "canvas-http-session" || port.userID != "canvas-http-owner" || port.canvasID != "canvas-http" {
		t.Fatalf("identity or resource scope lost: cookie=%q user=%q canvas=%q", identity.cookie, port.userID, port.canvasID)
	}
	if response.Header().Get("ETag") != `W/"canvas-7"` || response.Header().Get("Cache-Control") != "private, no-cache" || response.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("conditional headers = %v", response.Header())
	}
	response = serveCanvasPortRequest(identity, port, canvasRuntimeStub{}, http.MethodGet, "/api/canvas-projects/canvas-http", "", "")
	if response.Code != http.StatusOK || port.projectReads != 1 || !strings.Contains(response.Body.String(), `"revision":7`) {
		t.Fatalf("document read = %d %s, reads = %d", response.Code, response.Body.String(), port.projectReads)
	}
}

func TestCanvasPortOperationsPreserveEnvelopeAndFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("REDIS_URL", "")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	svc := bootstrap.New(repository.New(db), t.TempDir())
	previous := runtimeService
	ConfigureRuntime(svc.Platform())
	t.Cleanup(func() {
		ConfigureRuntime(previous)
		svc.Close()
		_ = sqlDB.Close()
	})
	body := `{"mutationId":"mutation-http","baseRevision":7,"operations":[],"clientCapabilities":["document-v1"],"editProofs":[{"nodeId":"node-http","sessionId":"window-http"}]}`
	identity, port := &canvasIdentityStub{}, &canvasHTTPStub{}
	response := serveCanvasPortRequest(identity, port, canvasRuntimeStub{}, http.MethodPatch, "/api/canvas-projects/canvas-http/operations", body, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"mutationId":"mutation-http"`) {
		t.Fatalf("operations = %d %s", response.Code, response.Body.String())
	}
	req := port.operations
	if port.userID != "canvas-http-owner" || port.canvasID != "canvas-http" || req.BaseRevision == nil || *req.BaseRevision != 7 || req.MutationID != "mutation-http" || len(req.EditProofs) != 1 || req.EditProofs[0].SessionID != "window-http" || len(req.ClientCapabilities) != 1 {
		t.Fatalf("operation scope or envelope lost: port=%+v request=%+v", port, req)
	}
	for _, test := range []struct {
		name     string
		identity error
		policy   error
		domain   error
		body     string
		status   int
		runs     int
	}{
		{name: "unauthorized", identity: kernel.Unauthorized("登录已失效"), body: body, status: http.StatusUnauthorized},
		{name: "policy unavailable", policy: errors.New("policy unavailable"), body: body, status: http.StatusServiceUnavailable},
		{name: "malformed", body: "{", status: http.StatusBadRequest},
		{name: "domain conflict", domain: kernel.NewAppError(http.StatusConflict, "画布修订冲突"), body: body, status: http.StatusConflict, runs: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			port := &canvasHTTPStub{err: test.domain}
			response := serveCanvasPortRequest(&canvasIdentityStub{err: test.identity}, port, canvasRuntimeStub{err: test.policy}, http.MethodPatch, "/api/canvas-projects/canvas-http/operations", test.body, "")
			if response.Code != test.status || port.operationRuns != test.runs {
				t.Fatalf("response = %d %s, domain calls = %d", response.Code, response.Body.String(), port.operationRuns)
			}
		})
	}
}

func TestCanvasPortOperationsReturnsReceiptWithoutInverse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("REDIS_URL", "")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	svc := bootstrap.New(repository.New(db), t.TempDir())
	previous := runtimeService
	ConfigureRuntime(svc.Platform())
	t.Cleanup(func() {
		ConfigureRuntime(previous)
		svc.Close()
		_ = sqlDB.Close()
	})

	body := `{"mutationId":"mutation-http","operations":[]}`
	identity := &canvasIdentityStub{}
	port := &canvasHTTPStub{receipt: &commands.CanvasEvent{
		EventWatermark: commands.NewEventWatermark("epoch-1", 8, 12),
		OperationID:    "mutation-http",
	}}
	response := serveCanvasPortRequest(identity, port, canvasRuntimeStub{}, http.MethodPatch, "/api/canvas-projects/canvas-http/operations", body, "")
	if response.Code != http.StatusOK {
		t.Fatalf("operations = %d %s", response.Code, response.Body.String())
	}
	raw := response.Body.String()
	for _, want := range []string{
		`"mutationId":"mutation-http"`, `"receipt":{`,
		`"operationId":"mutation-http"`, `"eventSeq":12`, `"revision":8`, `"changes":{`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("response missing %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, `"inverse"`) || strings.Contains(raw, "inverseJson") {
		t.Fatalf("write response leaked inverse: %s", raw)
	}
}
