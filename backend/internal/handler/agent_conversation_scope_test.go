package handler

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/service"
)

type agentScopePortStub struct {
	AgentScopePort
	userID, targetID string
	conversation     bool
	selector         service.AgentConversationSelector
	selectorCalls    int
	requestCalls     int
	targetCalls      int
	selectorErr      error
	requestErr       error
	targetErr        error
}

func (s *agentScopePortStub) NormalizeAgentConversationSelector(userID string, selector service.AgentConversationSelector) (service.AgentConversationSelector, error) {
	s.userID, s.selector = userID, selector
	s.selectorCalls++
	if s.selectorErr != nil {
		return service.AgentConversationSelector{}, s.selectorErr
	}
	return s.AgentScopePort.NormalizeAgentConversationSelector(userID, selector)
}

func (s *agentScopePortStub) NormalizeAgentRequestScope(userID string, req *service.CloudAgentRequest) error {
	s.userID = userID
	s.requestCalls++
	if s.requestErr != nil {
		return s.requestErr
	}
	return s.AgentScopePort.NormalizeAgentRequestScope(userID, req)
}

func (s *agentScopePortStub) RequireAgentTargetScope(userID, id string, conversation bool, selector service.AgentConversationSelector) error {
	s.userID, s.targetID, s.conversation, s.selector = userID, id, conversation, selector
	s.targetCalls++
	return s.targetErr
}

func TestAgentConversationPortsScopeGuardIdentityAndTargetKind(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, kind := range []string{"conversations", "runs"} {
		t.Run(kind, func(t *testing.T) {
			users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
			scope := &agentScopePortStub{AgentScopePort: &bootstrap.Host{}}
			router := gin.New()
			router.GET("/api/agent/"+kind+"/:id", agentTargetScopeGuard(users, scope), func(c *gin.Context) { ok(c, "reached") })
			response := callAgentQueuePort(router, "GET", "/api/agent/"+kind+"/target?scopeType=platform&scopeId=self&agentDefinitionId=platform.default&userId=foreign", "")
			if response.Code != http.StatusOK || scope.userID != "injected-user" || scope.targetID != "target" || scope.conversation != (kind == "conversations") || scope.selector.Scope.ID != "injected-user" || scope.selector.AgentDefinitionID != "platform.default" || scope.targetCalls != 1 {
				t.Fatalf("guard scope=%+v response=%d %s", scope, response.Code, response.Body)
			}
			scope.targetErr = &kernel.AppError{Status: 404, Code: 404, Reason: "target_scope_not_found", Message: "foreign target"}
			response = callAgentQueuePort(router, "GET", "/api/agent/"+kind+"/target?scopeType=platform&scopeId=self", "")
			requireAgentPortError(t, response, http.StatusNotFound, "target_scope_not_found")
		})
	}
}

func TestAgentConversationPortsScopeGuardRejectsIdentityAndScopeErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name, query, reason string
		identityErr         error
		selectorErr         error
		targetErr           error
		status, targets     int
	}{
		{"identity", "?scopeType=platform&scopeId=self", "unauthorized", kernel.Unauthorized("denied"), nil, nil, 401, 0},
		{"foreign platform identity", "?scopeType=platform&scopeId=foreign", "agent_scope_invalid", nil, nil, nil, 400, 0},
		{"empty scope", "?scopeType=&scopeId=", "invalid_argument", nil, nil, kernel.BadAuthRequest("empty scope"), 400, 1},
		{"selector error", "?scopeType=canvas&scopeId=own", "selector_rejected", nil, &kernel.AppError{Status: 403, Code: 403, Reason: "selector_rejected", Message: "selector denied"}, nil, 403, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			users := &agentCurrentUserStub{user: agentPortTestUser("injected-user"), err: test.identityErr}
			scope := &agentScopePortStub{AgentScopePort: &bootstrap.Host{}, selectorErr: test.selectorErr, targetErr: test.targetErr}
			router := gin.New()
			router.GET("/api/agent/conversations/:id", agentTargetScopeGuard(users, scope), func(c *gin.Context) { ok(c, "reached") })
			response := callAgentQueuePort(router, "GET", "/api/agent/conversations/target"+test.query, "")
			requireAgentPortError(t, response, test.status, test.reason)
			if scope.targetCalls != test.targets || (test.identityErr != nil && scope.selectorCalls != 0) {
				t.Fatalf("scope error reached target: %+v", scope)
			}
		})
	}
}

