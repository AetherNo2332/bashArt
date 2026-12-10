package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

var (
	_ AgentConversationPort     = agentTestExecutionAdapter{}
	_ AgentSettingsPort         = agentTestExecutionAdapter{}
	_ AgentRunCreationPort      = agentTestExecutionAdapter{}
	_ AgentRunControlPort       = agentTestExecutionAdapter{}
	_ AgentRunStatePort         = agentTestExecutionAdapter{}
	_ AgentApprovalPort         = agentTestExecutionAdapter{}
	_ AgentEventStreamPort      = agentTestExecutionAdapter{}
	_ AgentWorkerBootstrapPort  = (*bootstrap.Host)(nil)
	_ AgentWorkerAuthPort       = (*bootstrap.Host)(nil)
	_ AgentWorkerOwnerPort      = (*bootstrap.Host)(nil)
	_ AgentRunGrantIssuer       = (*bootstrap.Host)(nil)
	_ AgentWorkerRuntimePort    = (*bootstrap.Host)(nil)
	_ AgentWorkerLeasePort      = agentTestExecutionAdapter{}
	_ AgentWorkerRunPort        = agentTestExecutionAdapter{}
	_ AgentWorkerCompactionPort = agentTestExecutionAdapter{}
	_ AgentWorkerModelPort      = agentTestExecutionAdapter{}
	_ AgentWorkerToolPort       = agentTestExecutionAdapter{}
)

func TestAgentExecutionIdentityFailureStopsEveryPublicRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &agentCurrentUserStub{err: kernel.Unauthorized("identity denied")}
	router := gin.New()
	RegisterAgentRoutes(router.Group("/api"), users, nil, AgentPorts{})
	for _, route := range router.Routes() {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			path := strings.NewReplacer(":id", "run", ":approvalId", "approval", ":messageId", "message").Replace(route.Path)
			before := users.calls
			response := callAgentQueuePort(router, route.Method, path, `{}`)
			if response.Code != http.StatusUnauthorized || users.calls != before+1 || users.cookie != "workspace-session.token" {
				t.Fatalf("status=%d identity calls=%d cookie=%q body=%s", response.Code, users.calls-before, users.cookie, response.Body.String())
			}
		})
	}
}

type agentExecutionCreationStub struct {
	configured bool
	calls      int
	userID     string
	parentID   string
	request    service.CloudAgentRequest
}

func (s *agentExecutionCreationStub) AgentAvailability() (service.AgentAvailability, error) {
	return service.AgentAvailability{Configured: s.configured, Reason: "worker unavailable"}, nil
}

func (s *agentExecutionCreationStub) CreateCloudAgentRun(_ context.Context, userID string, request service.CloudAgentRequest, parentID string) (json.RawMessage, error) {
	s.calls++
	s.userID, s.parentID, s.request = userID, parentID, request
	return json.RawMessage(`{"id":"created-run","status":"queued"}`), nil
}

type agentExecutionScopeStub struct {
	AgentScopePort
	userID string
}

func (s *agentExecutionScopeStub) NormalizeAgentRequestScope(userID string, _ *service.CloudAgentRequest) error {
	s.userID = userID
	return nil
}

func TestAgentExecutionCreateStrictDecodingAndIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	configureAgentQueueCoordinator(t, &agentQueueCoordinatorStub{allowed: true})
	for _, test := range []struct {
		name       string
		body       string
		configured bool
		status     int
	}{
		{"valid", `{"prompt":"hello"}`, true, http.StatusOK},
		{"unknown field", `{"prompt":"hello","unknown":true}`, true, http.StatusBadRequest},
		{"second object", `{"prompt":"hello"} {}`, true, http.StatusBadRequest},
		{"unavailable", `{"prompt":"hello"}`, false, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			users := &agentCurrentUserStub{user: agentPortTestUser("authenticated-user")}
			port := &agentExecutionCreationStub{configured: test.configured}
			scope := &agentExecutionScopeStub{}
			router := gin.New()
			router.POST("/runs/:id/messages", createAgentRunHandler(users, port, agentQueueRuntimeStub{}, scope))
			response := callAgentQueuePort(router, http.MethodPost, "/runs/parent-run/messages", test.body)
			if response.Code != test.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if test.status == http.StatusOK {
				if port.calls != 1 || port.userID != "authenticated-user" || port.parentID != "parent-run" || port.request.Prompt != "hello" || scope.userID != port.userID {
					t.Fatalf("creation=%#v scope user=%q", port, scope.userID)
				}
			} else if port.calls != 0 {
				t.Fatalf("rejected body reached creation %d times", port.calls)
			}
		})
	}
}

