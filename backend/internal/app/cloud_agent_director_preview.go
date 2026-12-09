package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	previs "yingce/backend/internal/canvas/previs"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/platform"

	agentread "yingce/backend/internal/agent/read"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// prepareCloudAgentDirectorPreview 校验场景、镜头与摄影机并冻结预演参数。
func prepareCloudAgentDirectorPreview(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentDirectorPreview, error) {
	args, err := cloudAgentDirectorDecode(call)
	if err != nil {
		return nil, err
	}
	if args.Template != "" || args.Title != "" || len(args.Patch) > 0 {
		return nil, cloudAgentFieldError("patch", "unexpected_field", "preview 只接受 nodeId、sceneId、shotId")
	}
	_, doc, err := previsagent.Canvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	scene, nodeID, err := cloudAgentDirectorResolveScene(doc, args)
	if err != nil {
		return nil, err
	}
	if scene == nil {
		return nil, cloudAgentFieldError("sceneId", "required", "preview 必须指定 sceneId 或已绑定场景的 nodeId")
	}
	if args.ExpectedSceneHash == "" {
		return nil, cloudAgentFieldError("target", "reread_required", cloudAgentRereadTargetMessage)
	}
	if args.ExpectedSceneHash != cpapp.CreationHash(scene) {
		return nil, cloudAgentStaleReadError("target", "导演场景已变化，请重新读取后再预演")
	}
	shotID := args.ShotID
	if shotID == "" {
		shotID = stringValue(scene["activeShotId"])
	}
	encoded, _ := json.Marshal(map[string]any{"sceneId": stringValue(scene["id"]), "shotId": shotID})
	inner := cloudAgentCall{ID: call.ID}
	inner.Function.Name, inner.Function.Arguments = cloudAgentDirectorTool, string(encoded)
	rawResult, err := canvasDirectorRules.Preview(repo, userID, canvasID, inner)
	if err != nil {
		return nil, err
	}
	fields := canvasReadPortObject(rawResult)
	return &cloudAgentDirectorPreview{
		CallID: call.ID, CanvasID: canvasID, NodeID: nodeID, SceneID: stringValue(fields["sceneId"]), ShotID: shotID,
		Duration: previs.NumberValue(fields["duration"], 5), FPS: int(previs.NumberValue(fields["fps"], 24)),
	}, nil
}

func cloudAgentDirectorPreviewPending(state *cloudAgentRuntime, call cloudAgentCall) bool {
	return state != nil && state.DirectorPreview != nil && state.DirectorPreview.CallID == call.ID && call.Function.Name == cloudAgentDirectorTool
}

func cloudAgentDirectorPreviewReceipt(preview *cloudAgentDirectorPreview, status string) map[string]any {
	return map[string]any{"action": "preview", "status": status, "requestId": preview.RequestID, "canvasId": preview.CanvasID, "nodeId": preview.NodeID, "sceneId": preview.SceneID, "shotId": preview.ShotID, "duration": preview.Duration, "fps": preview.FPS, "execution": "browser_previs_viewport"}
}

// startCloudAgentDirectorPreview 发出 director_open 并把调用挂起为 awaiting_viewport。
// 等待只在检查点里：浏览器回传或超时都由下一次推进处理。
func (s *Service) startCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		preview, err := prepareCloudAgentDirectorPreview(repo, run.UserID, state.Request.CanvasID, call)
		if err != nil {
			if !cloudAgentToolErrorIsBusiness(err) {
				return err
			}
			cloudAgentRecordToolResult(current, state, call, nil, err)
			return cloudAgentSave(current, state)
		}
		preview.RequestID = "dpv_" + cloudAgentID(run.UserID, run.ID+":director-preview:"+state.PiToolBatchTaskID+fmt.Sprintf(":%d:", state.Step)+call.ID)[2:]
		preview.Deadline = time.Now().UTC().Add(cloudAgentDirectorPreviewTimeout())
		state.DirectorPreview = preview
		state.event(run.ID, "director_open", cloudAgentDirectorOpenPayload(preview.CanvasID, preview.NodeID, preview.SceneID, preview.ShotID, "preview", preview.RequestID))
		receipt := cloudAgentDirectorPreviewReceipt(preview, "awaiting_viewport")
		receipt["callId"], receipt["toolName"], receipt["deadline"] = call.ID, call.Function.Name, preview.Deadline
		state.event(run.ID, "director_preview_requested", receipt)
		current.RuntimePhase, current.WaitKind, current.WaitID, current.WaitReason = "waiting_tool", cloudAgentDirectorPreviewWaitKind, preview.RequestID, cloudAgentDirectorPreviewWaitLabel
		return cloudAgentSave(current, state)
	})
}

