package app

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"strings"
	"unicode/utf8"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"

	agentqueue "yingce/backend/internal/agent/queue"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// QueueReadyGenerationContinuations turns every ready generation batch into at
// most one internal queued message. It reuses the existing conversation queue,
// dispatch, admission and lease machinery; it does not create a second run
// admission path.
func (s *Service) QueueReadyGenerationContinuations(limit int) (int, error) {
	// 失败、取消、停止路径在 source run 终态时可能留下仍在 collecting 的批次；
	// 这里统一收口，重启后第一轮派发就会修复。
	if _, err := s.repo.DetachOrphanAgentGenerationBatches(); err != nil {
		return 0, err
	}
	batches, err := s.repo.ReadyAgentGenerationBatches(limit)
	if err != nil || len(batches) == 0 {
		return 0, err
	}
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return 0, err
	}
	queued := 0
	var firstErr error
	for _, batch := range batches {
		ok, err := s.queueGenerationContinuation(batch, policy)
		if errors.Is(err, repository.ErrCreationConflict) {
			continue
		}
		if err != nil {
			// 一个批次的配额/存储拒绝必须只影响它自己：保留 ready 让下一周期
			// 重试，同时不让其它账号的续接与普通消息被跳过。
			if firstErr == nil {
				firstErr = err
			}
			// 公平扫描：失败批次让出扫描窗口，否则前 limit 条全失败会把后面的
			// 正常账号永久挡在窗口外。
			if touchErr := s.repo.TouchReadyAgentGenerationBatch(batch.UserID, batch.ID); touchErr != nil {
				log.Printf("[agent] rotate deferred generation batch %s: %v", batch.ID, touchErr)
			}
			log.Printf("[agent] generation continuation for batch %s deferred: %v", batch.ID, err)
			continue
		}
		if ok {
			queued++
		}
	}
	if queued > 0 {
		s.wakeAgentMessages()
	}
	return queued, firstErr
}

func (s *Service) queueGenerationContinuation(batch model.AgentGenerationBatch, policy platform.RuntimePolicySetting) (bool, error) {
	request, err := s.generationContinuationRequest(batch)
	if err != nil {
		return false, err
	}
	tasks, err := s.repo.AgentGenerationBatchTasks(batch.UserID, batch.ID)
	if err != nil {
		return false, err
	}
	prompt := cloudAgentGenerationContinuationPrompt(batch, tasks)
	request.Prompt = prompt
	request.IdempotencyKey = "generation-batch:" + batch.ID
	raw, err := json.Marshal(request)
	if err != nil {
		return false, err
	}
	fingerprint := cpapp.CreationHash(string(raw))
	row := &model.AgentQueuedMessage{
		ID:     agentqueue.MessageID("am", batch.UserID, request.IdempotencyKey),
		UserID: batch.UserID, CanvasID: batch.CanvasID, ConversationID: batch.ConversationID,
		IdempotencyKey: request.IdempotencyKey, Fingerprint: fingerprint,
		Mode: "queue", Kind: model.AgentQueuedMessageGenerationContinuation,
		RequestJSON: string(raw), Prompt: prompt,
	}
	queued := false
	err = s.repo.WithAgentConversation(batch.UserID, batch.ConversationID, func(tx *repository.Repository, q *model.AgentConversationQueue, _ *model.CloudAgentExecution) error {
		current, err := tx.AgentGenerationBatch(batch.UserID, batch.ID)
		if err != nil {
			return err
		}
		if current.Status != model.AgentGenerationBatchReady {
			return nil
		}
		usage, err := tx.UserStorageUsage(batch.UserID)
		if err != nil {
			return err
		}
		if err := taskmod.ValidateTaskDataGrowthQuota(usage, int64(len(raw)+len(prompt)+len(fingerprint)), policy.Resource); err != nil {
			return err
		}
		// Internal continuations bypass ordinary pending-count limits but still
		// pass storage quota and every normal run admission check.
		if err := tx.InsertAgentQueuedMessage(row, q, math.MaxInt, math.MaxInt); err != nil {
			return err
		}
		if row.Status != "queued" && row.Status != "dispatching" {
			return nil
		}
		updated, err := tx.QueueReadyAgentGenerationBatch(batch.UserID, batch.ID, row.ID)
		if err != nil {
			return err
		}
		if updated.Status != model.AgentGenerationBatchQueued || updated.QueuedMessageID != row.ID {
			return nil
		}
		queued = true
		return nil
	})
	return queued, agentMessageError(err)
}

func (s *Service) generationContinuationRequest(batch model.AgentGenerationBatch) (CloudAgentRequest, error) {
	var request CloudAgentRequest
	if strings.TrimSpace(batch.RequestJSON) != "" {
		if err := json.Unmarshal([]byte(batch.RequestJSON), &request); err != nil {
			return request, err
		}
		return request, nil
	}
	run, err := s.repo.CloudAgent(batch.UserID, batch.SourceRunID)
	if err != nil {
		return request, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return request, err
	}
	return state.Request, nil
}

// generationContinuationInstructionLimit 返回本批次允许登记的指令字符数。
// 批次大小来自实际登记行，指令加上头部、结尾和每个任务的身份行后一定装得进
// 运行提示词的同一上限，不需要放宽任何安全限制。
func generationContinuationInstructionLimit(expectedTasks int) int {
	return agentscheduler.InstructionLimit(cloudAgentPromptMaxRunes, expectedTasks)
}

func cloudAgentGenerationContinuationPrompt(batch model.AgentGenerationBatch, tasks []model.AgentGenerationBatchTask) string {
	continuationTasks := make([]agentscheduler.ContinuationTask, 0, len(tasks))
	for _, task := range tasks {
		continuationTasks = append(continuationTasks, agentscheduler.ContinuationTask{
			TaskID: task.TaskID, NodeID: task.NodeID, Mode: task.Mode, Title: task.Title, Status: task.Status,
		})
	}
	return agentscheduler.BuildPrompt(agentscheduler.ContinuationBatch{
		ID: batch.ID, ExpectedTasks: batch.ExpectedTasks, TerminalTasks: batch.TerminalTasks,
		ResultsJSON: batch.ResultsJSON, Instruction: batch.Instruction,
	}, continuationTasks, cloudAgentPromptMaxRunes)
}

// detachTerminatedGenerationBatch closes a still-collecting batch for a run that
// terminated without registering a continuation. It is idempotent and keeps the
// batch rows, task results and billing untouched.
func (s *Service) detachTerminatedGenerationBatch(repo *repository.Repository, userID, runID string) error {
	if repo == nil {
		return nil
	}
	return repo.DetachAgentGenerationBatchBySourceRun(userID, runID)
}

func runeCount(value string) int { return utf8.RuneCountInString(value) }