type agentExecutionStreamStub struct {
	AgentEventStreamPort
	calls       int
	userID      string
	runID       string
	options     []service.CloudAgentRunViewOptions
	run         json.RawMessage
	err         error
	update      json.RawMessage
	updateErr   error
	updateCalls int
}

func (s *agentExecutionStreamStub) CloudAgentRun(userID, runID string, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	s.calls++
	s.userID, s.runID, s.options = userID, runID, options
	return s.run, s.err
}

func (s *agentExecutionStreamStub) CloudAgentRunIfChanged(userID, runID string, revision int64, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	s.updateCalls++
	return s.update, s.updateErr
}

func TestAgentExecutionSSECursorAndSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &agentCurrentUserStub{user: agentPortTestUser("stream-user")}
	var run json.RawMessage
	if err := json.Unmarshal([]byte(`{"id":"stream-run","status":"completed","revision":4,"events":[{"seq":2,"type":"old"},{"seq":3,"type":"new"}]}`), &run); err != nil {
		t.Fatal(err)
	}
	port := &agentExecutionStreamStub{run: run}
	router := gin.New()
	registerAgentEventStreamRoute(router.Group("/api"), users, port)
	request := httptest.NewRequest(http.MethodGet, "/api/agent/runs/stream-run/events?after=1", nil)
	request.Header.Set("Last-Event-ID", "2")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/event-stream" || response.Header().Get("X-Accel-Buffering") != "no" || response.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status=%d headers=%v", response.Code, response.Header())
	}
	if port.userID != "stream-user" || port.runID != "stream-run" || len(port.options) != 1 || port.options[0].SinceSeq != 2 {
		t.Fatalf("SSE read arguments=%#v", port)
	}
	body := response.Body.String()
	if strings.Contains(body, "id: 2\n") || strings.Count(body, "id: ") != 1 || !strings.Contains(body, "id: 3\nevent: agent_event\n") || !strings.Contains(body, "event: run_snapshot\n") {
		t.Fatalf("SSE cursor framing=%s", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"status":"completed"`) && strings.Contains(line, `"events"`) {
			t.Fatalf("snapshot repeats events=%s", line)
		}
	}
	port.err = kernel.Forbidden("foreign run")
	denied := callAgentQueuePort(router, http.MethodGet, "/api/agent/runs/foreign/events", "")
	if denied.Code != http.StatusForbidden || strings.Contains(denied.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("foreign run status=%d body=%s", denied.Code, denied.Body.String())
	}
}

func TestAgentExecutionSSERejectsInvalidCursorBeforeReading(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		query  string
		header string
		status int
		after  int
	}{
		{"5", "2", http.StatusOK, 5},
		{"2", "5", http.StatusOK, 5},
		{"-1", "5", http.StatusBadRequest, 0},
		{"5", "invalid", http.StatusBadRequest, 0},
	} {
		port := &agentExecutionStreamStub{run: json.RawMessage(`{"status":"completed","revision":0}`)}
		router := gin.New()
		registerAgentEventStreamRoute(router.Group("/api"), &agentCurrentUserStub{user: agentPortTestUser("stream-user")}, port)
		request := httptest.NewRequest(http.MethodGet, "/api/agent/runs/run/events?after="+test.query, nil)
		request.Header.Set("Last-Event-ID", test.header)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("query=%q header=%q status=%d body=%s", test.query, test.header, response.Code, response.Body.String())
		}
		if test.status == http.StatusOK {
			if port.calls != 1 || len(port.options) != 1 || port.options[0].SinceSeq != test.after {
				t.Fatalf("cursor read=%#v", port)
			}
		} else if port.calls != 0 {
			t.Fatalf("invalid cursor caused %d run reads", port.calls)
		}
	}
}

type agentExecutionWorkerAuthStub struct {
	workerID    string
	leased      bool
	authErr     error
	grantCalls  int
	workerCalls int
	token       string
	userID      string
	runID       string
	owner       string
	epoch       int64
}

func (s *agentExecutionWorkerAuthStub) CheckAgentRunGrant(token, userID, runID, owner string, epoch int64) (string, bool) {
	s.grantCalls++
	s.token, s.userID, s.runID, s.owner, s.epoch = token, userID, runID, owner, epoch
	return s.workerID, s.leased
}

func (s *agentExecutionWorkerAuthStub) AuthenticateAgentWorker(id, token string) (*model.AgentWorker, error) {
	s.workerCalls++
	s.workerID, s.token = id, token
	return &model.AgentWorker{ID: id, UserID: "authenticated-tenant"}, s.authErr
}

func agentExecutionWorkerRequest(path, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer run-token")
	request.Header.Set("X-Agent-Identity", "worker")
	request.Header.Set("X-Agent-Worker-ID", "worker:slot")
	request.Header.Set("X-Agent-Session-Epoch", "7")
	request.Header.Set("X-Agent-User-ID", "header-tenant")
	request.Header.Set("X-Agent-Protocol-Version", internalAgentWireVersion)
	request.Header.Set("X-Pi-SDK-Version", internalAgentPiSDKVersion)
	request.Header.Set("X-Pi-Session-Format", internalAgentSessionFormat)
	return request
}

func TestInternalAgentExecutionGrantAndProtocolRejection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name     string
		workerID string
		leased   bool
		header   string
		value    string
		status   int
		reason   string
	}{
		{"valid", "worker", true, "", "", http.StatusNoContent, ""},
		{"invalid grant", "", false, "", "", http.StatusUnauthorized, ""},
		{"foreign identity", "other-worker", true, "", "", http.StatusUnauthorized, ""},
		{"invalid epoch", "worker", true, "X-Agent-Session-Epoch", "invalid", http.StatusUnauthorized, ""},
		{"lost lease", "worker", false, "", "", http.StatusForbidden, "agent_lease_lost"},
		{"old wire", "worker", true, "X-Agent-Protocol-Version", "old", http.StatusUpgradeRequired, "agent_protocol_mismatch"},
		{"old SDK", "worker", true, "X-Pi-SDK-Version", "old", http.StatusUpgradeRequired, "agent_protocol_mismatch"},
		{"old format", "worker", true, "X-Pi-Session-Format", "old", http.StatusUpgradeRequired, "agent_protocol_mismatch"},
		{"grant before protocol", "", false, "X-Agent-Protocol-Version", "old", http.StatusUnauthorized, ""},
		{"lease before protocol", "worker", false, "X-Agent-Protocol-Version", "old", http.StatusForbidden, "agent_lease_lost"},
	} {
		t.Run(test.name, func(t *testing.T) {
			port := &agentExecutionWorkerAuthStub{workerID: test.workerID, leased: test.leased}
			router := gin.New()
			writes := 0
			group := router.Group("/internal-agent", internalAgentAuth(port))
			group.POST("/runs/:id/messages", func(c *gin.Context) {
				writes++
				c.Status(http.StatusNoContent)
			})
			request := agentExecutionWorkerRequest("/internal-agent/runs/run/messages", `{}`)
			if test.header != "" {
				request.Header.Set(test.header, test.value)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.status || (test.reason != "" && !strings.Contains(response.Body.String(), `"reason":"`+test.reason+`"`)) {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if port.grantCalls != 1 || port.workerCalls != 0 || port.token != "run-token" || port.userID != "header-tenant" || port.runID != "run" || port.owner != "worker:slot" {
				t.Fatalf("grant arguments=%#v", port)
			}
			if test.header != "X-Agent-Session-Epoch" && port.epoch != 7 {
				t.Fatalf("epoch=%d", port.epoch)
			}
			if test.status == http.StatusNoContent && writes != 1 || test.status != http.StatusNoContent && writes != 0 {
				t.Fatalf("business calls=%d", writes)
			}
			if test.status == http.StatusUnauthorized && response.Body.Len() != 0 {
				t.Fatalf("401 body=%s", response.Body.String())
			}
		})
	}
}

type agentExecutionOwnerStub struct {
	allowed         bool
	workerID, owner string
}

func (s *agentExecutionOwnerStub) AgentWorkerOwnsOwner(workerID, owner string) bool {
	s.workerID, s.owner = workerID, owner
	return s.allowed
}

type agentExecutionLeaseStub struct {
	AgentWorkerLeasePort
	owner, userID string
	calls         int
	raw           json.RawMessage
}

func (s *agentExecutionLeaseStub) ClaimPiAgentForWorker(owner, userID string) (json.RawMessage, error) {
	s.owner, s.userID = owner, userID
	s.calls++
	if s.raw != nil {
		return s.raw, nil
	}
	return json.Marshal(struct {
		RunID  string `json:"runId"`
		UserID string `json:"userId"`
		Epoch  int64  `json:"piSessionLeaseEpoch"`
	}{"claimed-run", userID, 9})
}

func TestAgentExecutionRawStatePreservesUnknownFieldsAndNumbers(t *testing.T) {
	raw := json.RawMessage(`{"id":"raw-run","revision":7,"status":"completed","extension":{"integer":9007199254740993},"events":[{"seq":9,"payload":{"integer":9007199254740993,"newField":true}}]}`)
	frame, err := decodeAgentRunFrame(raw)
	if err != nil || len(frame.Events) != 1 || frame.Events[0].Seq != 9 {
		t.Fatalf("frame=%#v err=%v", frame, err)
	}
	if !strings.Contains(string(frame.Snapshot), `"integer":9007199254740993`) || strings.Contains(string(frame.Snapshot), `"events"`) {
		t.Fatalf("snapshot changed payload or repeated events: %s", frame.Snapshot)
	}
	if string(frame.Events[0].Raw) != `{"seq":9,"payload":{"integer":9007199254740993,"newField":true}}` {
		t.Fatalf("event changed: %s", frame.Events[0].Raw)
	}
	router := gin.New()
	port := &agentExecutionStreamStub{run: raw}
	registerAgentEventStreamRoute(router.Group("/api"), &agentCurrentUserStub{user: agentPortTestUser("raw-user")}, port)
	response := callAgentQueuePort(router, http.MethodGet, "/api/agent/runs/raw-run/events", "")
	if response.Code != http.StatusOK || strings.Count(response.Body.String(), `"integer":9007199254740993`) != 2 || !strings.Contains(response.Body.String(), "id: 9\nevent: agent_event\n") {
		t.Fatalf("raw SSE wire changed: %d %s", response.Code, response.Body.String())
	}
}

func TestAgentExecutionSSERejectsBrokenStateBeforeHeaders(t *testing.T) {
	for _, body := range []string{`null`, `[]`, `{`, `{}`, `{"revision":-1,"status":"running"}`, `{"revision":1,"status":"running","events":[{"seq":"bad"}]}`, `{"revision":1,"status":"running","events":[{}]}`} {
		router := gin.New()
		port := &agentExecutionStreamStub{run: json.RawMessage(body)}
		registerAgentEventStreamRoute(router.Group("/api"), &agentCurrentUserStub{user: agentPortTestUser("raw-user")}, port)
		response := callAgentQueuePort(router, http.MethodGet, "/api/agent/runs/run/events", "")
		if response.Code != http.StatusInternalServerError || strings.Contains(response.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatalf("bad state %q started stream: %d %s", body, response.Code, response.Body.String())
		}
	}
}

func TestAgentExecutionSSEUpdateErrorKeepsStreamErrorWire(t *testing.T) {
	for _, update := range []struct {
		raw json.RawMessage
		err error
	}{
		{json.RawMessage(`{"revision":"bad"}`), nil},
		{nil, errors.New("service read failed")},
	} {
		router := gin.New()
		port := &agentExecutionStreamStub{
			run:    json.RawMessage(`{"revision":1,"status":"completed","cleanupPending":true}`),
			update: update.raw, updateErr: update.err,
		}
		registerAgentEventStreamRoute(router.Group("/api"), &agentCurrentUserStub{user: agentPortTestUser("raw-user")}, port)
		response := callAgentQueuePort(router, http.MethodGet, "/api/agent/runs/run/events", "")
		body := response.Body.String()
		hasErrorEvent := strings.Contains(body, "event:error\n") || strings.Contains(body, "event: error\n")
		if response.Code != http.StatusOK || port.updateCalls != 1 || !hasErrorEvent || !strings.Contains(body, "Agent 状态读取失败") {
			t.Fatalf("stream error wire changed: calls=%d status=%d body=%s", port.updateCalls, response.Code, response.Body.String())
		}
	}
}

func TestAgentExecutionRunUpdateDistinguishesIdleAndError(t *testing.T) {
	sentinel := errors.New("read failed")
	if frame, err := decodeAgentRunUpdate(json.RawMessage(`{`), sentinel); frame != nil || !errors.Is(err, sentinel) {
		t.Fatalf("read error replaced: %#v %v", frame, err)
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage(" null \n")} {
		if frame, err := decodeAgentRunUpdate(raw, nil); frame != nil || err != nil {
			t.Fatalf("unchanged update became a frame: %#v %v", frame, err)
		}
	}
	if frame, err := decodeAgentRunUpdate(json.RawMessage{}, nil); frame != nil || err == nil {
		t.Fatalf("empty response hidden as idle: %#v %v", frame, err)
	}
	for _, status := range []string{"completed", "failed", "cancelled", "rejected"} {
		frame := &agentRunFrame{Status: status}
		if !agentRunStreamFinished(frame) {
			t.Fatalf("terminal %q kept stream open", status)
		}
		frame.CleanupPending = true
		if agentRunStreamFinished(frame) {
			t.Fatalf("terminal %q closed before cleanup", status)
		}
	}
	if agentRunStreamFinished(&agentRunFrame{Status: "running"}) {
		t.Fatal("active run closed stream")
	}
}

func TestInternalAgentExecutionRawClaimValidatesBeforeGrant(t *testing.T) {
	for _, body := range []string{`null`, `{"runId":"run"}`, `{"runId":"run","userId":"user","piSessionLeaseEpoch":0}`, `{"runId":"run","userId":"user","piSessionLeaseEpoch":"bad"}`, `{`} {
		router := gin.New()
		auth := &agentExecutionWorkerAuthStub{}
		leases := &agentExecutionLeaseStub{raw: json.RawMessage(body)}
		grants := &agentExecutionGrantStub{}
		group := router.Group("/internal-agent", internalAgentAuth(auth))
		registerInternalAgentLeaseRoutes(group, leases, &agentExecutionOwnerStub{allowed: true}, grants)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, agentExecutionWorkerRequest("/internal-agent/claim", `{"owner":"worker:slot"}`))
		want := http.StatusInternalServerError
		if body == "null" {
			want = http.StatusOK
			if !strings.Contains(response.Body.String(), `"run":null`) {
				t.Fatalf("idle claim wire=%s", response.Body.String())
			}
		}
		if response.Code != want || grants.calls != 0 {
			t.Fatalf("claim %q status=%d grants=%d body=%s", body, response.Code, grants.calls, response.Body.String())
		}
	}
}

func TestAgentExecutionRunHTTPPreservesRawEnvelope(t *testing.T) {
	raw := json.RawMessage(`{"id":"raw-run","extension":{"integer":9007199254740993},"events":[]}`)
	port := &agentExecutionStateStub{raw: raw}
	router := gin.New()
	registerAgentRunStateRoutes(router.Group("/api"), &agentCurrentUserStub{user: agentPortTestUser("raw-user")}, port)
	response := callAgentQueuePort(router, http.MethodGet, "/api/agent/runs/raw-run", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"run":`+string(raw)) {
		t.Fatalf("raw run lost wrapper or became a quoted string: %d %s", response.Code, response.Body.String())
	}
}

type agentExecutionStateStub struct {
	AgentRunStatePort
	raw json.RawMessage
}

func (s *agentExecutionStateStub) CloudAgentRun(string, string, ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	return s.raw, nil
}

type agentExecutionModelStub struct {
	AgentWorkerModelPort
	calls                int
	preflight            bool
	userID, runID, owner string
	request              json.RawMessage
}

func (s *agentExecutionModelStub) PiModelPreflight(userID, runID, owner string, request json.RawMessage) (json.RawMessage, error) {
	s.preflight = true
	return s.PiModelStep(userID, runID, owner, request)
}

func (s *agentExecutionModelStub) PiModelStep(userID, runID, owner string, request json.RawMessage) (json.RawMessage, error) {
	s.calls++
	s.userID, s.runID, s.owner, s.request = userID, runID, owner, request
	return json.RawMessage(`{"taskId":"task","result":{"integer":9007199254740993}}`), nil
}

func TestInternalAgentExecutionModelRawBoundaryKeepsStrictDecode(t *testing.T) {
	for _, path := range []string{"model-preflight", "model-steps"} {
		for _, body := range []string{`{"canonical":{"messages":[],"tools":[]}}`, `{"unknown":true}`, `{} {}`} {
			router := gin.New()
			port := &agentExecutionModelStub{}
			group := router.Group("/internal-agent", internalAgentAuth(&agentExecutionWorkerAuthStub{workerID: "worker", leased: true}))
			registerInternalAgentModelRoutes(group, port)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, agentExecutionWorkerRequest("/internal-agent/runs/run/"+path, body))
			if body != `{"canonical":{"messages":[],"tools":[]}}` {
				if response.Code != http.StatusBadRequest || port.calls != 0 {
					t.Fatalf("invalid request reached model: %s %d calls=%d", body, response.Code, port.calls)
				}
				continue
			}
			if response.Code != http.StatusOK || port.calls != 1 || port.preflight != (path == "model-preflight") || port.userID != "header-tenant" || port.runID != "run" || port.owner != "worker:slot@7" {
				t.Fatalf("model boundary arguments changed: status=%d port=%#v", response.Code, port)
			}
			var request service.PiModelStepRequest
			if err := json.Unmarshal(port.request, &request); err != nil {
				t.Fatalf("decode model request: %s %v", port.request, err)
			}
			var canonical struct {
				Messages []json.RawMessage `json:"messages"`
				Tools    []json.RawMessage `json:"tools"`
			}
			if err := json.Unmarshal(request.Canonical, &canonical); err != nil || canonical.Messages == nil || canonical.Tools == nil {
				t.Fatalf("model request lost typed values: %s %v", port.request, err)
			}
			if !strings.Contains(response.Body.String(), `"result":{"integer":9007199254740993}`) {
				t.Fatalf("model raw response changed: %s", response.Body.String())
			}
		}
	}
}

type agentExecutionGrantStub struct {
	workerID, owner, userID, runID string
	epoch                          int64
	calls                          int
}

func (s *agentExecutionGrantStub) IssueAgentRunGrant(workerID, owner, userID, runID string, epoch int64) (string, error) {
	s.workerID, s.owner, s.userID, s.runID, s.epoch = workerID, owner, userID, runID, epoch
	s.calls++
	return "issued-run-grant", nil
}

func TestInternalAgentExecutionClaimOwnerAndTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, allowed := range []bool{false, true} {
		auth := &agentExecutionWorkerAuthStub{}
		owners := &agentExecutionOwnerStub{allowed: allowed}
		leases := &agentExecutionLeaseStub{}
		grants := &agentExecutionGrantStub{}
		router := gin.New()
		group := router.Group("/internal-agent", internalAgentAuth(auth))
		registerInternalAgentLeaseRoutes(group, leases, owners, grants)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, agentExecutionWorkerRequest("/internal-agent/claim", `{"owner":"worker:slot"}`))
		if owners.workerID != "worker" || owners.owner != "worker:slot" || auth.grantCalls != 0 || auth.workerCalls != 1 {
			t.Fatalf("owner=%#v auth=%#v", owners, auth)
		}
		if !allowed {
			if response.Code != http.StatusForbidden || leases.calls != 0 || grants.calls != 0 {
				t.Fatalf("rejected owner status=%d leases=%d grants=%d", response.Code, leases.calls, grants.calls)
			}
			continue
		}
		if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), `"runAuthorization":"issued-run-grant"`) {
			t.Fatalf("claim status=%d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
		}
		if leases.calls != 1 || leases.userID != "authenticated-tenant" || leases.owner != "worker:slot" || grants.calls != 1 || grants.userID != leases.userID || grants.runID != "claimed-run" || grants.epoch != 9 || grants.workerID != "worker" || grants.owner != leases.owner {
			t.Fatalf("claim=%#v grant=%#v", leases, grants)
		}
	}
}

