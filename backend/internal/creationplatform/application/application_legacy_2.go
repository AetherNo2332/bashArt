package application

import (
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func validateCreationSubmissionScope(run *model.CreationRun, version int64, req taskIntent) error {
	if run.Status == "paused" || run.Status == "cancelled" || run.Status == "completed" {
		return creationConflict("请先恢复创作任务")
	}
	if req.Type == "canvas_text" || req.Type == "text" {
		if req.ProjectID != "" && req.ProjectID != run.CanvasID {
			return creationConflict("规划任务的画布关联不匹配")
		}
		return nil
	}
	if run.CanvasID == "" || req.ProjectID != run.CanvasID {
		return creationConflict("媒体任务必须提交到当前创作画布")
	}
	if run.ApprovedAt == nil || version != run.ApprovedProposalVersion || run.ApprovedProposalHash == "" {
		return creationConflict("请先确认当前方案")
	}
	var ops []creationCanvasOp
	_ = json.Unmarshal([]byte(run.ApprovedOperationsJSON), &ops)
	nodeID := stringValue(req.Input["nodeId"])
	metadata, _ := req.Input["metadata"].(map[string]any)
	if nodeID == "" {
		nodeID = stringValue(metadata["nodeId"])
	}
	for _, op := range ops {
		if op.ID != nodeID || nodeID == "" {
			continue
		}
		if op.Type != "add_node" && op.Type != "update_node" {
			continue
		}
		return validateApprovedCreationIntent(op, req)
	}
	return creationConflict("任务节点不在已批准方案范围内")
}
func (s *Application) prepareCreationSubmission(userID, id string, req creationRequest) (*CreationSubmissionOutput, error) {
	if req.ItemKey == "" || len(req.ItemKey) > 160 {
		return nil, kernel.BadAuthRequest("缺少稳定执行项键")
	}
	if strings.HasPrefix(req.ItemKey, "requote:") {
		return nil, kernel.BadAuthRequest("该执行项键由报价刷新接口保留")
	}
	run, err := s.store.CreationRun(userID, id)
	if err != nil {
		return nil, creationError(err)
	}
	if err = validateCreationGuard(run, req.CreationGuard); err != nil {
		return nil, err
	}
	if err = validateCreationSubmissionScope(run, req.ProposalVersion, req.Request); err != nil {
		return nil, err
	}
	item, original, err := s.buildCreationSubmission(userID, run, req.ItemKey, req.ProposalVersion, req.Request)
	if err != nil {
		return nil, err
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	err = s.store.MutateCreationRun(userID, id, func(current *model.CreationRun, repo RunTx) error {
		if e := validateCreationGuard(current, req.CreationGuard); e != nil {
			return e
		}
		if e := validateCreationSubmissionScope(current, req.ProposalVersion, original); e != nil {
			return e
		}
		items, e := repo.CreationSubmissions(userID, id)
		if e != nil {
			return e
		}
		for _, old := range items {
			if old.ItemKey == req.ItemKey {
				if old.RequestHash != item.RequestHash || old.ProposalVersion != item.ProposalVersion {
					return ErrCreationConflict
				}
				item = old
				return nil
			}
		}
		if e = repo.ValidateCreationStorage(userID, false, int64(len(item.RequestJSON)+len(item.QuoteJSON)+len(item.PriceSignature))); e != nil {
			return e
		}
		return repo.SaveCreationSubmission(&item)
	})
	if err != nil {
		return nil, creationError(err)
	}
	out := creationSubmissionOutput(item)
	return &out, nil
}

func (s *Application) buildCreationSubmission(userID string, run *model.CreationRun, itemKey string, proposalVersion int64, request taskIntent) (model.CreationSubmission, taskIntent, error) {
	// JSON normalization also isolates the immutable snapshot from mutable caller maps.
	b, err := json.Marshal(request)
	if err != nil {
		return model.CreationSubmission{}, taskIntent{}, err
	}
	var normalized taskIntent
	if err = json.Unmarshal(b, &normalized); err != nil {
		return model.CreationSubmission{}, normalized, err
	}
	task, order, signature, err := s.prepareCreationTask(userID, normalized)
	if err != nil {
		return model.CreationSubmission{}, normalized, err
	}
	expires := time.Now().Add(5 * time.Minute)
	quote := creationQuoteFor(task, order, signature, expires)
	quoteJSON, _ := json.Marshal(quote)
	requestJSON, _ := json.Marshal(normalized)
	item := model.CreationSubmission{ID: kernel.NewID(), UserID: userID, RunID: run.ID, ItemKey: itemKey, ProposalVersion: proposalVersion, ProposalHash: run.ApprovedProposalHash, RequestJSON: string(requestJSON), RequestHash: creationHash(normalized), QuoteJSON: string(quoteJSON), PriceSignature: signature, ExpiresAt: expires}
	return item, normalized, nil
}

// Refresh creates an unapproved successor. The old quote and approval remain immutable.
func (s *Application) refreshCreationSubmission(userID, id string, req creationRequest) (*CreationSubmissionOutput, error) {
	run, err := s.store.CreationRun(userID, id)
	if err != nil {
		return nil, creationError(err)
	}
	if err = validateCreationGuard(run, req.CreationGuard); err != nil {
		return nil, err
	}
	old, err := s.store.CreationSubmission(userID, id, req.SubmissionID)
	if err != nil {
		return nil, creationError(err)
	}
	if old.TaskID != nil {
		return nil, creationConflict("任务已提交，请查看原任务，不需要刷新报价")
	}
	successorKey := "requote:" + old.ID
	items, err := s.store.CreationSubmissions(userID, id)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ItemKey == successorKey {
			out := creationSubmissionOutput(item)
			return &out, nil
		}
	}
	if old.RevokedAt != nil {
		return nil, creationConflict("原方案已撤销，请重新准备生成项")
	}
	var request taskIntent
	if err = json.Unmarshal([]byte(old.RequestJSON), &request); err != nil {
		return nil, err
	}
	if err = validateCreationSubmissionScope(run, old.ProposalVersion, request); err != nil {
		return nil, err
	}
	if old.ProposalVersion > 0 && old.ProposalHash != run.ApprovedProposalHash {
		return nil, creationConflict("原方案已变化，请重新准备生成项")
	}
	item, normalized, err := s.buildCreationSubmission(userID, run, successorKey, old.ProposalVersion, request)
	if err != nil {
		return nil, err
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	err = s.store.MutateCreationRun(userID, id, func(current *model.CreationRun, repo RunTx) error {
		if e := validateCreationGuard(current, req.CreationGuard); e != nil {
			return e
		}
		fresh, e := repo.CreationSubmission(userID, id, old.ID)
		if e != nil {
			return e
		}
		if fresh.TaskID != nil {
			return creationConflict("任务已经提交，不能刷新报价")
		}
		all, e := repo.CreationSubmissions(userID, id)
		if e != nil {
			return e
		}
		for _, existing := range all {
			if existing.ItemKey == successorKey {
				item = existing
				return nil
			}
		}
		if fresh.RevokedAt != nil {
			return creationConflict("原报价已撤销")
		}
		if e = validateCreationSubmissionScope(current, fresh.ProposalVersion, normalized); e != nil {
			return e
		}
		if fresh.ProposalVersion > 0 && fresh.ProposalHash != current.ApprovedProposalHash {
			return ErrCreationConflict
		}
		if e = repo.ValidateCreationStorage(userID, false, int64(len(item.RequestJSON)+len(item.QuoteJSON)+len(item.PriceSignature))); e != nil {
			return e
		}
		now := time.Now()
		fresh.RevokedAt = &now
		if e = repo.SaveCreationSubmission(fresh); e != nil {
			return e
		}
		return repo.SaveCreationSubmission(&item)
	})
	if err != nil {
		return nil, creationError(err)
	}
	out := creationSubmissionOutput(item)
	return &out, nil
}

func (s *Application) approveCreationSubmissions(userID, id string, req creationRequest) (map[string]any, error) {
	if len(req.SubmissionIDs) == 0 || len(req.SubmissionIDs) > 20 {
		return nil, kernel.BadAuthRequest("请选择 1 到 20 项生成任务")
	}
	// Compute current prices before the write transaction; transaction checks their config signatures again.
	prepared := map[string]*model.Task{}
	signatures := map[string]string{}
	for _, sid := range req.SubmissionIDs {
		item, err := s.store.CreationSubmission(userID, id, sid)
		if err != nil {
			return nil, creationError(err)
		}
		var request taskIntent
		_ = json.Unmarshal([]byte(item.RequestJSON), &request)
		task, order, sig, err := s.prepareCreationTask(userID, request)
		if err != nil {
			return nil, err
		}
		if creationQuoteFor(task, order, sig, item.ExpiresAt).QuoteHash != creationSubmissionOutput(*item).Quote.QuoteHash {
			return nil, creationConflict("报价已变化，请重新准备并确认")
		}
		prepared[sid] = task
		signatures[sid] = sig
	}
	out := []CreationSubmissionOutput{}
	err := s.store.MutateCreationRun(userID, id, func(run *model.CreationRun, repo RunTx) error {
		if e := validateCreationGuard(run, req.CreationGuard); e != nil {
			return e
		}
		now := time.Now()
		for _, sid := range req.SubmissionIDs {
			item, e := repo.CreationSubmission(userID, id, sid)
			if e != nil {
				return e
			}
			if item.RevokedAt != nil || !item.ExpiresAt.After(now) {
				return creationConflict("报价已过期或撤销")
			}
			var request taskIntent
			_ = json.Unmarshal([]byte(item.RequestJSON), &request)
			if e = validateCreationSubmissionScope(run, item.ProposalVersion, request); e != nil {
				return e
			}
			if item.ProposalVersion > 0 && item.ProposalHash != run.ApprovedProposalHash {
				return ErrCreationConflict
			}
			if e = checkCreationPriceSignature(repo, prepared[sid], signatures[sid]); e != nil {
				return e
			}
			if item.ApprovedAt == nil {
				item.ApprovedAt = &now
				if e = repo.SaveCreationSubmission(item); e != nil {
					return e
				}
			}
			out = append(out, creationSubmissionOutput(*item))
		}
		return nil
	})
	return map[string]any{"submissions": out}, creationError(err)
}
func checkCreationPriceSignature(repo RunTx, task *model.Task, want string) error {
	var input map[string]any
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	config, _ := input["config"].(map[string]any)
	got, err := repo.CreationPriceSignature(task, stringValue(config["channelId"]), stringValue(config["model"]))
	if err != nil {
		return err
	}
	if got != want {
		return creationConflict("模型或价格配置已更新，请重新确认")
	}
	return nil
}
func (s *Application) executeCreationSubmission(userID, id string, req creationRequest) (*model.Task, error) {
	run, err := s.store.CreationRun(userID, id)
	if err != nil {
		return nil, creationError(err)
	}
	if err = validateCreationGuard(run, req.CreationGuard); err != nil {
		return nil, err
	}
	item, err := s.store.CreationSubmission(userID, id, req.SubmissionID)
	if err != nil {
		return nil, creationError(err)
	}
	if item.TaskID != nil {
		task, e := s.store.TaskForUser(userID, *item.TaskID)
		if e != nil {
			return nil, e
		}
		return taskOutput(*task), nil
	}
	var request taskIntent
	if err = json.Unmarshal([]byte(item.RequestJSON), &request); err != nil {
		return nil, err
	}
	if err = validateCreationSubmissionScope(run, item.ProposalVersion, request); err != nil {
		return nil, err
	}
	task, order, signature, err := s.prepareCreationTask(userID, request)
	if err != nil {
		return nil, err
	}
	if creationQuoteFor(task, order, signature, item.ExpiresAt).QuoteHash != creationSubmissionOutput(*item).Quote.QuoteHash {
		return nil, creationConflict("报价已变化，请重新确认")
	}
	var input map[string]any
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	if err = s.protectTaskSecrets(input); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(input)
	task.InputJSON = string(b)
	task.CreationSubmissionID = &item.ID
	if order != nil {
		task.BillingOrderID = order.ID
	}
	policy, err := s.policy.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	err = s.store.MutateCreationRun(userID, id, func(current *model.CreationRun, repo RunTx) error {
		if e := validateCreationGuard(current, req.CreationGuard); e != nil {
			return e
		}
		fresh, e := repo.CreationSubmission(userID, id, item.ID)
		if e != nil {
			return e
		}
		if fresh.TaskID != nil {
			existing, e := repo.TaskForUser(userID, *fresh.TaskID)
			if e != nil {
				return e
			}
			task = existing
			return nil
		}
		if fresh.ApprovedAt == nil || fresh.RevokedAt != nil || !fresh.ExpiresAt.After(time.Now()) {
			return creationConflict("任务尚未批准或报价已过期")
		}
		if e = validateCreationSubmissionScope(current, fresh.ProposalVersion, request); e != nil {
			return e
		}
		if fresh.ProposalVersion > 0 && fresh.ProposalHash != current.ApprovedProposalHash {
			return ErrCreationConflict
		}
		if e = checkCreationPriceSignature(repo, task, signature); e != nil {
			return e
		}
		if e = repo.CommitCreationTask(task, order, policy); e != nil {
			return e
		}
		fresh.TaskID = &task.ID
		if e = repo.SaveCreationSubmission(fresh); e != nil {
			return e
		}
		return nil
	})
	if err != nil {
		return nil, creationError(err)
	}
	return taskOutput(*task), nil
}