func TestAgentConversationPortsScopeGuardPreservesAbsentScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &agentCurrentUserStub{user: agentPortTestUser("injected-user")}
	scope := &agentScopePortStub{}
	router := gin.New()
	group := router.Group("/api", agentTargetScopeGuard(users, scope))
	group.GET("/agent/conversations/:id", func(c *gin.Context) { ok(c, "owned downstream") })
	group.GET("/agent/ui-settings", func(c *gin.Context) { ok(c, "settings") })
	for _, path := range []string{"/api/agent/conversations/target", "/api/agent/ui-settings?scopeType=platform&scopeId=foreign"} {
		response := callAgentQueuePort(router, "GET", path, "")
		if response.Code != http.StatusOK || scope.selectorCalls != 0 || scope.targetCalls != 0 {
			t.Fatalf("absent target or scope: %+v response=%d %s", scope, response.Code, response.Body)
		}
	}
	if users.calls != 1 {
		t.Fatalf("identity reads=%d, want only target route read", users.calls)
	}
}

func TestAgentConversationPortsBodyQueryScopeConsistency(t *testing.T) {
	for _, test := range []struct {
		name, query, body, scopeID, definition, reason string
		status                                         int
	}{
		{"normalize matching self", "?scopeType=platform&scopeId=self&agentDefinitionId=platform.default", `{"request":{"scope":{"type":"platform","id":"self"},"agentDefinitionId":"platform.default"}}`, "injected-user", "platform.default", "", 200},
		{"fill from query", "?scopeType=canvas&scopeId=own&agentDefinitionId=canvas.default", `{"request":{}}`, "own", "canvas.default", "", 200},
		{"absent query", "", `{"request":{"scope":{"type":"platform","id":"self"}}}`, "injected-user", "", "", 200},
		{"empty query retains body", "?scopeType=&scopeId=", `{"request":{"scope":{"type":"canvas","id":"own"}}}`, "own", "", "", 200},
		{"different business ID", "?scopeType=canvas&scopeId=foreign", `{"request":{"scope":{"type":"canvas","id":"own"}}}`, "", "", "agent_scope_invalid", 400},
		{"different business type", "?scopeType=drama&scopeId=own", `{"request":{"scope":{"type":"canvas","id":"own"}}}`, "", "", "agent_scope_invalid", 400},
		{"different definition", "?agentDefinitionId=canvas.other", `{"request":{"agentDefinitionId":"canvas.default"}}`, "", "", "agent_scope_invalid", 400},
		{"foreign body platform identity", "", `{"request":{"scope":{"type":"platform","id":"foreign"}}}`, "", "", "agent_scope_invalid", 400},
		{"foreign query platform identity", "?scopeType=platform&scopeId=foreign", `{"request":{}}`, "", "", "agent_scope_invalid", 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			coordinator := &agentQueueCoordinatorStub{allowed: true}
			configureAgentQueueCoordinator(t, coordinator)
			scope := &agentScopePortStub{AgentScopePort: &bootstrap.Host{}}
			queue := &agentQueuePortStub{AgentScopePort: scope}
			router := newAgentQueuePortRouter(&agentCurrentUserStub{user: agentPortTestUser("injected-user")}, queue, nil, agentQueueRuntimeStub{})
			response := callAgentQueuePort(router, "POST", "/api/agent/conversations/target/messages"+test.query, test.body)
			if test.status != http.StatusOK {
				requireAgentPortError(t, response, test.status, test.reason)
				if queue.method != "" || coordinator.calls != 0 {
					t.Fatalf("invalid scope reached write: queue=%+v coordinator=%+v", queue, coordinator)
				}
				return
			}
			if response.Code != http.StatusOK || queue.send.Request.Scope == nil || queue.send.Request.Scope.ID != test.scopeID || queue.send.Request.AgentDefinitionID != test.definition || scope.userID != "injected-user" {
				t.Fatalf("normalized request=%+v scope=%+v response=%d %s", queue.send.Request, scope, response.Code, response.Body)
			}
		})
	}
}

func TestAgentConversationPortsNormalizationErrorsStopBeforeWrite(t *testing.T) {
	for _, stage := range []string{"request", "selector"} {
		t.Run(stage, func(t *testing.T) {
			scope := &agentScopePortStub{AgentScopePort: &bootstrap.Host{}}
			err := &kernel.AppError{Status: 403, Code: 403, Reason: "scope_policy_denied", Message: "scope denied"}
			if stage == "request" {
				scope.requestErr = err
			} else {
				scope.selectorErr = err
			}
			queue := &agentQueuePortStub{AgentScopePort: scope}
			router := newAgentQueuePortRouter(&agentCurrentUserStub{user: agentPortTestUser("injected-user")}, queue, nil, nil)
			response := callAgentQueuePort(router, "POST", "/api/agent/conversations/target/messages?scopeType=canvas&scopeId=own", `{}`)
			requireAgentPortError(t, response, http.StatusForbidden, "scope_policy_denied")
			if queue.method != "" || (stage == "request" && scope.selectorCalls != 0) {
				t.Fatalf("normalization error reached next stage: scope=%+v queue=%+v", scope, queue)
			}
		})
	}
}
