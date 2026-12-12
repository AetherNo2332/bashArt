package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"yingce/backend/cmd/server/bootstrap"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// The only legacy JSON conversion boundary for Step13 HTTP consumers.
type commerceHTTP struct{ *bootstrap.Host }

func (h *commerceHTTP) Ready() error {
	if h == nil || h.Host == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	return nil
}

// Scope readiness is evaluated per consumer so an absent optional domain cannot
// panic through a promoted method or disable unrelated HTTP routes.
type commerceHTTPScope struct {
	*commerceHTTP
	available func() bool
}

func (h *commerceHTTPScope) Ready() error {
	if h == nil || h.commerceHTTP == nil {
		return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
	}
	if err := h.commerceHTTP.Ready(); err != nil {
		return err
	}
	if h.available == nil || !h.available() {
		return kernel.NewAppError(http.StatusServiceUnavailable, "领域服务未配置")
	}
	return nil
}
func newCommerceHTTPPorts(svc *bootstrap.Host) (handler.EcommercePorts, handler.ResourcePorts) {
	h := &commerceHTTP{Host: svc}
	catalog := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.EcommerceCatalogRuntime != nil }}
	creative := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.EcommerceCreativeApplication != nil }}
	agent := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.EcommerceAgentRuntime != nil }}
	planning := &commerceHTTPScope{commerceHTTP: h, available: func() bool {
		return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil && svc.EcommerceAgentRuntime != nil
	}}
	files := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	storage := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.StorageApplication != nil }}
	uploads := &commerceHTTPScope{commerceHTTP: h, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	return handler.EcommercePorts{
		Skills: catalog, Catalog: catalog, Planning: planning, Orchestration: creative, Creative: creative,
		Knowledge: &commerceHTTPScope{commerceHTTP: h, available: func() bool {
			return svc != nil && svc.EcommerceCatalogRuntime != nil && svc.EcommerceCreativeApplication != nil
		}},
		Review: catalog, Projects: catalog, Rounds: catalog,
		AgentPlanning: agent, AgentStream: agent, AgentCanvas: agent, AgentTasks: agent,
	}, handler.ResourcePorts{Uploads: uploads, Files: files, Grants: storage, Guard: storage}
}

func commerceHTTPJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(value)
	return json.RawMessage(data), err
}

func (h *commerceHTTP) EcommerceIndustryCategoriesRaw(actor *model.User, parent, query string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceIndustryCategories(actor, parent, query, page, limit))
}

func (h *commerceHTTP) EcommerceManagedSkillsRaw(actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceManagedSkills(actor))
}

func (h *commerceHTTP) EcommerceKnowledgeStatsRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceKnowledgeStats())
}

func (h *commerceHTTP) SyncEcommerceKnowledgeRaw(ctx context.Context, actor *model.User) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.SyncEcommerceKnowledge(ctx, actor))
}

func (h *commerceHTTP) EcommerceKnowledgeEntryPageRaw(actor *model.User, keyword, status string, page, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceKnowledgeEntryPage(actor, keyword, status, page, limit))
}

func (h *commerceHTTP) EcommerceAgentSettingRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceAgentSetting())
}

func (h *commerceHTTP) QuoteEcommerceAgentRaw(userID string, req ecommerceagent.Request) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.EcommerceAgentRuntime.QuoteEcommerceAgentRaw(userID, req)
}

func (h *commerceHTTP) HelpWriteEcommerceAgentRaw(ctx context.Context, userID, text, platform, language string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return h.Host.EcommerceAgentRuntime.HelpWriteEcommerceAgentRaw(ctx, userID, text, platform, language)
}

func (h *commerceHTTP) GenerateEcommerceAgentRaw(ctx context.Context, userID string, req ecommerceagent.Request, emit func(handler.EcommerceAgentEvent) error) (json.RawMessage, error) {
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
		var event handler.EcommerceAgentEvent
		if err := json.Unmarshal(raw, &event); err != nil {
			return err
		}
		return emit(event)
	})
}

func (h *commerceHTTP) EcommerceAgentCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceAgentRuntime.EcommerceAgentCanvas(userID, projectID))
}

func (h *commerceHTTP) EcommerceAgentTaskRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceAgentRuntime.EcommerceAgentTask(userID, runID))
}

func (h *commerceHTTP) LatestEcommerceAgentProjectTaskRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceAgentRuntime.LatestEcommerceAgentProjectTask(userID, projectID))
}

func (h *commerceHTTP) CancelEcommerceAgentRaw(userID, runID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.EcommerceAgentRuntime.CancelEcommerceAgent(userID, runID))
}