// advanceCloudAgentDirectorPreview 只处理超时：未到期时什么都不写，保持挂起。
func (s *Service) advanceCloudAgentDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if time.Now().UTC().Before(state.DirectorPreview.Deadline) {
		return nil
	}
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		preview := state.DirectorPreview
		result := cloudAgentDirectorPreviewReceipt(preview, "timed_out")
		result["reason"], result["retryable"] = cloudAgentDirectorViewportReason, true
		result["guidance"] = "导演台页面未打开或未在时限内完成录制；请提示用户打开画布中的导演台后再预览，或继续其他工作"
		state.DirectorPreview = nil
		current.RuntimePhase, current.WaitKind, current.WaitID, current.WaitReason = "running", "", "", ""
		cloudAgentRecordToolResult(current, state, call, result, nil)
		return cloudAgentSave(current, state)
	})
}

// SubmitCloudAgentDirectorPreview 接收浏览器导演台的录制结果并恢复挂起的 director 调用。
// 运行归属、requestId 与资源归属都在这里校验；videoResourceId 与 errorMessage 必须二选一。
func (s *Service) SubmitCloudAgentDirectorPreview(userID, runID, requestID, videoResourceID, errorMessage string) error {
	notFound := &kernel.AppError{Status: kernel.CodeNotFound, Code: kernel.CodeNotFound, Reason: cloudAgentDirectorPreviewNotFound, Message: "导演台预演请求不存在或已过期"}
	requestID, videoResourceID, errorMessage = strings.TrimSpace(requestID), strings.TrimSpace(videoResourceID), strings.TrimSpace(errorMessage)
	if requestID == "" || len(requestID) > 120 {
		return notFound
	}
	if (videoResourceID == "") == (errorMessage == "") {
		return kernel.BadAuthRequest("videoResourceId 与 error 必须且只能提供一个")
	}
	if utf8.RuneCountInString(errorMessage) > cloudAgentDirectorPreviewErrorMax || strings.ContainsAny(errorMessage, "\x00\r\n") {
		return kernel.BadAuthRequest("error 无效")
	}
	defer s.wakeAgentTools()
	// 工具推进可能同时在写同一运行；revision 冲突时重读后再试，避免把并发误报给浏览器。
	for attempt := 0; ; attempt++ {
		err := s.submitCloudAgentDirectorPreviewOnce(userID, runID, requestID, videoResourceID, errorMessage, notFound)
		if !errors.Is(err, repository.ErrCreationConflict) || attempt >= 2 {
			return err
		}
	}
}

func (s *Service) submitCloudAgentDirectorPreviewOnce(userID, runID, requestID, videoResourceID, errorMessage string, notFound error) error {
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return notFound
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		// 无法解析的运行不可能有挂起的预演请求。
		return notFound
	}
	preview := state.DirectorPreview
	if cloudAgentRunTerminal(run.Status) || preview == nil || preview.RequestID != requestID || state.CallIndex >= len(state.Calls) || state.Calls[state.CallIndex].ID != preview.CallID || !time.Now().UTC().Before(preview.Deadline) {
		return notFound
	}
	call := state.Calls[state.CallIndex]
	var result map[string]any
	var toolErr error
	if videoResourceID != "" {
		resource, err := s.repo.ResourceForUser(userID, videoResourceID)
		if err != nil || resource == nil || resource.Status != model.ResourceStatusReady || resource.Size <= 0 || !strings.HasPrefix(resource.MimeType, "video/") {
			return kernel.BadAuthRequest("预演视频资源不存在、未就绪或不属于当前账号")
		}
		result = cloudAgentDirectorPreviewReceipt(preview, "completed")
		result["videoResourceId"] = resource.ID
		result["text"] = "导演台已在浏览器视口录制白模预演并保存为视频资源"
	} else {
		toolErr = kernel.BadAuthRequest("导演台预演录制失败：" + errorMessage)
	}
	return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state.DirectorPreview = nil
		current.RuntimePhase, current.WaitKind, current.WaitID, current.WaitReason = "running", "", "", ""
		cloudAgentRecordToolResult(current, &state, call, result, toolErr)
		return cloudAgentSave(current, &state)
	})
}

func cloudAgentDirectorPreviewAction(call cloudAgentCall) bool {
	var args struct {
		Action string `json:"action"`
	}
	return json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.Action == "preview"
}

type canvasDirectorHost struct{}

func (canvasDirectorHost) CharacterVersion(repo *repository.Repository, userID string, node json.RawMessage) (string, error) {
	character, err := cloudAgentResolveCharacter(repo, userID, "", canvasReadPortObject(node))
	if err != nil {
		return "", err
	}
	return character.Card.VersionID, nil
}

