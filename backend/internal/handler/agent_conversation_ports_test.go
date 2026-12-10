package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/service"
)

var (
	_ AgentScopePort        = (*bootstrap.Host)(nil)
	_ AgentUISettingsPort   = (*bootstrap.Host)(nil)
	_ AgentMessageQueuePort = (*bootstrap.Host)(nil)
)

func agentPortTestUser(id string) *model.User {
	return &model.User{ID: id, Status: model.UserStatusActive}
}

type agentQueuePortStub struct {
	AgentScopePort
	method, userID, conversationID, messageID string
	send                                      service.AgentConversationMessageRequest
	update                                    service.AgentMessageQueueUpdate
	edit                                      service.AgentQueuedMessageUpdate
	revision                                  int64
	err                                       error
}

func (s *agentQueuePortStub) SendAgentConversationMessage(userID, conversationID string, input service.AgentConversationMessageRequest) (*service.AgentMessageReceipt, error) {
	s.method, s.userID, s.conversationID, s.send = "send", userID, conversationID, input
	return &service.AgentMessageReceipt{MessageID: "message", ConversationID: conversationID}, s.err
}

func (s *agentQueuePortStub) AgentMessageQueue(userID, conversationID string) (*service.AgentMessageQueueView, error) {
	s.method, s.userID, s.conversationID = "read", userID, conversationID
	return &service.AgentMessageQueueView{}, s.err
}

func (s *agentQueuePortStub) UpdateAgentMessageQueue(userID, conversationID string, input service.AgentMessageQueueUpdate) (*service.AgentMessageQueueView, error) {
	s.method, s.userID, s.conversationID, s.update = "update", userID, conversationID, input
	return &service.AgentMessageQueueView{}, s.err
}

func (s *agentQueuePortStub) UpdateAgentQueuedMessage(userID, conversationID, id string, input service.AgentQueuedMessageUpdate) (*service.AgentMessageReceipt, error) {
	s.method, s.userID, s.conversationID, s.messageID, s.edit = "edit", userID, conversationID, id, input
	return &service.AgentMessageReceipt{MessageID: id, ConversationID: conversationID}, s.err
}

func (s *agentQueuePortStub) CancelAgentQueuedMessage(userID, conversationID, id string, revision int64) (*service.AgentMessageReceipt, error) {
	s.method, s.userID, s.conversationID, s.messageID, s.revision = "cancel", userID, conversationID, id, revision
	return &service.AgentMessageReceipt{MessageID: id, ConversationID: conversationID}, s.err
}

type agentSettingsPortStub struct {
	userID string
	input  service.AgentUISetting
	err    error
}

func (s *agentSettingsPortStub) AgentUISettings(userID string) (*service.AgentUISetting, error) {
	s.userID = userID
	return &service.AgentUISetting{Revision: 11, DefaultSendMode: "queue"}, s.err
}

func (s *agentSettingsPortStub) UpdateAgentUISettings(userID string, input service.AgentUISetting) (*service.AgentUISetting, error) {
	s.userID, s.input = userID, input
	return &input, s.err
}

type agentQueueRuntimeStub struct {
	err error
}

func (s agentQueueRuntimeStub) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	policy := platform.DefaultRuntimePolicy()
	policy.Request.TaskCreatePerMinute = 7
	return policy, s.err
}

type agentQueueCoordinatorStub struct {
	allowed bool
	err     error
	key     string
	limit   int
	window  time.Duration
	calls   int
}

func (s *agentQueueCoordinatorStub) AllowRequest(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	s.key, s.limit, s.window = key, limit, window
	s.calls++
	return s.allowed, s.err
}

func (s *agentQueueCoordinatorStub) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 3 * time.Second
}

func configureAgentQueueCoordinator(t *testing.T, coordinator RequestCoordinator) {
	t.Helper()
	previous := runtimeService
	ConfigureRuntime(coordinator)
	t.Cleanup(func() { runtimeService = previous })
}

func newAgentQueuePortRouter(users CurrentUserReader, queue AgentMessageQueuePort, settings AgentUISettingsPort, runtime RuntimePolicyReader) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterAgentMessageQueueRoutes(router.Group("/api"), users, queue, settings, runtime)
	return router
}

func callAgentQueuePort(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "workspace-session.token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func requireAgentPortError(t *testing.T, response *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	var envelope struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != status || envelope.Code == 0 || envelope.Reason != reason {
		t.Fatalf("response: %d %s, want status=%d reason=%q", response.Code, response.Body, status, reason)
	}
}