func (h *commerceHTTP) RecommendEcommerceCreativeDirectionsRaw(ctx context.Context, userID string, req ecommerceagent.DirectionsRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return commerceHTTPJSON(h.Host.RecommendEcommerceCreativeDirectionsContext(ctx, userID, req))
}

func (h *commerceHTTP) SelectEcommerceCreativeStyleRaw(ctx context.Context, userID, id string, req ecommerceagent.EcommerceStyleChoice) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	choice := service.EcommerceStyleChoice{DirectionID: req.DirectionID, Name: req.Name, Description: req.Description}
	return commerceHTTPJSON(h.Host.SelectEcommerceCreativeStyle(ctx, userID, id, choice))
}

func (h *commerceHTTP) CreateEcommercePlanningTaskRaw(userID, projectID string, raw json.RawMessage, traceID, requestID string) (*model.Task, error) {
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
	return createEcommercePlanningTask(h.Host, userID, projectID, req)
}

var _ handler.EcommerceSkillInstallPort = (*commerceHTTP)(nil)

var _ handler.EcommerceCatalogPort = (*commerceHTTP)(nil)

var _ handler.EcommercePlanningPort = (*commerceHTTP)(nil)

var _ handler.EcommerceOrchestrationPort = (*commerceHTTP)(nil)

var _ handler.EcommerceCreativePort = (*commerceHTTP)(nil)

var _ handler.EcommerceKnowledgePort = (*commerceHTTP)(nil)

var _ handler.EcommerceReviewPort = (*commerceHTTP)(nil)

var _ handler.EcommerceProjectPort = (*commerceHTTP)(nil)

var _ handler.EcommerceRoundPort = (*commerceHTTP)(nil)

var _ handler.EcommerceAgentPlanningPort = (*commerceHTTP)(nil)

var _ handler.EcommerceAgentStreamPort = (*commerceHTTP)(nil)

var _ handler.EcommerceAgentCanvasPort = (*commerceHTTP)(nil)

var _ handler.EcommerceAgentTaskPort = (*commerceHTTP)(nil)

var _ handler.ResourceUploadPort = (*commerceHTTP)(nil)

var _ handler.ResourceFilePort = (*commerceHTTP)(nil)

var _ handler.StorageGrantPort = (*commerceHTTP)(nil)

var _ handler.StorageGuardPort = (*commerceHTTP)(nil)

// Assert the scoped values actually returned to the router as well as the base
// adapter, so embedded-method changes cannot silently break HTTP wiring.
var (
	_ handler.EcommerceSkillInstallPort  = (*commerceHTTPScope)(nil)
	_ handler.EcommerceCatalogPort       = (*commerceHTTPScope)(nil)
	_ handler.EcommercePlanningPort      = (*commerceHTTPScope)(nil)
	_ handler.EcommerceOrchestrationPort = (*commerceHTTPScope)(nil)
	_ handler.EcommerceCreativePort      = (*commerceHTTPScope)(nil)
	_ handler.EcommerceKnowledgePort     = (*commerceHTTPScope)(nil)
	_ handler.EcommerceReviewPort        = (*commerceHTTPScope)(nil)
	_ handler.EcommerceProjectPort       = (*commerceHTTPScope)(nil)
	_ handler.EcommerceRoundPort         = (*commerceHTTPScope)(nil)
	_ handler.EcommerceAgentPlanningPort = (*commerceHTTPScope)(nil)
	_ handler.EcommerceAgentStreamPort   = (*commerceHTTPScope)(nil)
	_ handler.EcommerceAgentCanvasPort   = (*commerceHTTPScope)(nil)
	_ handler.EcommerceAgentTaskPort     = (*commerceHTTPScope)(nil)
	_ handler.ResourceUploadPort         = (*commerceHTTPScope)(nil)
	_ handler.ResourceFilePort           = (*commerceHTTPScope)(nil)
	_ handler.StorageGrantPort           = (*commerceHTTPScope)(nil)
	_ handler.StorageGuardPort           = (*commerceHTTPScope)(nil)
)

func (h *commerceHTTP) SaveEcommerceAgentCanvasRaw(userID, projectID string, raw json.RawMessage) (*model.EcommerceAgentCanvasVersion, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.EcommerceAgentRuntime == nil {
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
	return h.Host.EcommerceAgentRuntime.SaveEcommerceAgentCanvasRaw(userID, projectID, raw)
}

func (h *commerceHTTP) AnalyzeEcommerceAgent(ctx context.Context, userID string, req ecommerceagent.Request) (*ecommerceagent.Analysis, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	if h.Host.EcommerceAgentRuntime == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "电商 Agent 服务未配置")
	}
	return h.Host.EcommerceAgentRuntime.AnalyzeEcommerceAgent(ctx, userID, req)
}