type agentExecutionWorkerRuntimeStub struct {
	AgentWorkerRuntimePort
	calls int
}

func (s *agentExecutionWorkerRuntimeStub) PiCapacityReport(string, model.AgentCapacityReport) error {
	s.calls++
	return nil
}

func TestInternalAgentExecutionCapacityRejectsOwnerAndWorkerCredential(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, authErr := range []error{nil, errors.New("invalid credential")} {
		auth := &agentExecutionWorkerAuthStub{authErr: authErr}
		owners := &agentExecutionOwnerStub{}
		runtime := &agentExecutionWorkerRuntimeStub{}
		router := gin.New()
		group := router.Group("/internal-agent", internalAgentAuth(auth))
		registerInternalAgentWorkerRoutes(group, runtime, owners, nil)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, agentExecutionWorkerRequest("/internal-agent/capacity", `{"owner":"foreign:slot","capacity":1}`))
		want := http.StatusForbidden
		if authErr != nil {
			want = http.StatusUnauthorized
			if owners.workerID != "" || response.Body.Len() != 0 {
				t.Fatalf("credential failure reached owner or wrote body=%s", response.Body.String())
			}
		}
		if response.Code != want || runtime.calls != 0 {
			t.Fatalf("status=%d capacity writes=%d", response.Code, runtime.calls)
		}
	}
}