var canvasDirectorRules = func() *canvasruntime.DirectorRules {
	rules, err := canvasruntime.NewDirectorRules(canvasDirectorHost{})
	if err != nil {
		panic(err)
	}
	return rules
}()

type cloudAgentDirectorArgs = canvasruntime.DirectorArgs
type cloudAgentDirectorPreview = canvasruntime.DirectorPreview
type cloudAgentDirectorPlan = canvasruntime.DirectorPlanSnapshot

const (
	cloudAgentDirectorTool             = canvasruntime.DirectorTool
	cloudAgentDirectorPreviewDefault   = canvasruntime.DirectorPreviewDefault
	cloudAgentDirectorPreviewMax       = canvasruntime.DirectorPreviewMax
	cloudAgentDirectorViewportReason   = canvasruntime.DirectorViewportReason
	cloudAgentDirectorPreviewNotFound  = canvasruntime.DirectorPreviewNotFound
	cloudAgentDirectorPreviewErrorMax  = canvasruntime.DirectorPreviewErrorMax
	cloudAgentDirectorPreviewWaitKind  = canvasruntime.DirectorPreviewWaitKind
	cloudAgentDirectorPreviewWaitLabel = canvasruntime.DirectorPreviewWaitLabel
)

var cloudAgentDirectorPreviewTimeout = canvasruntime.DirectorPreviewTimeout
var cloudAgentDirectorDecode = canvasruntime.DirectorDecode
var cloudAgentDirectorRepairError = canvasruntime.DirectorRepairError

func cloudAgentDirectorResolveScene(doc map[string]any, args cloudAgentDirectorArgs) (map[string]any, string, error) {
	raw, nodeID, err := canvasruntime.DirectorResolveScene(canvasReadPortJSON(doc), args)
	if err != nil {
		return nil, "", err
	}
	if string(raw) == "null" {
		return nil, nodeID, nil
	}
	return canvasReadPortObject(raw), nodeID, nil
}
func cloudAgentDirectorRead(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasDirectorRules.Read(repo, userID, canvasID, call))
}
func prepareCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*cloudAgentDirectorPlan, error) {
	return canvasDirectorRules.PrepareMutation(repo, userID, canvasID, runID, call)
}
func applyCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder) (*cloudAgentDirectorPlan, any, error) {
	plan, raw, err := canvasDirectorRules.ApplyMutation(repo, userID, canvasID, runID, call, canvasRuleWriter{policy}, recorder)
	if err != nil {
		return nil, nil, err
	}
	result, err := canvasRuleResult(raw, nil)
	return plan, result, err
}
func cloudAgentDirectorToolSchema(readOnly bool) map[string]any {
	return canvasReadPortObject(canvasruntime.DirectorToolSchema(readOnly))
}
func cloudAgentDirectorContracts(schema map[string]any) {
	updated := canvasRuleMust[map[string]any](canvasruntime.DirectorContracts(canvasReadPortJSON(schema)))
	clear(schema)
	for key, value := range updated {
		schema[key] = value
	}
}
func cloudAgentDirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID string) map[string]any {
	return canvasReadPortObject(canvasruntime.DirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID))
}

var cloudAgentDirectorApprovalPreview = canvasruntime.DirectorApprovalPreview

func cloudAgentRecordDirectorRead(state *cloudAgentRuntime, fields map[string]any) {
	if state == nil {
		return
	}
	state.ServerSnapshotHashes = agentread.RecordDirectorRead(state.ServerSnapshotHashes, fields)
}

func cloudAgentDirectorCallWithRead(state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
	arguments, err := agentread.DirectorCallWithRead(state.ServerSnapshotHashes, call.Function.Arguments)
	if errors.Is(err, agentread.ErrDirectorRereadRequired) {
		return call, cloudAgentFieldError("target", "reread_required", cloudAgentRereadTargetMessage)
	}
	if err != nil {
		return call, err
	}
	call.Function.Arguments = arguments
	return call, nil
}

func cloudAgentDirectorApproval(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	if cloudAgentDirectorPreviewAction(call) {
		preview, err := prepareCloudAgentDirectorPreview(repo, userID, canvasID, call)
		if err != nil {
			return cloudAgentApprovalPreview{}, err
		}
		return cloudAgentApprovalPreview{Kind: "director", Title: "确认导演台预演", Description: "批准后会打开导演台，在浏览器视口录制白模预演视频；页面未打开时会超时返回。", Items: []cloudAgentApprovalPreviewItem{{Operation: "director_preview", NodeID: preview.NodeID, Summary: fmt.Sprintf("预演场景 %s 的镜头 %s", preview.SceneID, preview.ShotID)}}}, nil
	}
	plan, err := prepareCloudAgentDirectorMutation(repo, userID, canvasID, runID, call)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	return cloudAgentDirectorApprovalPreview(plan), nil
}
