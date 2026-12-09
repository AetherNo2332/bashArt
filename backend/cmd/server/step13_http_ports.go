package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// The only legacy JSON conversion boundary for Step13 HTTP consumers.
type step13HTTP struct{ *service.Service }

func (h *step13HTTP) Ready() error {
	if h == nil || h.Service == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	return nil
}

// Scope readiness is evaluated per consumer so an absent optional domain cannot
// panic through a promoted method or disable unrelated HTTP routes.
type step13HTTPScope struct {
	*step13HTTP
	available func() bool
}

func (h *step13HTTPScope) Ready() error {
	if h == nil || h.step13HTTP == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	if err := h.step13HTTP.Ready(); err != nil {
		return err
	}
	if h.available == nil || !h.available() {
		return kernel.NewAppError(http.StatusServiceUnavailable, "领域服务未配置")
	}
	return nil
}
func newStep13HTTPPorts(svc *service.Service) (handler.EcommercePorts, handler.ResourcePorts) {
	h := &step13HTTP{Service: svc}
	catalog := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceCatalogRuntime != nil }}
	creative := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceCreativeApplication != nil }}
	agent := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.EcommerceAgentRuntime != nil }}
	planning := &step13HTTPScope{step13HTTP: h, available: func() bool {
		return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil && svc.EcommerceAgentRuntime != nil
	}}
	files := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	storage := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.StorageApplication != nil }}
	uploads := &step13HTTPScope{step13HTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	return handler.EcommercePorts{
		Skills: catalog, Catalog: catalog, Planning: planning, Orchestration: creative, Creative: creative,
		Knowledge: &step13HTTPScope{step13HTTP: h, available: func() bool {
			return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil
		}},
		Review: catalog, Projects: catalog, Rounds: catalog,
		AgentPlanning: agent, AgentStream: agent, AgentCanvas: agent, AgentTasks: agent,
	}, handler.ResourcePorts{Uploads: uploads, Files: files, Grants: storage, Guard: storage}
}

func step13JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

func (h *step13HTTP) EcommerceIndustryCategoriesRaw(actor *model.User, parent, query string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceIndustryCategories(actor, parent, query, page, limit))
}

func (h *step13HTTP) EcommerceManagedSkillsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceManagedSkills(actor))
}

func (h *step13HTTP) EcommerceKnowledgeStatsRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceKnowledgeStats())
}

func (h *step13HTTP) SyncEcommerceKnowledgeRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.SyncEcommerceKnowledge(ctx, actor))
}

func (h *step13HTTP) EcommerceKnowledgeEntryPageRaw(actor *model.User, keyword, status string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceKnowledgeEntryPage(actor, keyword, status, page, limit))
}

func (h *step13HTTP) EcommerceAgentSettingRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceAgentSetting())
}

func (h *step13HTTP) QuoteEcommerceAgentRaw(userID string, req ecommerceagent.Request) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.EcommerceAgentRuntime.QuoteEcommerceAgentRaw(userID, req)
}

func (h *step13HTTP) HelpWriteEcommerceAgentRaw(ctx context.Context, userID, text, platform, language string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Service.EcommerceAgentRuntime.HelpWriteEcommerceAgentRaw(ctx, userID, text, platform, language)
}

func (h *step13HTTP) GenerateEcommerceAgentRaw(ctx context.Context, userID string, req ecommerceagent.Request, emit func(handler.EcommerceAgentEvent) error) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	if emit == nil {
		return nil, kernel.BadAuthRequest("电商事件接收器不能为空")
	}
	return h.Service.EcommerceAgentRuntime.GenerateEcommerceAgentRaw(ctx, userID, req, func(raw json.RawMessage) error {
		var event handler.EcommerceAgentEvent
		if err := json.Unmarshal(raw, &event); err != nil {
			return err
		}
		return emit(event)
	})
}

func (h *step13HTTP) EcommerceAgentCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceAgentRuntime.EcommerceAgentCanvas(userID, projectID))
}

func (h *step13HTTP) EcommerceAgentTaskRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceAgentRuntime.EcommerceAgentTask(userID, runID))
}

func (h *step13HTTP) LatestEcommerceAgentProjectTaskRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceAgentRuntime.LatestEcommerceAgentProjectTask(userID, projectID))
}

func (h *step13HTTP) CancelEcommerceAgentRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.EcommerceAgentRuntime.CancelEcommerceAgent(userID, runID))
}

func (h *step13HTTP) RecommendEcommerceCreativeDirectionsRaw(ctx context.Context, userID string, req ecommerceagent.DirectionsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step13JSON(h.Service.RecommendEcommerceCreativeDirectionsContext(ctx, userID, req))
}

