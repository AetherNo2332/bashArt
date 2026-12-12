package mediaflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/agent/checkpointpatch"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider"
	textprovider "yingce/backend/internal/provider/text"
)

var ErrInspectionBudget = errors.New("cloud agent image inspection budget exhausted")

type inspectionArgs struct {
	NodeID  string         `json:"nodeId"`
	Purpose string         `json:"purpose"`
	Refresh bool           `json:"refresh"`
	Summary map[string]any `json:"summary"`
	SHA256  string         `json:"sha256"`
}
type inspectionContext struct {
	state                     *mediaState
	args                      inspectionArgs
	document                  Document
	doc, node, reference      map[string]any
	summary                   map[string]any
	sha, key, signature, mime string
	refresh, cacheMatches     bool
	imageNodes                int
	call                      Call
}

// InspectImage stages the inspection changes before handing its receipt back to
// the caller. Applying the changes does not persist the run.
func (r *Runtime) InspectImage(userID, canvasID string, call Call, snapshot func() (json.RawMessage, error), apply func([]checkpointpatch.Change) error) (Inspection, error) {
	if r == nil || snapshot == nil || apply == nil {
		return Inspection{}, ErrUnavailable
	}
	raw, err := snapshot()
	if err != nil {
		return Inspection{}, err
	}
	result, commit, err := r.inspectImage(Run{Identity: Identity{UserID: userID}, CanvasID: canvasID, Checkpoint: raw}, call)
	if err != nil {
		return Inspection{}, err
	}
	if err := apply(commit.Changes); err != nil {
		return Inspection{}, err
	}
	return result, nil
}

func (r *Runtime) inspectImage(run Run, call Call) (Inspection, Commit, error) {
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return Inspection{}, Commit{}, err
	}
	ctx, err := r.prepareInspectionContext(run, state, call)
	if err != nil {
		return Inspection{}, Commit{}, err
	}
	result, err := ctx.inspect()
	if err != nil {
		return Inspection{}, Commit{}, err
	}
	used := state.cloudAgentImageInspectionCalls()
	if result.Summary == nil {
		used++
	}
	total := provider.VisionInspectionBudget(ctx.imageNodes)
	result.Receipt["inspectionBudget"] = map[string]any{"usedCalls": used, "totalCalls": total, "remainingCalls": max(total-used, 0), "maxImagesPerRequest": state.VisionBatchBudget.MaxImages, "maxCostPerRequest": state.VisionBatchBudget.MaxCost, "comparisonSupported": state.VisionBatchBudget.MaxImages >= 2}
	receipt, err := json.Marshal(result.Receipt)
	if err != nil {
		return Inspection{}, Commit{}, err
	}
	var summary json.RawMessage
	if result.Summary != nil {
		summary, err = json.Marshal(result.Summary)
		if err != nil {
			return Inspection{}, Commit{}, err
		}
	}
	commit, err := state.commit()
	return Inspection{Receipt: receipt, ImageURL: result.ImageURL, ResourceSHA: result.ResourceSHA, Summary: summary, CacheKey: result.CacheKey}, commit, err
}
func (r *Runtime) prepareInspectionContext(run Run, state *mediaState, call Call) (*inspectionContext, error) {
	ctx := &inspectionContext{state: state, call: call}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &ctx.args); err != nil {
		return nil, kernel.BadAuthRequest("看图工具参数无效，请按当前 schema 指定节点和观察用途")
	}
	a := ctx.args
	if a.Purpose != "" && a.Purpose != "inspect" && a.Purpose != "compare" {
		return nil, cloudAgentFieldError("purpose", "invalid_value", "purpose 必须是 inspect 或 compare")
	}
	if err := validateCloudAgentID(a.NodeID, "图片节点ID", 80); err != nil {
		return nil, err
	}
	if a.Summary != nil {
		raw, err := json.Marshal(a.Summary)
		if err != nil {
			return nil, err
		}
		ctx.summary, err = normalizeVisionSummary(raw)
		if err != nil {
			return nil, err
		}
	}
	document, err := r.deps.Documents.ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return nil, err
	}
	ctx.document = document
	ctx.doc, err = object(document.Raw)
	if err != nil {
		return nil, err
	}
	for _, node := range objects(ctx.doc["nodes"]) {
		if text(node["type"]) == "image" {
			ctx.imageNodes++
		}
		if text(node["id"]) == a.NodeID {
			ctx.node = node
		}
	}
	if ctx.node == nil {
		return nil, kernel.BadAuthRequest("指定节点不在当前画布")
	}
	ctx.reference, _, err = r.reference(run.UserID, document.ProjectID, ctx.node)
	if err != nil {
		return nil, err
	}
	if err := r.validateInspectionResource(run, ctx); err != nil {
		return nil, err
	}
	ctx.sha, err = r.resourceSHA(run.UserID, text(ctx.reference["storageKey"]))
	if err != nil {
		return nil, fmt.Errorf("无法读取图片内容以校验视觉摘要: %w", err)
	}
	ctx.key = provider.VisionInspectionCacheKey(a.NodeID, text(ctx.reference["storageKey"]), document.Revision)
	ctx.signature = provider.VisionObservationSignature(text(ctx.reference["storageKey"]), ctx.reference["width"], ctx.reference["height"])
	ctx.refresh = a.Refresh || state.VisionRequestTail && a.Purpose == "compare"
	return ctx, nil
}
func (r *Runtime) validateInspectionResource(run Run, c *inspectionContext) error {
	c.mime = text(c.reference["mimeType"])
	if !strings.HasPrefix(strings.ToLower(c.mime), "image/") {
		return kernel.BadAuthRequest("该节点没有可查看的图片素材：只能查看已就绪的图片节点")
	}
	raw, err := r.deps.Models.CapabilityRaw(c.state.Request.ChannelID, c.state.Request.ChannelModelKey)
	if err != nil {
		return err
	}
	var config *generation.ModelCapabilityConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return err
	}
	if config == nil || !runops.TextVisionSupported(config.Text) {
		return kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	budget, err := runops.ResolveVisionBudget(config)
	if err != nil {
		return err
	}
	c.state.VisionBatchBudget = visionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}
	bytes, ok := c.reference["bytes"].(float64)
	if !ok || bytes < 0 || bytes != float64(int64(bytes)) {
		return kernel.BadAuthRequest("图片资源大小信息无效")
	}
	if textprovider.ImageRejectable(config.Text.References.MaxImageBytes) && int64(bytes) > textprovider.ImageCompressionMaxInput {
		return kernel.BadAuthRequest(textprovider.ImageOversizedMessage())
	}
	return nil
}
