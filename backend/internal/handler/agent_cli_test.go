package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
)

type canvasCLIStub struct {
	userID    string
	canvasID  string
	sessionID string
	command   string
	calls     int
	err       error
}

func (s *canvasCLIStub) ExecuteCanvasCommand(userID, canvasID, sessionID, command string) (canvas.CLIResult, error) {
	s.userID, s.canvasID, s.sessionID, s.command = userID, canvasID, sessionID, command
	s.calls++
	return canvas.CLIResult{SessionID: sessionID, Receipt: "receipt-http", ApprovalID: "approval-http", Status: "waiting_approval", RunID: "run-http"}, s.err
}

func TestCanvasCLIPortPreservesIdentityApprovalAndCommandValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name     string
		command  string
		identity error
		domain   error
		status   int
		calls    int
	}{
		{name: "approval receipt", command: "canvas ls", status: http.StatusOK, calls: 1},
		{name: "unicode limit", command: strings.Repeat("画", agentCLICommandMaxRunes), status: http.StatusOK, calls: 1},
		{name: "over limit", command: strings.Repeat("画", agentCLICommandMaxRunes+1), status: http.StatusBadRequest},
		{name: "unauthorized", command: "canvas ls", identity: kernel.Unauthorized("登录已失效"), status: http.StatusUnauthorized},
		{name: "foreign canvas", command: "canvas ls", domain: kernel.NotFound("画布不存在或无权访问"), status: http.StatusNotFound, calls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			identity, port := &canvasIdentityStub{err: test.identity}, &canvasCLIStub{err: test.domain}
			router := gin.New()
			RegisterAgentCLIRoutes(router.Group("/api"), identity, port)
			body, err := json.Marshal(map[string]string{"canvasId": "canvas-http", "sessionId": "cli-http", "command": test.command})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/agent/canvas-cli/execute", strings.NewReader(string(body)))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.status || port.calls != test.calls {
				t.Fatalf("response = %d %s, calls = %d", response.Code, response.Body.String(), port.calls)
			}
			if port.calls == 1 && (port.userID != "canvas-http-owner" || port.canvasID != "canvas-http" || port.sessionID != "cli-http" || port.command != test.command) {
				t.Fatalf("CLI identity or command changed: %+v", port)
			}
			if test.status == http.StatusOK && (!strings.Contains(response.Body.String(), `"approvalId":"approval-http"`) || !strings.Contains(response.Body.String(), `"runId":"run-http"`)) {
				t.Fatalf("approval receipt lost: %s", response.Body.String())
			}
		})
	}
}
