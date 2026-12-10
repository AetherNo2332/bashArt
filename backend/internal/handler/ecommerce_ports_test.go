package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

// The only legacy JSON conversion boundary for Step13 HTTP consumers.
type testStep13HTTP struct{ *bootstrap.Host }

func (h *testStep13HTTP) Ready() error {
	if h == nil || h.Host == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	return nil
}

// Scope readiness is evaluated per consumer so an absent optional domain cannot
// panic through a promoted method or disable unrelated HTTP routes.
type testStep13HTTPScope struct {
	*testStep13HTTP
	available func() bool
}

func (h *testStep13HTTPScope) Ready() error {
	if h == nil || h.testStep13HTTP == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	if err := h.testStep13HTTP.Ready(); err != nil {
		return err
	}
	if h.available == nil || !h.available() {
		return kernel.NewAppError(http.StatusServiceUnavailable, "领域服务未配置")
	}
	return nil
}
func testStep13HTTPPorts(svc *bootstrap.Host) (EcommercePorts, ResourcePorts) {
	h := &testStep13HTTP{Host: svc}
	catalog := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceCatalogRuntime != nil }}
	creative := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceCreativeApplication != nil }}
	agent := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceAgentRuntime != nil }}
	planning := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool {
		return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil && svc.EcommerceAgentRuntime != nil
	}}
	files := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	storage := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.StorageApplication != nil }}
	uploads := &testStep13HTTPScope{testStep13HTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	return EcommercePorts{
		Skills: catalog, Catalog: catalog, Planning: planning, Orchestration: creative, Creative: creative,
		Knowledge: &testStep13HTTPScope{testStep13HTTP: h, available: func() bool {
			return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil
		}},
		Review: catalog, Projects: catalog, Rounds: catalog,
		AgentPlanning: agent, AgentStream: agent, AgentCanvas: agent, AgentTasks: agent,
	}, ResourcePorts{Uploads: uploads, Files: files, Grants: storage, Guard: storage}
}

func testStep13JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

func (h *testStep13HTTP) EcommerceIndustryCategoriesRaw(actor *model.User, parent, query string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceIndustryCategories(actor, parent, query, page, limit))
}

func (h *testStep13HTTP) EcommerceManagedSkillsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceManagedSkills(actor))
}

func (h *testStep13HTTP) EcommerceKnowledgeStatsRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceKnowledgeStats())
}

func (h *testStep13HTTP) SyncEcommerceKnowledgeRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.SyncEcommerceKnowledge(ctx, actor))
}

func (h *testStep13HTTP) EcommerceKnowledgeEntryPageRaw(actor *model.User, keyword, status string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceKnowledgeEntryPage(actor, keyword, status, page, limit))
}

func (h *testStep13HTTP) EcommerceAgentSettingRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceAgentSetting())
}

func (h *testStep13HTTP) QuoteEcommerceAgentRaw(userID string, req ecommerceagent.Request) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.EcommerceAgentRuntime.QuoteEcommerceAgentRaw(userID, req)
}

func (h *testStep13HTTP) HelpWriteEcommerceAgentRaw(ctx context.Context, userID, text, platform, language string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.EcommerceAgentRuntime.HelpWriteEcommerceAgentRaw(ctx, userID, text, platform, language)
}

func (h *testStep13HTTP) GenerateEcommerceAgentRaw(ctx context.Context, userID string, req ecommerceagent.Request, emit func(EcommerceAgentEvent) error) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	if emit == nil {
		return nil, kernel.BadAuthRequest("电商事件接收器不能为空")
	}
	return h.Host.EcommerceAgentRuntime.GenerateEcommerceAgentRaw(ctx, userID, req, func(raw json.RawMessage) error {
		var event EcommerceAgentEvent
		if err := json.Unmarshal(raw, &event); err != nil {
			return err
		}
		return emit(event)
	})
}

func (h *testStep13HTTP) EcommerceAgentCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceAgentRuntime.EcommerceAgentCanvas(userID, projectID))
}

func (h *testStep13HTTP) EcommerceAgentTaskRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceAgentRuntime.EcommerceAgentTask(userID, runID))
}

func (h *testStep13HTTP) LatestEcommerceAgentProjectTaskRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceAgentRuntime.LatestEcommerceAgentProjectTask(userID, projectID))
}

func (h *testStep13HTTP) CancelEcommerceAgentRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.EcommerceAgentRuntime.CancelEcommerceAgent(userID, runID))
}

func (h *testStep13HTTP) RecommendEcommerceCreativeDirectionsRaw(ctx context.Context, userID string, req ecommerceagent.DirectionsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep13JSON(h.Host.RecommendEcommerceCreativeDirectionsContext(ctx, userID, req))
}

func (h *testStep13HTTP) SelectEcommerceCreativeStyleRaw(ctx context.Context, userID, id string, req ecommerceagent.EcommerceStyleChoice) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	choice := service.EcommerceStyleChoice{DirectionID: req.DirectionID, Name: req.Name, Description: req.Description}
	return testStep13JSON(h.Host.SelectEcommerceCreativeStyle(ctx, userID, id, choice))
}

