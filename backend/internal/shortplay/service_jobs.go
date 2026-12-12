package shortplay

import (
	"context"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 短剧 job 的派发守卫与孤儿回收：新提交在任务创建事务内同时写入 Task 与 job.taskId；
// 旧版本或事务提交前崩溃才可能留下 running + 空 taskId 的行。

// OrphanGrace 是判定「提交后没记下 taskId」的静默期。
const OrphanGrace = time.Minute

var errTaskCreatedWithoutBinding = errors.New("短剧任务创建未在同一事务内绑定 job")

// submitTaskForJob 把任务创建与 job.taskId 绑定委托给组合层；绑定必须发生在任务创建事务内。
func (s *Service) submitTaskForJob(job *model.ShortplayJob, userID string, req TaskRequest, payloadJSON string) (*model.Task, error) {
	task, err := s.runtime.SubmitTaskForJob(job, userID, req, payloadJSON)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(job.TaskID) == "" {
		return nil, errTaskCreatedWithoutBinding
	}
	return task, nil
}

// RecoverJobTask 找回「已提交但没记下 taskId」的 job 的任务。
func (s *Service) RecoverJobTask(job *model.ShortplayJob) (bool, error) {
	owner, err := s.store.ShortplayByID(job.ShortplayID)
	if errors.Is(err, ErrNotFound) {
		return false, s.FailOrphanedJob(job, "短剧不存在或已删除，无法核对提交结果；未自动重发")
	}
	if err != nil {
		return false, err
	}
	taskType := JobTaskType(job.Kind)
	if taskType == "" {
		return false, s.FailOrphanedJob(job, "未知短剧 job 类型，无法核对提交结果；未自动重发")
	}
	tasks, err := s.store.ShortplayJobTasks(job.ID, owner.UserID, owner.ProjectID, taskType)
	if err != nil {
		return false, err
	}
	switch len(tasks) {
	case 0:
		return false, s.FailOrphanedJob(job,
			"提交后未记录任务号，按 metadata.shortplayJobId 未找到可信任务；结果待核对，未自动重发")
	case 1:
		applied := false
		linkErr := s.store.Transaction(func(tx Store) error {
			var err error
			applied, err = tx.LinkShortplayJobTask(job.ID, tasks[0].ID, time.Now().Add(-OrphanGrace))
			if err != nil || !applied {
				return err
			}
			return tx.RestoreShortplayJobMediaRunning(job)
		})
		if linkErr != nil {
			return false, linkErr
		}
		if !applied {
			return false, nil
		}
		job.TaskID = tasks[0].ID
		return true, nil
	default:
		ids := make([]string, 0, len(tasks))
		for _, task := range tasks {
			ids = append(ids, task.ID)
		}
		return false, s.FailOrphanedJob(job,
			"命中多条可信任务（"+strings.Join(ids, ",")+"）；结果待核对，未自动重发")
	}
}

// FailOrphanedJob 把孤儿 job 明确收口为 failed。
func (s *Service) FailOrphanedJob(job *model.ShortplayJob, lastError string) error {
	applied := false
	err := s.store.Transaction(func(tx Store) error {
		var err error
		applied, err = tx.FailOrphanedShortplayJob(job.ID, lastError, job.PayloadJSON, time.Now().Add(-OrphanGrace))
		if err != nil || !applied {
			return err
		}
		return projectJobMediaStatus(tx, job, job.PayloadJSON, ImageFailed)
	})
	if err != nil {
		return err
	}
	if applied {
		job.Status = JobFailed
		job.LastError = lastError
	}
	return nil
}

// FinishJob 让未绑定任务的提交失败与资产投影原子收口。
func (s *Service) FinishJob(job *model.ShortplayJob, status, lastError, payload string) error {
	if strings.TrimSpace(job.TaskID) != "" {
		return s.store.FinishShortplayJob(job.ID, status, lastError, payload)
	}
	return s.store.Transaction(func(tx Store) error {
		applied, err := tx.FinishUnboundShortplayJob(job.ID, status, lastError, payload)
		if err != nil || !applied || status != JobFailed {
			return err
		}
		return projectJobMediaStatus(tx, job, job.PayloadJSON, ImageFailed)
	})
}

func projectJobMediaStatus(store Store, job *model.ShortplayJob, payload, status string) error {
	switch job.Kind {
	case JobAssetImage:
		return store.UpdateShortplayAssetImageStatus(job.ShortplayID, ParseAssetImageJob(payload).AssetID, status)
	case JobAssetAudio:
		return store.UpdateShortplayAssetAudioStatus(job.ShortplayID, ParseAssetAudioJob(payload).AssetID, status)
	default:
		return nil
	}
}

// ApplyTaskResult 按任务号找回 job 并应用终态结果；重复投递按幂等忽略。
func (s *Service) ApplyTaskResult(ctx context.Context, shortplayID, ownerID, taskID string) error {
	if ctx == nil || ctx.Err() != nil {
		return errors.New("shortplay applier: context is not active")
	}
	owner, err := s.store.ShortplayByID(shortplayID)
	if err != nil || owner == nil {
		return errors.New("shortplay applier: shortplay work is not readable")
	}
	if owner.UserID != ownerID {
		return errors.New("shortplay applier: execution lease owner does not own the shortplay work")
	}
	job, done, err := s.jobForTask(owner.ID, taskID)
	if err != nil {
		return err
	}
	if done {
		return nil
	}
	switch job.Kind {
	case JobExtract:
		run := s.runExtractJob(job)
		return s.finishRun(job, run.Status, run.LastError, run.Payload)
	case JobAssetImage:
		_, project, asset, targetErr := s.imageJobTargets(job)
		if targetErr != nil {
			return targetErr
		}
		run := s.applyAssetImage(project, owner, job, asset)
		return s.finishRun(job, run.Status, run.LastError, run.Payload)
	case JobAssetAudio:
		_, project, asset, targetErr := s.audioJobTargets(job)
		if targetErr != nil {
			return targetErr
		}
		run := s.applyAssetAudio(project, owner, job, asset)
		return s.finishRun(job, run.Status, run.LastError, run.Payload)
	default:
		return errors.New("shortplay applier: unknown shortplay job kind")
	}
}

// jobForTask 按 taskId 找回 job；找不到或任务号为空都明确失败。
func (s *Service) jobForTask(shortplayID, taskID string) (*model.ShortplayJob, bool, error) {
	jobs, err := s.store.ShortplayJobs(shortplayID, 500)
	if err != nil {
		return nil, false, err
	}
	job, done, err := ResolveResultJob(jobs, taskID)
	if errors.Is(err, ErrResultTaskRequired) {
		return nil, false, errors.New("shortplay applier: execution lease task is empty")
	}
	if errors.Is(err, ErrResultJobNotFound) {
		return nil, false, errors.New("shortplay applier: job for task is not found")
	}
	return job, done, err
}

func (s *Service) finishRun(job *model.ShortplayJob, status, lastError, payload string) error {
	if strings.TrimSpace(status) == "" {
		return errors.New("shortplay applier: task result is not terminal")
	}
	return s.FinishJob(job, status, lastError, payload)
}

// takeOrphanedJob 取一条静默超期的孤儿 job 并尝试找回。
func (s *Service) takeOrphanedJob(ctx context.Context, kind string) (*model.ShortplayJob, error) {
	if !s.canDispatch(ctx) {
		return nil, nil
	}
	job, err := s.store.OrphanedShortplayJob(kind, time.Now().Add(-OrphanGrace))
	if err != nil || job == nil {
		return nil, err
	}
	recovered, err := s.RecoverJobTask(job)
	if err != nil || !recovered {
		return nil, err
	}
	return job, nil
}
