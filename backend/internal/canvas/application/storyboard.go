package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/commands"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
)

func withLegacyCanvasScopes(principal identity.Principal) identity.Principal {
	if principal.HasCapability(identity.CapabilityRead) {
		principal.Scopes = append(principal.Scopes, "canvas.read")
	}
	if principal.HasCapability(identity.CapabilityWrite) {
		principal.Scopes = append(principal.Scopes, "canvas.write", "generation.submit")
	}
	return principal
}

// StoryboardSplitRequest 是调用方能给的全部输入；剧情、风格、角色与衔接镜头都由服务端读取。
type StoryboardSplitRequest struct {
	NodeID              string          `json:"nodeId"`
	RowIDs              []string        `json:"rowIds,omitempty"`
	Request             string          `json:"request,omitempty"`
	ShotCount           int             `json:"shotCount,omitempty"`
	ShotDurationSeconds int             `json:"shotDurationSeconds,omitempty"`
	SkillContext        string          `json:"skillContext,omitempty"`
	LogicalModelID      string          `json:"logicalModelId,omitempty"`
	Config              json.RawMessage `json:"config,omitempty"`
	// QuoteOnly 只组装提示词并报价，不提交任务、不改画布；确认费用后再以同样参数正式提交。
	QuoteOnly   bool   `json:"quoteOnly,omitempty"`
	QuoteHash   string `json:"quoteHash,omitempty"`
	OperationID string `json:"operationId,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
}

// StoryboardSplitResult 是提交（或报价）的回执。
type StoryboardSplitResult struct {
	TaskID  string              `json:"taskId,omitempty"`
	Quote   cpapp.CreationQuote `json:"quote"`
	RowIDs  []string            `json:"rowIds,omitempty"`
	Prompt  string              `json:"-"`
	Partial bool                `json:"partial"`
}

func (s *StoryboardApplication) SplitCanvasStoryboard(ctx context.Context, userID, canvasID string, req StoryboardSplitRequest) (result *StoryboardSplitResult, err error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	defer func() {
		var command *commands.Error
		if errors.As(err, &command) {
			status := 409
			if command.Reason == "invalid_operation" {
				status = 400
			}
			if command.Reason == "permission_denied" {
				status = 403
			}
			if command.Reason == "entity_deleted" {
				status = 404
			}
			err = &kernel.AppError{Status: status, Code: status, Reason: kernel.ErrorReason(command.Reason), Message: command.Message}
		}
	}()
	if !req.QuoteOnly && req.OperationID != "" {
		if replay, found, err := s.storyboardSplitReplay(ctx, userID, canvasID, req); found || err != nil {
			return replay, err
		}
	}
	plan, err := s.PrepareStoryboardSplit(ctx, userID, canvasID, req, nil)
	if err != nil {
		return nil, err
	}
	if req.QuoteOnly {
		return &plan.Result, nil
	}
	if req.QuoteHash == "" {
		return nil, cpapp.CreationConflict("请先确认拆镜报价")
	}
	if err := s.verifyStoryboardQuote(req.QuoteHash, plan.QuoteKey); err != nil {
		return nil, err
	}
	handle, err := s.host.SubmitStoryboard(ctx, plan)
	if err != nil {
		return nil, cpapp.CreationError(err)
	}
	plan.Result.TaskID = handle.TaskID
	s.host.WakeTaskDispatcher()
	return &plan.Result, nil
}

type StoryboardSplitPlan struct {
	Principal  identity.Principal
	Submission json.RawMessage
	Prepared   tasks.PreparedTask
	Result     StoryboardSplitResult
	Signature  string
	QuoteKey   string
}

func (s *StoryboardApplication) PrepareStoryboardSplit(ctx context.Context, userID, canvasID string, req StoryboardSplitRequest, admission *cpapp.Admission) (*StoryboardSplitPlan, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := validateStoryboardSplitRequest(req); err != nil {
		return nil, err
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" {
		clientID = "storyboard-split"
	}
	// 主体只能由 authz 铸造；统一走 app 的 TaskPrincipal，账号缺失或不可用时
	// fail closed，不在这里从 userID 反推 owner 主体。
	principal, err := s.host.TaskPrincipal(userID)
	if err != nil {
		return nil, err
	}
	principal = withLegacyCanvasScopes(principal)
	principal.ClientID = clientID
	cs := s.host
	snapshot, err := cs.ReadSnapshot(ctx, principal, canvasID)
	if err != nil {
		return nil, err
	}
	var document commands.Document
	if err := json.Unmarshal(snapshot.Document, &document); err != nil {
		return nil, err
	}
	scope, err := commands.PlanStoryboardSplitScope(document, req.NodeID, req.RowIDs)
	if err != nil {
		return nil, err
	}
	prompt, err := commands.BuildStoryboardSplitPrompt(document, req.NodeID, scope, commands.StoryboardSplitPromptInput{Request: req.Request, ShotCount: req.ShotCount, ShotDurationSeconds: req.ShotDurationSeconds, SkillContext: req.SkillContext})
	if err != nil {
		return nil, err
	}
	config := storyboardSafeConfig(req.Config)
	input := map[string]any{"mode": "text", "prompt": prompt, "config": config, "metadata": map[string]any{"nodeId": req.NodeID, "storyboardSplit": map[string]any{"request": req.Request, "shotCount": float64(req.ShotCount), "shotDurationSeconds": float64(req.ShotDurationSeconds), "skillContext": req.SkillContext}}}
	operationID := strings.TrimSpace(req.OperationID)
	if operationID == "" {
		operationID = "storyboard-split:" + kernel.NewID()
	}
	plan := &StoryboardSplitPlan{Principal: principal, Submission: marshalRaw(tasks.SubmitRequest{
		Command:      commands.Command{Protocol: commands.ProtocolVersion, CanvasID: canvasID, DocumentEpoch: snapshot.DocumentEpoch, ClientID: clientID, OperationID: operationID, BaseRevision: snapshot.Revision},
		TargetNodeID: req.NodeID, Task: tasks.TaskRequest{Mode: "text", Type: "canvas_text", Operation: "storyboard", Prompt: prompt, LogicalModelID: req.LogicalModelID, Input: input},
		Consumer: tasks.Consumer{Kind: "storyboard_document", RowIDs: scope.RowIDs},
	}), Result: StoryboardSplitResult{RowIDs: scope.RowIDs, Prompt: prompt, Partial: len(scope.RowIDs) > 0}}
	plan.Prepared, err = s.freezeStoryboardTask(ctx, plan, input, canvasID, snapshot.DocumentEpoch, req, admission)
	if err != nil {
		return nil, err
	}

	plan.Prepared.Task.ProjectID, plan.Prepared.Task.CanvasID = canvasID, canvasID
	var normalized map[string]any
	if err := json.Unmarshal([]byte(plan.Prepared.Task.InputJSON), &normalized); err != nil {
		return nil, err
	}
	resolved, _ := normalized["config"].(map[string]any)
	plan.Signature, err = s.host.CreationPriceSignature(&plan.Prepared.Task, stringValue(resolved["channelId"]), stringValue(resolved["model"]))
	if err != nil {
		return nil, err
	}
	plan.Result.Quote = cpapp.CreationQuoteFor(&plan.Prepared.Task, plan.Prepared.BillingOrder, plan.Signature, time.Now().Add(5*time.Minute))
	_, quotedBoard, _, err := storyboardagent.NodeFromDocument(map[string]any(document), req.NodeID)
	if err != nil {
		return nil, err
	}
	plan.QuoteKey = storyboardHash([]any{quotedBoard, userID, canvasID, snapshot.DocumentEpoch, req.NodeID, scope.RowIDs, prompt, config, req.LogicalModelID, plan.Result.Quote.QuoteHash})
	plan.Result.Quote.QuoteHash, err = s.signStoryboardQuote(plan.QuoteKey, plan.Result.Quote.ExpiresAt)
	return plan, err
}

type storyboardQuoteClaims struct {
	Key     string `json:"key"`
	Expires int64  `json:"expires"`
}

func (s *StoryboardApplication) storyboardQuoteMAC(payload string) (string, error) {
	key, err := s.host.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("storyboard-quote\n" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
func (s *StoryboardApplication) signStoryboardQuote(key string, expires time.Time) (string, error) {
	raw, err := json.Marshal(storyboardQuoteClaims{Key: key, Expires: expires.Unix()})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	signature, err := s.storyboardQuoteMAC(payload)
	return payload + "." + signature, err
}
func (s *StoryboardApplication) verifyStoryboardQuote(token, key string) error {
	invalid := cpapp.CreationConflict("拆镜报价已变化或过期，请重新确认费用")
	payload, signature, ok := strings.Cut(token, ".")
	if !ok {
		return invalid
	}
	expected, err := s.storyboardQuoteMAC(payload)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return invalid
	}
	var claims storyboardQuoteClaims
	if json.Unmarshal(raw, &claims) != nil || claims.Key != key || time.Now().Unix() >= claims.Expires {
		return invalid
	}
	return nil
}

func storyboardSplitRequestHash(req StoryboardSplitRequest) string {
	return storyboardHash([]any{req.NodeID, req.RowIDs, req.Request, req.ShotCount, req.ShotDurationSeconds, req.SkillContext, req.LogicalModelID, storyboardSafeConfig(req.Config)})
}
func (s *StoryboardApplication) storyboardSplitReplay(ctx context.Context, userID, canvasID string, req StoryboardSplitRequest) (*StoryboardSplitResult, bool, error) {
	client := strings.TrimSpace(req.ClientID)
	if client == "" {
		client = "storyboard-split"
	}
	// 回放与提交共用同一个 authz 铸造入口；主体缺失时不能继续读取绑定。
	principal, err := s.host.TaskPrincipal(userID)
	if err != nil {
		return nil, false, err
	}
	principal = withLegacyCanvasScopes(principal)
	principal.ClientID = client
	cs := s.host
	snapshot, err := cs.ReadSnapshot(ctx, principal, canvasID)
	if err != nil {
		return nil, false, err
	}
	binding, err := s.host.CanvasTaskBindingForOperation(userID, canvasID, snapshot.DocumentEpoch, userID, client, req.OperationID)
	if errors.Is(err, ErrBindingNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	task, err := s.host.TaskForUser(userID, binding.TaskID)
	if err != nil {
		return nil, false, err
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return nil, false, err
	}
	meta, _ := input["metadata"].(map[string]any)
	if meta["storyboardRequestHash"] != storyboardSplitRequestHash(req) {
		return nil, false, cpapp.CreationConflict("同一拆镜操作标识不能用于不同请求")
	}
	var order *model.BillingOrder
	if task.BillingOrderID != "" {
		order, err = s.host.BillingOrder(task.BillingOrderID)
		if err != nil {
			return nil, false, err
		}
	}
	return &StoryboardSplitResult{TaskID: task.ID, RowIDs: req.RowIDs, Partial: len(req.RowIDs) > 0, Quote: cpapp.CreationQuoteFor(task, order, "", time.Now())}, true, nil
}

func validateStoryboardSplitRequest(req StoryboardSplitRequest) error {
	if strings.TrimSpace(req.NodeID) == "" {
		return kernel.BadAuthRequest("缺少分镜节点")
	}
	if req.ShotCount < 0 || req.ShotCount > 100 || req.ShotDurationSeconds < 0 || req.ShotDurationSeconds > 60 || len(req.RowIDs) > 100 || len([]rune(req.SkillContext)) > 20000 {
		return kernel.BadAuthRequest("拆镜参数超出范围")
	}
	return nil
}
func (s *StoryboardApplication) freezeStoryboardTask(ctx context.Context, plan *StoryboardSplitPlan, input map[string]any, canvasID string, epoch string, req StoryboardSplitRequest, admission *cpapp.Admission) (tasks.PreparedTask, error) {
	// Admission can initialize the default user group. Freeze it outside the
	// canvas transaction so SQLite never opens a second write under ExecuteHost.
	frozenInput, err := taskmod.NormalizeInput(input)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	meta := frozenInput["metadata"].(map[string]any)
	delete(meta, "storyboardSplit")
	meta["canvasConsumer"], meta["canvasId"], meta["documentEpoch"] = "storyboard_document", canvasID, epoch
	meta["storyboardRequestHash"] = storyboardSplitRequestHash(req)
	var submission tasks.SubmitRequest
	if err := json.Unmarshal(plan.Submission, &submission); err != nil {
		return tasks.PreparedTask{}, err
	}
	frozenRequest := submission.Task
	frozenRequest.Input = frozenInput
	prepared, err := s.host.PrepareCanvasTask(ctx, plan.Principal, marshalRaw(frozenRequest), admission)
	if err != nil {
		return tasks.PreparedTask{}, err
	}
	return prepared, nil
}