func (h *testStep13HTTP) CreateEcommercePlanningTaskRaw(userID, projectID string, raw json.RawMessage, traceID, requestID string) (*model.Task, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateTaskRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&req); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, kernel.BadAuthRequest("任务请求包含多余 JSON 内容")
	}
	req.TraceID, req.RequestID = traceID, requestID
	return step16TestCreateEcommercePlanningTask(h.Host, userID, projectID, req)
}

// Match the cmd task consumer: creative admission owns planning validation and
// the installed task runtime owns quota, control binding and persistence.
func step16TestCreateEcommercePlanningTask(svc *bootstrap.Host, user, project string, req service.CreateTaskRequest) (*model.Task, error) {
	if svc == nil || svc.TaskApplication == nil || svc.EcommerceCreativeApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	raw, err = svc.EcommerceCreativeApplication.PreparePlanningAdmission(user, project, req.Type, raw)
	if err != nil {
		return nil, err
	}
	intent := taskapp.TaskIntent{ProjectID: project, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: raw, TraceID: req.TraceID, RequestID: req.RequestID}
	return svc.TaskApplication.CreateTask(user, intent, taskapp.SubmissionAuthority{})
}

var _ EcommerceSkillInstallPort = (*testStep13HTTP)(nil)

var _ EcommerceCatalogPort = (*testStep13HTTP)(nil)

var _ EcommercePlanningPort = (*testStep13HTTP)(nil)

var _ EcommerceOrchestrationPort = (*testStep13HTTP)(nil)

var _ EcommerceCreativePort = (*testStep13HTTP)(nil)

var _ EcommerceKnowledgePort = (*testStep13HTTP)(nil)

var _ EcommerceReviewPort = (*testStep13HTTP)(nil)

var _ EcommerceProjectPort = (*testStep13HTTP)(nil)

var _ EcommerceRoundPort = (*testStep13HTTP)(nil)

var _ EcommerceAgentPlanningPort = (*testStep13HTTP)(nil)

var _ EcommerceAgentStreamPort = (*testStep13HTTP)(nil)

var _ EcommerceAgentCanvasPort = (*testStep13HTTP)(nil)

var _ EcommerceAgentTaskPort = (*testStep13HTTP)(nil)

var _ ResourceUploadPort = (*testStep13HTTP)(nil)

var _ ResourceFilePort = (*testStep13HTTP)(nil)

var _ StorageGrantPort = (*testStep13HTTP)(nil)

var _ StorageGuardPort = (*testStep13HTTP)(nil)

var (
	_ EcommerceSkillInstallPort  = (*testStep13HTTPScope)(nil)
	_ EcommerceCatalogPort       = (*testStep13HTTPScope)(nil)
	_ EcommercePlanningPort      = (*testStep13HTTPScope)(nil)
	_ EcommerceOrchestrationPort = (*testStep13HTTPScope)(nil)
	_ EcommerceCreativePort      = (*testStep13HTTPScope)(nil)
	_ EcommerceKnowledgePort     = (*testStep13HTTPScope)(nil)
	_ EcommerceReviewPort        = (*testStep13HTTPScope)(nil)
	_ EcommerceProjectPort       = (*testStep13HTTPScope)(nil)
	_ EcommerceRoundPort         = (*testStep13HTTPScope)(nil)
	_ EcommerceAgentPlanningPort = (*testStep13HTTPScope)(nil)
	_ EcommerceAgentStreamPort   = (*testStep13HTTPScope)(nil)
	_ EcommerceAgentCanvasPort   = (*testStep13HTTPScope)(nil)
	_ EcommerceAgentTaskPort     = (*testStep13HTTPScope)(nil)
	_ ResourceUploadPort         = (*testStep13HTTPScope)(nil)
	_ ResourceFilePort           = (*testStep13HTTPScope)(nil)
	_ StorageGrantPort           = (*testStep13HTTPScope)(nil)
	_ StorageGuardPort           = (*testStep13HTTPScope)(nil)
)

func (h *testStep13HTTP) SaveEcommerceAgentCanvasRaw(userID, projectID string, raw json.RawMessage) (*model.EcommerceAgentCanvasVersion, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var canvas ecommerceagent.PosterCanvas
	if err := json.Unmarshal(raw, &canvas); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	return h.Host.EcommerceAgentRuntime.SaveEcommerceAgentCanvasRaw(userID, projectID, raw)
}

func (h *testStep13HTTP) AnalyzeEcommerceAgent(ctx context.Context, userID string, req ecommerceagent.Request) (*ecommerceagent.Analysis, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	return h.Host.EcommerceAgentRuntime.AnalyzeEcommerceAgent(ctx, userID, req)
}

func testEcommercePorts(svc *bootstrap.Host) EcommercePorts {
	ecommerce, _ := testStep13HTTPPorts(svc)
	return ecommerce
}
