package application

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type CreationGuard struct {
	ExecutionEpoch int64  `json:"executionEpoch"`
	Owner          string `json:"owner"`
}
type creationRequest struct {
	CreationGuard
	ClientKey            string             `json:"clientKey"`
	CanvasID             string             `json:"canvasId"`
	Revision             int64              `json:"revision"`
	ExpectedEpoch        int64              `json:"expectedEpoch"`
	State                map[string]any     `json:"state"`
	Status               string             `json:"status"`
	ProposalVersion      int64              `json:"proposalVersion"`
	Proposal             json.RawMessage    `json:"proposal"`
	Ops                  []creationCanvasOp `json:"ops"`
	ItemKey              string             `json:"itemKey"`
	Request              taskIntent         `json:"request"`
	SubmissionIDs        []string           `json:"submissionIds"`
	SubmissionID         string             `json:"submissionId"`
	ExpectedSnapshotHash string             `json:"expectedSnapshotHash"`
	Document             json.RawMessage    `json:"document"`
}
type CreationRunOutput struct {
	model.CreationRun
	State json.RawMessage `json:"state"`
}
type CreationQuote struct {
	Model              string          `json:"model"`
	BillingMode        string          `json:"billingMode"`
	Quantity           int64           `json:"quantity"`
	AmountMicrocredits int64           `json:"amountMicrocredits"`
	Estimated          bool            `json:"estimated"`
	ExpiresAt          time.Time       `json:"expiresAt"`
	QuoteHash          string          `json:"quoteHash"`
	Options            json.RawMessage `json:"options,omitempty"`
}
type CreationSubmissionOutput struct {
	model.CreationSubmission
	Quote CreationQuote `json:"quote"`
}
type CreationDetail struct {
	Run         CreationRunOutput          `json:"run"`
	Submissions []CreationSubmissionOutput `json:"submissions"`
}