func TestAgentConversationPortsAuthenticationPrecedesBusiness(t *testing.T) {
	users := &agentCurrentUserStub{err: kernel.Unauthorized("injected identity denied")}
	router := newAgentQueuePortRouter(users, nil, nil, nil)
	for _, route := range router.Routes() {
		t.Run(route.Method+route.Path, func(t *testing.T) {
			path := strings.ReplaceAll(route.Path, ":id", "conversation")
			path = strings.ReplaceAll(path, ":messageId", "message")
			before := users.calls
			response := callAgentQueuePort(router, route.Method, path, `{"broken"`)
			requireAgentPortError(t, response, http.StatusUnauthorized, "unauthorized")
			if users.calls != before+1 || users.cookie != "workspace-session.token" {
				t.Fatalf("identity calls=%d cookie=%q", users.calls, users.cookie)
			}
		})
	}
}

func TestAgentConversationPortsQueueArgumentsAndErrorReasons(t *testing.T) {
	coordinator := &agentQueueCoordinatorStub{allowed: true}
	configureAgentQueueCoordinator(t, coordinator)
	for _, route := range []struct {
		method, path, body, operation string
	}{
		{"POST", "/api/agent/conversations/conversation/messages", `{"mode":"queue","expectedRunId":"run","request":{"prompt":"hello","scope":{"type":"platform","id":"self"}}}`, "send"},
		{"GET", "/api/agent/conversations/conversation/queue?userId=foreign", "", "read"},
		{"PATCH", "/api/agent/conversations/conversation/queue", `{"revision":13,"action":"pause"}`, "update"},
		{"PATCH", "/api/agent/conversations/conversation/queue/message", `{"revision":17,"prompt":"edited"}`, "edit"},
		{"DELETE", "/api/agent/conversations/conversation/queue/message?revision=19&userId=foreign", "", "cancel"},
	} {
		t.Run(route.operation, func(t *testing.T) {
			users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
			queue := &agentQueuePortStub{AgentScopePort: &bootstrap.Host{}}
			router := newAgentQueuePortRouter(users, queue, nil, agentQueueRuntimeStub{})
			response := callAgentQueuePort(router, route.method, route.path, route.body)
			if response.Code != http.StatusOK || queue.method != route.operation || queue.userID != "injected-user" || queue.conversationID != "conversation" || users.calls != 1 {
				t.Fatalf("queue=%+v identity=%+v response=%d %s", queue, users, response.Code, response.Body)
			}
			switch route.operation {
			case "send":
				if queue.send.Mode != "queue" || queue.send.ExpectedRunID != "run" || queue.send.Request.Prompt != "hello" || queue.send.Request.Scope.ID != "injected-user" {
					t.Fatalf("send input: %+v", queue.send)
				}
			case "update":
				if queue.update.Revision != 13 || queue.update.Action != "pause" {
					t.Fatalf("queue update: %+v", queue.update)
				}
			case "edit":
				if queue.messageID != "message" || queue.edit.Revision != 17 || queue.edit.Prompt == nil || *queue.edit.Prompt != "edited" || queue.edit.Action != "" {
					t.Fatalf("message update: %+v", queue)
				}
			case "cancel":
				if queue.messageID != "message" || queue.revision != 19 {
					t.Fatalf("cancel: %+v", queue)
				}
			}
			queue.err = &kernel.AppError{Status: 409, Code: 409, Reason: "agent_conversation_stale_parent", Message: "stale parent"}
			response = callAgentQueuePort(router, route.method, route.path, route.body)
			requireAgentPortError(t, response, http.StatusConflict, "agent_conversation_stale_parent")
		})
	}
}

func TestAgentConversationPortsSettingsIdentityAndRevision(t *testing.T) {
	users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
	settings := &agentSettingsPortStub{}
	router := newAgentQueuePortRouter(users, nil, settings, nil)
	for _, method := range []string{"GET", "PATCH"} {
		response := callAgentQueuePort(router, method, "/api/agent/ui-settings?userId=foreign", `{"revision":11,"defaultSendMode":"queue"}`)
		if response.Code != http.StatusOK || settings.userID != "injected-user" {
			t.Fatalf("settings identity: %+v %d %s", settings, response.Code, response.Body)
		}
	}
	if settings.input.Revision != 11 || settings.input.DefaultSendMode != "queue" || settings.input.UserID != "" {
		t.Fatalf("settings payload changed: %+v", settings.input)
	}
	settings.err = &kernel.AppError{Status: 409, Code: 409, Reason: "settings_revision_conflict", Message: "stale settings"}
	for _, method := range []string{"GET", "PATCH"} {
		response := callAgentQueuePort(router, method, "/api/agent/ui-settings", `{"revision":11,"defaultSendMode":"queue"}`)
		requireAgentPortError(t, response, http.StatusConflict, "settings_revision_conflict")
	}
}