type agentExecutionRenewStub struct {
	AgentWorkerRunPort
	userID, runID, owner string
	err                  error
}

func (s *agentExecutionRenewStub) RenewPiAgentLease(userID, runID, owner string) error {
	s.userID, s.runID, s.owner = userID, runID, owner
	return s.err
}

func TestInternalAgentExecutionRenewPreservesOwnerEpoch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auth := &agentExecutionWorkerAuthStub{workerID: "worker", leased: true}
	runs := &agentExecutionRenewStub{}
	grants := &agentExecutionGrantStub{}
	router := gin.New()
	group := router.Group("/internal-agent", internalAgentAuth(auth))
	registerInternalAgentRunRoutes(group, runs, grants)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, agentExecutionWorkerRequest("/internal-agent/runs/run/renew", ""))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), `"renewed":true`) {
		t.Fatalf("renew status=%d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
	}
	if runs.userID != "header-tenant" || runs.runID != "run" || runs.owner != "worker:slot@7" || grants.workerID != "worker" || grants.owner != "worker:slot" || grants.userID != runs.userID || grants.runID != runs.runID || grants.epoch != 7 || grants.calls != 1 {
		t.Fatalf("renew=%#v grant=%#v", runs, grants)
	}
	runs.err = kernel.AgentLeaseLost("lease changed during renewal")
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, agentExecutionWorkerRequest("/internal-agent/runs/run/renew", ""))
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), `"reason":"agent_lease_lost"`) || grants.calls != 1 {
		t.Fatalf("failed renew status=%d grants=%d body=%s", denied.Code, grants.calls, denied.Body.String())
	}
}
