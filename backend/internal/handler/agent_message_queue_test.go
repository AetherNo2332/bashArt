package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func TestAgentMessageQueueHTTPStrictSettingsAndOwnership(t *testing.T) {
	call, _, _ := workspaceHTTPFixture(t)
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/agent/ui-settings", ""},
		{"PATCH", "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"queue"}`},
		{"GET", "/api/agent/conversations/foreign/queue", ""},
		{"POST", "/api/agent/conversations/foreign/messages", `{}`},
	} {
		if w := call(route.method, route.path, route.body, false); w.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: %d", route.path, w.Code)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"defaultSendMode":"queue"}`, `{"revision":0}`, `{"revision":0,"defaultSendMode":"queue","userId":"other"}`, `{"revision":0,"defaultSendMode":"queue"} {}`} {
		if w := call("PATCH", "/api/agent/ui-settings", body, true); w.Code != 400 {
			t.Fatalf("invalid settings accepted: %s => %d", body, w.Code)
		}
	}
	if w := call("PATCH", "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"queue"}`, true); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if w := call("GET", "/api/agent/ui-settings", "", true); w.Code != 200 || !strings.Contains(w.Body.String(), `"defaultSendMode":"queue"`) {
		t.Fatalf("read: %d %s", w.Code, w.Body.String())
	}
	if w := call("PATCH", "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"interject"}`, true); w.Code != 409 {
		t.Fatalf("CAS: %d %s", w.Code, w.Body.String())
	}
	if w := call("GET", "/api/agent/conversations/foreign/queue", "", true); w.Code != 404 {
		t.Fatalf("foreign queue: %d %s", w.Code, w.Body.String())
	}
	if w := call("POST", "/api/agent/conversations/foreign/messages", `{"mode":"queue","expectedRunId":"x","request":{"surprise":true}}`, true); w.Code != 400 {
		t.Fatalf("unknown nested field: %d", w.Code)
	}
}

func seedAgentQueuePortConversation(t *testing.T) *bootstrap.Host {
	t.Helper()
	_, svc, db := workspaceHTTPFixture(t)
	for _, row := range []any{
		&model.User{ID: "other", Username: "queue-other", Status: model.UserStatusActive},
		&model.CloudAgentExecution{ID: "queue-run", UserID: "workspace-user", ConversationID: "conversation", CanvasID: "own", Status: "running", Revision: 1},
		&model.AgentConversationQueue{UserID: "workspace-user", ConversationID: "conversation", CanvasID: "own", Revision: 1},
		&model.AgentQueuedMessage{ID: "message", UserID: "workspace-user", ConversationID: "conversation", CanvasID: "own", IdempotencyKey: "port-message", Fingerprint: "port-message", Kind: model.AgentQueuedMessageUser, Status: "queued", Revision: 1, Prompt: "owner-only-prompt", RequestJSON: `{"prompt":"owner-only-prompt"}`},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	configureAgentQueueCoordinator(t, &agentQueueCoordinatorStub{allowed: true})
	return svc
}

func TestAgentConversationPortsInjectedIdentityCannotReadOrWriteForeignQueue(t *testing.T) {
	svc := seedAgentQueuePortConversation(t)
	users := &agentCurrentUserStub{user: agentPortTestUser("other")}
	router := newAgentQueuePortRouter(users, svc, svc, svc.Platform())
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/agent/conversations/conversation/queue?userId=workspace-user", ""},
		{"POST", "/api/agent/conversations/conversation/messages", `{"mode":"queue","expectedRunId":"queue-run","request":{}}`},
		{"PATCH", "/api/agent/conversations/conversation/queue", `{"revision":1,"action":"pause"}`},
		{"PATCH", "/api/agent/conversations/conversation/queue/message", `{"revision":1,"prompt":"foreign edit"}`},
		{"DELETE", "/api/agent/conversations/conversation/queue/message?revision=1", ""},
	} {
		response := callAgentQueuePort(router, route.method, route.path, route.body)
		requireAgentPortError(t, response, http.StatusNotFound, "not_found")
		if strings.Contains(response.Body.String(), "owner-only-prompt") {
			t.Fatalf("foreign queue leaked: %s", response.Body)
		}
	}
	view, err := svc.AgentMessageQueue("workspace-user", "conversation")
	if err != nil || view.Revision != 1 || view.Paused || len(view.Items) != 1 || view.Items[0].Prompt != "owner-only-prompt" || view.Items[0].Revision != 1 || view.Items[0].Status != "queued" {
		t.Fatalf("foreign request mutated owner queue: %+v %v", view, err)
	}
	if users.calls != 5 || users.cookie != "workspace-session.token" {
		t.Fatalf("injected identity bypassed: %+v", users)
	}
}