func TestAgentConversationPortsControlRoutesPreserveRateLimitScope(t *testing.T) {
	configureAgentQueueCoordinator(t, nil)
	users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
	router := newAgentQueuePortRouter(users, &agentQueuePortStub{}, &agentSettingsPortStub{}, nil)
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/agent/ui-settings", ""},
		{"PATCH", "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"queue"}`},
		{"GET", "/api/agent/conversations/conversation/queue", ""},
		{"PATCH", "/api/agent/conversations/conversation/queue", `{"revision":1,"action":"pause"}`},
		{"DELETE", "/api/agent/conversations/conversation/queue/message?revision=1", ""},
	} {
		response := callAgentQueuePort(router, route.method, route.path, route.body)
		if response.Code != http.StatusOK {
			t.Fatalf("control route %s %s requires rate limiter: %d %s", route.method, route.path, response.Code, response.Body)
		}
	}
}

func TestAgentConversationPortsStrictJSONAndCancelRevision(t *testing.T) {
	users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
	router := newAgentQueuePortRouter(users, nil, nil, nil)
	for _, path := range []string{
		"/api/agent/ui-settings", "/api/agent/conversations/conversation/queue", "/api/agent/conversations/conversation/queue/message",
	} {
		for _, body := range []string{`null`, `[]`, `{"unknown":true}`, `{} {}`, `{} trailing`, `{"padding":"` + strings.Repeat("x", 128<<10) + `"}`} {
			response := callAgentQueuePort(router, "PATCH", path, body)
			requireAgentPortError(t, response, http.StatusBadRequest, "invalid_argument")
		}
	}
	for _, body := range []string{`null`, `[]`, `{"request":{"userId":"foreign"}}`, `{} {}`, `{} trailing`, `{"request":{"prompt":"` + strings.Repeat("x", 128<<10) + `"}}`} {
		response := callAgentQueuePort(router, "POST", "/api/agent/conversations/conversation/messages", body)
		requireAgentPortError(t, response, http.StatusBadRequest, "invalid_argument")
	}
	for _, revision := range []string{"", "0", "-1", "text", "9223372036854775808"} {
		response := callAgentQueuePort(router, "DELETE", "/api/agent/conversations/conversation/queue/message?revision="+revision, "")
		requireAgentPortError(t, response, http.StatusBadRequest, "invalid_argument")
	}
}

func TestAgentConversationPortsWriteRateLimitAndRuntimeFailures(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{"POST", "/api/agent/conversations/conversation/messages"},
		{"PATCH", "/api/agent/conversations/conversation/queue/message"},
	} {
		t.Run(route.method, func(t *testing.T) {
			users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
			queue := &agentQueuePortStub{AgentScopePort: &bootstrap.Host{}}
			coordinator := &agentQueueCoordinatorStub{}
			configureAgentQueueCoordinator(t, coordinator)
			router := newAgentQueuePortRouter(users, queue, nil, agentQueueRuntimeStub{})
			response := callAgentQueuePort(router, route.method, route.path, `{}`)
			requireAgentPortError(t, response, http.StatusTooManyRequests, "rate_limited")
			if response.Header().Get("Retry-After") != "3" || coordinator.key != "tasks:injected-user" || coordinator.limit != 7 || coordinator.window != time.Minute || queue.method != "" {
				t.Fatalf("rate limit coordinator=%+v queue=%+v response=%s", coordinator, queue, response.Body)
			}
			coordinator.err = errors.New("coordinator unavailable")
			response = callAgentQueuePort(router, route.method, route.path, `{}`)
			requireAgentPortError(t, response, http.StatusServiceUnavailable, "unavailable")
			before := coordinator.calls
			router = newAgentQueuePortRouter(users, queue, nil, agentQueueRuntimeStub{err: errors.New("private runtime failure")})
			response = callAgentQueuePort(router, route.method, route.path, `{}`)
			requireAgentPortError(t, response, http.StatusServiceUnavailable, "unavailable")
			if coordinator.calls != before || queue.method != "" || strings.Contains(response.Body.String(), "private runtime failure") {
				t.Fatalf("runtime failure reached business: coordinator=%+v queue=%+v response=%s", coordinator, queue, response.Body)
			}
		})
	}
}
