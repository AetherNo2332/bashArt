package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/auth"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"

	"github.com/gin-gonic/gin"
)

type creationPlatformIdentityStub struct {
	cookie string
	err    error
}

func (s *creationPlatformIdentityStub) CurrentUser(cookie string) (*model.User, error) {
	s.cookie = cookie
	return &model.User{ID: "platform-port-owner"}, s.err
}

type creationPlatformRuntimeStub struct {
	err error
}

func (s creationPlatformRuntimeStub) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return platform.DefaultRuntimePolicy(), s.err
}

type creationPlatformHTTPStub struct {
	cp.Platform
	caller     cp.Caller
	capability cp.Capability
	taskID     string
	action     string
	err        error
}

func (s *creationPlatformHTTPStub) Models(_ context.Context, caller cp.Caller, capability cp.Capability) (cp.ModelCatalog, error) {
	s.caller, s.capability = caller, capability
	return cp.ModelCatalog{}, s.err
}

func (s *creationPlatformHTTPStub) Cancel(_ context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	s.caller, s.taskID, s.action = caller, taskID, "cancel"
	return cp.TaskSnapshot{TaskID: taskID}, s.err
}

func (s *creationPlatformHTTPStub) Retry(_ context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	s.caller, s.taskID, s.action = caller, taskID, "retry"
	return cp.TaskSnapshot{TaskID: taskID}, s.err
}

func (s *creationPlatformHTTPStub) RecoverMedia(_ context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	s.caller, s.taskID, s.action = caller, taskID, "recover-media"
	return cp.TaskSnapshot{TaskID: taskID}, s.err
}

func serveCreationPlatformPortRequest(identity CurrentUserReader, port cp.Platform, runtime RuntimePolicyReader, method, path, body string) *httptest.ResponseRecorder {
	router := gin.New()
	router.Use(RequestCorrelationMiddleware())
	RegisterCreationPlatformRoutes(router.Group("/api"), identity, port, runtime)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "platform-session"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestCreationPlatformPortsModelsUseSessionIdentity(t *testing.T) {
	identity := &creationPlatformIdentityStub{}
	port := &creationPlatformHTTPStub{}
	response := serveCreationPlatformPortRequest(identity, port, creationPlatformRuntimeStub{}, http.MethodGet, "/api/platform/v1/models?capability=image&userId=other-owner", "")
	if response.Code != http.StatusOK {
		t.Fatalf("models: %d %s", response.Code, response.Body.String())
	}
	if identity.cookie != "platform-session" || port.caller.UserID != "platform-port-owner" || port.capability != cp.CapabilityImage {
		t.Fatalf("identity cookie=%q caller=%+v capability=%q", identity.cookie, port.caller, port.capability)
	}
}

func TestCreationPlatformPortsTaskActions(t *testing.T) {
	for _, action := range []string{"cancel", "retry", "recover-media"} {
		t.Run(action, func(t *testing.T) {
			port := &creationPlatformHTTPStub{}
			response := serveCreationPlatformPortRequest(&creationPlatformIdentityStub{}, port, creationPlatformRuntimeStub{}, http.MethodPost, "/api/platform/v1/tasks/task-port/"+action, "")
			if response.Code != http.StatusOK || port.action != action || port.taskID != "task-port" || port.caller.UserID != "platform-port-owner" {
				t.Fatalf("action=%q task=%q caller=%+v response=%d %s", port.action, port.taskID, port.caller, response.Code, response.Body.String())
			}
		})
	}
}

func TestCreationPlatformPortsContractErrorEnvelope(t *testing.T) {
	port := &creationPlatformHTTPStub{err: cp.NewError(cp.CodeActionNotAllowed, "任务当前不可取消")}
	response := serveCreationPlatformPortRequest(&creationPlatformIdentityStub{}, port, creationPlatformRuntimeStub{}, http.MethodPost, "/api/platform/v1/tasks/task-port/cancel", "")
	var envelope struct {
		Reason  string `json:"reason"`
		Msg     string `json:"msg"`
		Details struct {
			RequestID string `json:"requestId"`
			Retryable bool   `json:"retryable"`
		} `json:"details"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusConflict || envelope.Reason != string(cp.CodeActionNotAllowed) || envelope.Msg != port.err.Error() {
		t.Fatalf("contract error: %d %s", response.Code, response.Body.String())
	}
	if envelope.Details.RequestID == "" || envelope.Details.RequestID != response.Header().Get(requestIDHeader) || envelope.Details.Retryable {
		t.Fatalf("contract details: %+v", envelope.Details)
	}
}

func TestCreationPlatformPortsRejectBeforeDomainCall(t *testing.T) {
	t.Run("identity", func(t *testing.T) {
		identity := &creationPlatformIdentityStub{err: kernel.Unauthorized("请先登录")}
		response := serveCreationPlatformPortRequest(identity, &creationPlatformHTTPStub{}, creationPlatformRuntimeStub{}, http.MethodPost, "/api/platform/v1/quotes", "{")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("identity: %d %s", response.Code, response.Body.String())
		}
	})
	t.Run("runtime policy", func(t *testing.T) {
		runtime := creationPlatformRuntimeStub{err: errors.New("policy unavailable")}
		response := serveCreationPlatformPortRequest(&creationPlatformIdentityStub{}, &creationPlatformHTTPStub{}, runtime, http.MethodPost, "/api/platform/v1/generations", "{}")
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("runtime policy: %d %s", response.Code, response.Body.String())
		}
	})
	t.Run("invalid quote", func(t *testing.T) {
		response := serveCreationPlatformPortRequest(&creationPlatformIdentityStub{}, &creationPlatformHTTPStub{}, creationPlatformRuntimeStub{}, http.MethodPost, "/api/platform/v1/quotes", "{")
		var envelope struct {
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusBadRequest || envelope.Reason != string(cp.CodeInvalidRequest) {
			t.Fatalf("invalid quote: %d %s", response.Code, response.Body.String())
		}
	})
}