func creationConflict(message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Message: message}
}
func creationError(err error) error {
	if errors.Is(err, ErrInsufficientCredits) {
		return kernel.BadAuthRequest("积分不足，请充值后重试")
	}
	if errors.Is(err, ErrActiveTaskLimit) {
		return kernel.BadAuthRequest("同时排队或运行的任务已达到上限")
	}
	if errors.Is(err, ErrLogicalModelUnavailable) {
		return creationConflict("模型已更新或停用，请重新准备报价")
	}
	if errors.Is(err, ErrCreationConflict) {
		return creationConflict("创作状态已变化，请重新读取后继续")
	}
	if errors.Is(err, ErrRunNotFound) {
		return &kernel.AppError{Status: 404, Code: 404, Message: "创作记录不存在或无权访问"}
	}
	return err
}
func creationHash(value any) string {
	b, _ := json.Marshal(value)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func creationRunOutput(run model.CreationRun) CreationRunOutput {
	state := map[string]any{}
	_ = json.Unmarshal([]byte(run.StateJSON), &state)
	return CreationRunOutput{run, marshalRaw(state)}
}
func creationSubmissionOutput(item model.CreationSubmission) CreationSubmissionOutput {
	var quote CreationQuote
	_ = json.Unmarshal([]byte(item.QuoteJSON), &quote)
	return CreationSubmissionOutput{item, quote}
}
func validateCreationGuard(run *model.CreationRun, guard CreationGuard) error {
	if guard.Owner == "" || run.ExecutionOwner != guard.Owner || run.ExecutionEpoch != guard.ExecutionEpoch || run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(time.Now()) {
		return creationConflict("执行控制权已过期，请在当前页面重新接管")
	}
	return nil
}
func validateCreationJSON(value any) error {
	b, err := json.Marshal(value)
	if err != nil || len(b) > 1<<20 {
		return kernel.BadAuthRequest("创作内容超过限制或格式无效")
	}
	var decoded any
	_ = json.Unmarshal(b, &decoded)
	var visit func(any) bool
	visit = func(v any) bool {
		switch item := v.(type) {
		case map[string]any:
			for key, child := range item {
				switch strings.ToLower(key) {
				case "apikey", "secretkey", "authorization", "cookie", "headers", "baseurl", "token", "accesstoken", "refresh_token":
					if child != nil && child != "" {
						return false
					}
				}
				if !visit(child) {
					return false
				}
			}
		case []any:
			for _, child := range item {
				if !visit(child) {
					return false
				}
			}
		case string:
			if strings.HasPrefix(item, "data:") || strings.Contains(item, "X-Amz-Signature=") || strings.Contains(item, "X-Tos-Signature=") {
				return false
			}
		}
		return true
	}
	if !visit(decoded) {
		return kernel.BadAuthRequest("创作记录不能包含密钥、内嵌媒体或临时签名链接")
	}
	return nil
}
func (s *Application) createCreationRun(userID string, req creationRequest) (*CreationDetail, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(req.ClientKey) == "" || len(req.ClientKey) > 120 {
		return nil, kernel.BadAuthRequest("缺少稳定会话键")
	}
	if err := validateCreationJSON(req.State); err != nil {
		return nil, err
	}
	if req.CanvasID != "" {
		if _, err := s.store.CanvasProjectForUser(userID, req.CanvasID); err != nil {
			return nil, creationError(err)
		}
	}
	b, _ := json.Marshal(req.State)
	run := model.CreationRun{ID: kernel.NewID(), UserID: userID, ClientKey: req.ClientKey, CreateHash: creationHash([]any{req.CanvasID, req.State}), CanvasID: req.CanvasID, Revision: 1, Status: "idle", StateJSON: string(b)}
	if old, e := s.store.CreationRunByClientKey(userID, req.ClientKey); e == nil {
		if old.CreateHash != run.CreateHash {
			return nil, creationConflict("同一会话键的内容不同")
		}
		return s.getCreationRun(userID, old.ID)
	} else if !errors.Is(e, ErrRunNotFound) {
		return nil, e
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	if err := s.store.ValidateCreationStorage(userID, true, int64(len(b))); err != nil {
		return nil, err
	}
	if err := s.store.CreateCreationRun(&run); err != nil {
		return nil, creationError(err)
	}
	return s.getCreationRun(userID, run.ID)
}
func (s *Application) getCreationRun(userID, id string) (*CreationDetail, error) {
	run, err := s.store.CreationRun(userID, id)
	if err != nil {
		return nil, creationError(err)
	}
	items, err := s.store.CreationSubmissions(userID, id)
	if err != nil {
		return nil, err
	}
	out := &CreationDetail{Run: creationRunOutput(*run), Submissions: []CreationSubmissionOutput{}}
	for _, item := range items {
		out.Submissions = append(out.Submissions, creationSubmissionOutput(item))
	}
	return out, nil
}
func (s *Application) listCreationRuns(userID string) (map[string]any, error) {
	items, err := s.store.CreationRuns(userID)
	out := []CreationRunOutput{}
	for _, run := range items {
		out = append(out, creationRunOutput(run))
	}
	return map[string]any{"runs": out}, err
}
func (s *Application) changeCreationRun(userID, id, action string, req creationRequest) (any, error) {
	if action == "save" || action == "proposal-approve" || action == "proposal-invalidate" {
		s.locker.Lock()
		defer s.locker.Unlock()
	}
	var out any
	err := s.store.MutateCreationRun(userID, id, func(run *model.CreationRun, repo RunTx) error {
		previousBytes := len(run.StateJSON) + len(run.ApprovedOperationsJSON) + len(run.ApprovedCanvasJSON)
		terminal, result, err := applyCreationRunAction(repo, userID, id, run, action, req, time.Now())
		if err != nil {
			return err
		}
		if terminal {
			out = result
			return nil
		}
		run.Revision++
		if action == "save" || action == "proposal-approve" {
			delta := int64(len(run.StateJSON) + len(run.ApprovedOperationsJSON) + len(run.ApprovedCanvasJSON) - previousBytes)
			if err := repo.ValidateCreationStorage(userID, false, delta); err != nil {
				return err
			}
		}
		out = creationRunOutput(*run)
		return nil
	})
	return out, creationError(err)
}

func creationSafeConfig(config map[string]any) map[string]any {
	safe := map[string]any{}
	for _, key := range []string{"channelId", "channelModelKey", "model", "priceTierId", "apiFormat", "interfaceType", "size", "quality", "transparentBackground", "count", "videoSeconds", "vquality", "videoGenerateAudio", "videoWatermark", "videoArkPrivateAssetUpload", "systemPrompt"} {
		if value, ok := config[key]; ok {
			safe[key] = value
		}
	}
	return safe
}

func (s *Application) prepareCreationTask(userID string, req taskIntent) (*model.Task, *model.BillingOrder, string, error) {
	expectedMode, config, err := validateCreationTaskIntent(req)
	if err != nil {
		return nil, nil, "", err
	}
	if expectedMode != "text" {
		if err := s.validateCreationImageReferences(userID, req); err != nil {
			return nil, nil, "", err
		}
	}
	if err := s.hydrateTaskMediaReferences(userID, req.Input); err != nil {
		return nil, nil, "", err
	}
	prepared := &PreparedTask{}

	task, err := s.prepareTask(userID, req, prepared)
	if err != nil {
		return nil, nil, "", err
	}
	var input map[string]any
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	resolved, _ := input["config"].(map[string]any)
	if err := validateResolvedCreationSpec(config, resolved); err != nil {
		return nil, nil, "", err
	}
	channelID := kernel.FirstNonEmpty(prepared.ChannelID, stringValue(resolved["channelId"]))
	if prepared.ChannelID == "" {
		if _, channelErr := s.store.SystemChannel(channelID); channelErr != nil {
			return nil, nil, "", channelErr
		}
	}
	if expectedMode == "text" {
		if err = s.validateCreationTextReferences(channelID, resolved, task, prepared); err != nil {
			return nil, nil, "", err
		}
	}
	sig, err := s.store.CreationPriceSignature(task, channelID, stringValue(resolved["model"]))
	return task, prepared.Order, sig, err
}
func creationQuoteFor(task *model.Task, order *model.BillingOrder, signature string, expires time.Time) CreationQuote {
	quote := CreationQuote{Model: task.Model, BillingMode: "free", Quantity: 1, ExpiresAt: expires}
	if order != nil {
		quote.BillingMode = order.BillingMode
		quote.Quantity = order.Quantity
		quote.AmountMicrocredits = order.AmountMicrocredits
		quote.Estimated = order.BillingMode == "token"
	}
	var input map[string]any
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	config, _ := input["config"].(map[string]any)
	options := map[string]any{}
	for _, key := range []string{"size", "videoSeconds", "vquality", "quality", "maxTokens"} {
		if value, ok := config[key]; ok {
			options[key] = value
		}
	}
	quote.Options = marshalRaw(options)
	quote.QuoteHash = creationHash([]any{signature, quote.BillingMode, quote.Quantity, quote.AmountMicrocredits, quote.Options})
	return quote
}