func TestAgentConversationPortsRealSettingsIdentityAndCAS(t *testing.T) {
	svc := seedAgentQueuePortConversation(t)
	if _, err := svc.UpdateAgentUISettings("workspace-user", service.AgentUISetting{Revision: 0, DefaultSendMode: "queue"}); err != nil {
		t.Fatal(err)
	}
	users := &agentCurrentUserStub{user: agentPortTestUser("other")}
	router := newAgentQueuePortRouter(users, svc, svc, nil)
	response := callAgentQueuePort(router, "GET", "/api/agent/ui-settings?userId=workspace-user", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"defaultSendMode":"interject"`) || !strings.Contains(response.Body.String(), `"revision":0`) {
		t.Fatalf("settings crossed identity: %d %s", response.Code, response.Body)
	}
	response = callAgentQueuePort(router, "PATCH", "/api/agent/ui-settings?userId=workspace-user", `{"revision":0,"defaultSendMode":"queue"}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"revision":1`) {
		t.Fatalf("save: %d %s", response.Code, response.Body)
	}
	response = callAgentQueuePort(router, "PATCH", "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"interject"}`)
	requireAgentPortError(t, response, http.StatusConflict, "conflict")
	view, err := svc.AgentUISettings("workspace-user")
	if err != nil || view.Revision != 1 || view.DefaultSendMode != "queue" {
		t.Fatalf("owner settings changed: %+v %v", view, err)
	}
}

func TestAgentConversationPortsRealQueueAndMessageCAS(t *testing.T) {
	svc := seedAgentQueuePortConversation(t)
	users := &agentCurrentUserStub{user: agentPortTestUser("workspace-user")}
	router := newAgentQueuePortRouter(users, svc, svc, svc.Platform())
	for _, route := range []struct{ method, path, body string }{
		{"PATCH", "/api/agent/conversations/conversation/queue", `{"revision":99,"action":"pause"}`},
		{"PATCH", "/api/agent/conversations/conversation/queue/message", `{"revision":99,"prompt":"stale edit"}`},
		{"DELETE", "/api/agent/conversations/conversation/queue/message?revision=99", ""},
	} {
		response := callAgentQueuePort(router, route.method, route.path, route.body)
		requireAgentPortError(t, response, http.StatusConflict, "conflict")
	}
	view, err := svc.AgentMessageQueue("workspace-user", "conversation")
	if err != nil || view.Revision != 1 || view.Paused || len(view.Items) != 1 || view.Items[0].Revision != 1 || view.Items[0].Prompt != "owner-only-prompt" || view.Items[0].Status != "queued" {
		t.Fatalf("stale writes changed queue: %+v %v", view, err)
	}
	response := callAgentQueuePort(router, "PATCH", "/api/agent/conversations/conversation/queue", `{"revision":1,"action":"pause"}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"revision":2`) || !strings.Contains(response.Body.String(), `"paused":true`) {
		t.Fatalf("valid queue CAS: %d %s", response.Code, response.Body)
	}
	response = callAgentQueuePort(router, "PATCH", "/api/agent/conversations/conversation/queue", `{"revision":1,"action":"resume"}`)
	requireAgentPortError(t, response, http.StatusConflict, "conflict")
	response = callAgentQueuePort(router, "DELETE", "/api/agent/conversations/conversation/queue/message?revision=1", "")
	if response.Code != http.StatusOK {
		t.Fatalf("valid cancel CAS: %d %s", response.Code, response.Body)
	}
	response = callAgentQueuePort(router, "DELETE", "/api/agent/conversations/conversation/queue/message?revision=1", "")
	requireAgentPortError(t, response, http.StatusConflict, "conflict")
}

func TestAgentConversationPortsRealGuardRejectsExplicitEmptyScope(t *testing.T) {
	svc := seedAgentQueuePortConversation(t)
	router := gin.New()
	users := &agentCurrentUserStub{user: agentPortTestUser("workspace-user")}
	router.GET("/api/agent/conversations/:id", agentTargetScopeGuard(users, svc), func(c *gin.Context) { ok(c, "reached") })
	for _, query := range []string{"?scopeType=&scopeId=", "?scopeType=canvas", "?scopeId=own", "?agentDefinitionId="} {
		response := callAgentQueuePort(router, "GET", "/api/agent/conversations/conversation"+query, "")
		requireAgentPortError(t, response, http.StatusBadRequest, "invalid_argument")
	}
}