func (h *step13HTTP) SelectEcommerceCreativeStyleRaw(ctx context.Context, userID, id string, req ecommerceagent.EcommerceStyleChoice) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	choice := service.EcommerceStyleChoice{DirectionID: req.DirectionID, Name: req.Name, Description: req.Description}
	return step13JSON(h.Service.SelectEcommerceCreativeStyle(ctx, userID, id, choice))
}

func (h *step13HTTP) CreateEcommercePlanningTaskRaw(userID, projectID string, raw json.RawMessage, traceID, requestID string) (*model.Task, error) {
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
	return step16CreateEcommercePlanningTask(h.Service, userID, projectID, req)
}

var _ handler.EcommerceSkillInstallPort = (*step13HTTP)(nil)

var _ handler.EcommerceCatalogPort = (*step13HTTP)(nil)

var _ handler.EcommercePlanningPort = (*step13HTTP)(nil)

var _ handler.EcommerceOrchestrationPort = (*step13HTTP)(nil)

var _ handler.EcommerceCreativePort = (*step13HTTP)(nil)

var _ handler.EcommerceKnowledgePort = (*step13HTTP)(nil)

var _ handler.EcommerceReviewPort = (*step13HTTP)(nil)

var _ handler.EcommerceProjectPort = (*step13HTTP)(nil)

var _ handler.EcommerceRoundPort = (*step13HTTP)(nil)

var _ handler.EcommerceAgentPlanningPort = (*step13HTTP)(nil)

var _ handler.EcommerceAgentStreamPort = (*step13HTTP)(nil)

var _ handler.EcommerceAgentCanvasPort = (*step13HTTP)(nil)

var _ handler.EcommerceAgentTaskPort = (*step13HTTP)(nil)

var _ handler.ResourceUploadPort = (*step13HTTP)(nil)

var _ handler.ResourceFilePort = (*step13HTTP)(nil)

var _ handler.StorageGrantPort = (*step13HTTP)(nil)

var _ handler.StorageGuardPort = (*step13HTTP)(nil)

// Assert the scoped values actually returned to the router as well as the base
// adapter, so embedded-method changes cannot silently break HTTP wiring.
var (
	_ handler.EcommerceSkillInstallPort  = (*step13HTTPScope)(nil)
	_ handler.EcommerceCatalogPort       = (*step13HTTPScope)(nil)
	_ handler.EcommercePlanningPort      = (*step13HTTPScope)(nil)
	_ handler.EcommerceOrchestrationPort = (*step13HTTPScope)(nil)
	_ handler.EcommerceCreativePort      = (*step13HTTPScope)(nil)
	_ handler.EcommerceKnowledgePort     = (*step13HTTPScope)(nil)
	_ handler.EcommerceReviewPort        = (*step13HTTPScope)(nil)
	_ handler.EcommerceProjectPort       = (*step13HTTPScope)(nil)
	_ handler.EcommerceRoundPort         = (*step13HTTPScope)(nil)
	_ handler.EcommerceAgentPlanningPort = (*step13HTTPScope)(nil)
	_ handler.EcommerceAgentStreamPort   = (*step13HTTPScope)(nil)
	_ handler.EcommerceAgentCanvasPort   = (*step13HTTPScope)(nil)
	_ handler.EcommerceAgentTaskPort     = (*step13HTTPScope)(nil)
	_ handler.ResourceUploadPort         = (*step13HTTPScope)(nil)
	_ handler.ResourceFilePort           = (*step13HTTPScope)(nil)
	_ handler.StorageGrantPort           = (*step13HTTPScope)(nil)
	_ handler.StorageGuardPort           = (*step13HTTPScope)(nil)
)

func (h *step13HTTP) SaveEcommerceAgentCanvasRaw(userID, projectID string, raw json.RawMessage) (*model.EcommerceAgentCanvasVersion, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	// Preserve the former HTTP typed binding: missing canvas means its zero value,
	// and a wrong JSON shape is a client error before entering the application.
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var canvas ecommerceagent.PosterCanvas
	if err := json.Unmarshal(raw, &canvas); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	return h.Service.EcommerceAgentRuntime.SaveEcommerceAgentCanvasRaw(userID, projectID, raw)
}

func (h *step13HTTP) AnalyzeEcommerceAgent(ctx context.Context, userID string, req ecommerceagent.Request) (*ecommerceagent.Analysis, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Service.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	return h.Service.EcommerceAgentRuntime.AnalyzeEcommerceAgent(ctx, userID, req)
}
