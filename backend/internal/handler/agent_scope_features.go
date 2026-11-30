package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/service"
)

const (
	agentScopeFeatureCanvas    = "canvas"
	agentScopeFeatureSubagents = "subagents"
)

type agentScopeRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type agentSubagentFeatureState struct {
	Enabled      bool `json:"enabled"`
	WriteEnabled bool `json:"writeEnabled"`
}

type agentScopeFeatureConsentView struct {
	Scope    agentScopeRef             `json:"scope"`
	Feature  string                    `json:"feature"`
	Revision int64                     `json:"revision"`
	State    agentSubagentFeatureState `json:"state"`
}

type agentScopeFeatureConsentRequest struct {
	ExpectedRevision int64                     `json:"expectedRevision"`
	State            agentSubagentFeatureState `json:"state"`
}

func agentScopeFeatureUnsupported(message string, reason kernel.ErrorReason) error {
	err := kernel.BadAuthRequest(message)
	err.Reason = reason
	return err
}

func validateAgentScopeFeature(scopeType, key string) error {
	if scopeType != agentScopeFeatureCanvas {
		return agentScopeFeatureUnsupported("不支持的 Agent 业务范围", "agent_scope_unsupported")
	}
	if key != agentScopeFeatureSubagents {
		return agentScopeFeatureUnsupported("不支持的 Agent 特性", "agent_feature_unsupported")
	}
	return nil
}

func agentScopeFeatureView(scopeID string, view *service.AgentSubagentPolicyView) agentScopeFeatureConsentView {
	return agentScopeFeatureConsentView{
		Scope: agentScopeRef{Type: agentScopeFeatureCanvas, ID: scopeID}, Feature: agentScopeFeatureSubagents,
		Revision: view.Revision, State: agentSubagentFeatureState{Enabled: view.Enabled, WriteEnabled: view.WriteEnabled},
	}
}

// registerAgentScopeFeatureRoutes 是通用范围特性授权入口（P1 首批 canvas + subagents），
// 与旧 /agent/subagent-policy 共用同一行授权记录和 revision。
func registerAgentScopeFeatureRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/agent/scopes/:type/:id/features/:key", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := validateAgentScopeFeature(c.Param("type"), c.Param("key")); err != nil {
			failService(c, err)
			return
		}
		view, err := svc.AgentSubagentPolicy(user.ID, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, agentScopeFeatureView(view.CanvasID, view))
	})
	r.PUT("/agent/scopes/:type/:id/features/:key", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if err := validateAgentScopeFeature(c.Param("type"), c.Param("key")); err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req agentScopeFeatureConsentRequest
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
			fail(c, http.StatusBadRequest, err)
			return
		}
		view, err := svc.UpdateAgentSubagentPolicy(user.ID, service.AgentSubagentPolicyRequest{
			CanvasID: c.Param("id"), Enabled: req.State.Enabled, WriteEnabled: req.State.WriteEnabled, ExpectedRevision: req.ExpectedRevision,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, agentScopeFeatureView(view.CanvasID, view))
	})
}
