// Task control-plane persistence: owner-scoped reads, submission binding,
// idempotency, and lease-fenced execution. These methods add a new path and do
// not change the legacy ClaimNextTask / TaskForUser behavior.
package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"yingce/backend/internal/model"
)

var (
	// ErrTaskControlBindingMissing means the task has no control-plane binding or
	// the binding lacks target/grant/epoch. Such a task can never be claimed.
	ErrTaskControlBindingMissing = errors.New("task control: binding is missing or incomplete")
	// ErrTaskControlGrantExpired means the submission grant is no longer valid.
	ErrTaskControlGrantExpired = errors.New("task control: grant is expired")
	// ErrTaskControlLeaseMismatch means the lease does not match the stored task.
	ErrTaskControlLeaseMismatch = errors.New("task control: lease does not match the stored task")
	// ErrTaskControlIdempotencyExists means the scoped idempotency key is taken.
	ErrTaskControlIdempotencyExists = errors.New("task control: idempotency key already exists")
	// ErrTaskControlFingerprintMismatch means a scoped key was reused with a
	// different submission fingerprint.
	ErrTaskControlFingerprintMismatch = errors.New("task control: idempotency fingerprint mismatch")
	// ErrTaskControlConsumersRequired means a control-plane claim did not name
	// any granted consumer kind.
	ErrTaskControlConsumersRequired = errors.New("task control: consumer kinds are required")
)

// TaskControlRecord is one task with its control-plane authority row.
type TaskControlRecord struct {
	Task    model.Task
	Binding model.TaskControlBinding
}

// TaskControlGrant is the grant subset persisted for retry re-authorization.
type TaskControlGrant struct {
	ID               string
	Subject          string
	CapabilitiesJSON string
	Epoch            int64
	ExpiresAt        time.Time
}

// TaskControlFilter narrows an owner-scoped control-plane list.
type TaskControlFilter struct {
	Consumers  []string
	Kinds      []string
	Statuses   []string
	TargetKind string
	TargetID   string
	Limit      int
	After      string
}

// TaskIdempotencyByKey returns the scoped idempotency row, or nil when absent.
func (r *Repository) TaskIdempotencyByKey(keyHash string) (*model.TaskIdempotency, error) {
	var value model.TaskIdempotency
	err := r.db.First(&value, "key_hash = ?", keyHash).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// SubmitTaskControlPlane resolves idempotency and target authorization, then
// writes idempotency, task, and binding in one transaction. authorize runs
// inside that transaction so an unauthorized target never leaves a task row.
// A replay returns the original task ID without re-authorizing or writing.
func (r *Repository) SubmitTaskControlPlane(task *model.Task, binding *model.TaskControlBinding, idempotency *model.TaskIdempotency, fingerprint string, authorize func() (TaskControlGrant, error)) (string, bool, error) {
	if task == nil || binding == nil || idempotency == nil {
		return "", false, errors.New("task control: task, binding, and idempotency are required")
	}
	replayedTaskID := ""
	replayed := false
	err := r.Transaction(func(repo *Repository) error {
		var existing model.TaskIdempotency
		err := repo.db.First(&existing, "key_hash = ?", idempotency.KeyHash).Error
		if err == nil {
			if existing.Fingerprint != fingerprint {
				return ErrTaskControlFingerprintMismatch
			}
			replayedTaskID, replayed = existing.TaskID, true
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		grant, err := authorize()
		if err != nil {
			return err
		}
		applyControlGrant(binding, grant)
		task.GrantID, task.ControlEpoch = grant.ID, grant.Epoch
		if err := repo.db.Create(idempotency).Error; err != nil {
			if isUniqueViolation(err) {
				return ErrTaskControlIdempotencyExists
			}
			return err
		}
		if err := repo.db.Create(task).Error; err != nil {
			return err
		}
		return repo.db.Create(binding).Error
	})
	return replayedTaskID, replayed, err
}

// TaskControlBindingForTask loads the binding row for one task.
func (r *Repository) TaskControlBindingForTask(taskID string) (*model.TaskControlBinding, error) {
	var binding model.TaskControlBinding
	if err := r.db.First(&binding, "task_id = ?", taskID).Error; err != nil {
		return nil, err
	}
	return &binding, nil
}

// CreateTaskControlBinding inserts the binding row. It runs on whatever handle
// the repository holds, so a transaction-scoped repository writes the binding
// inside the same transaction as its task row.
func (r *Repository) CreateTaskControlBinding(binding *model.TaskControlBinding) error {
	if binding == nil {
		return errors.New("task control: binding is required")
	}
	return r.db.Create(binding).Error
}

// TaskForControlOwner reads one task only within the derived owner scope.
func (r *Repository) TaskForControlOwner(ownerKind, ownerID, taskID string) (*model.Task, error) {
	var value model.Task
	err := r.db.First(&value, "id = ? AND owner_kind = ? AND user_id = ?", taskID, ownerKind, ownerID).Error
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// TasksForControlOwner lists tasks within the derived owner scope.
func (r *Repository) TasksForControlOwner(ownerKind, ownerID string, filter TaskControlFilter) ([]model.Task, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := r.db.Where("owner_kind = ? AND user_id = ?", ownerKind, ownerID)
	if len(filter.Consumers) > 0 {
		query = query.Where("consumer_kind IN ?", filter.Consumers)
	}
	if len(filter.Kinds) > 0 {
		query = query.Where("type IN ?", filter.Kinds)
	}
	if len(filter.Statuses) > 0 {
		query = query.Where("status IN ?", filter.Statuses)
	}
	if strings.TrimSpace(filter.TargetKind) != "" {
		query = query.Where("target_kind = ?", strings.TrimSpace(filter.TargetKind))
	}
	if strings.TrimSpace(filter.TargetID) != "" {
		query = query.Where("target_id = ?", strings.TrimSpace(filter.TargetID))
	}
	if strings.TrimSpace(filter.After) != "" {
		query = query.Where("id < ?", strings.TrimSpace(filter.After))
	}
	var tasks []model.Task
	err := query.Order("created_at desc, id desc").Limit(limit).Find(&tasks).Error
	return tasks, err
}

// maxControlOwnerIDBatch bounds the id batch a summary bridge may request.
// The control plane already caps one page at 100 rows; this is a second guard
// so a caller cannot turn an owner-fenced read into an unbounded scan.
const maxControlOwnerIDBatch = 500

// TasksForControlOwnerIDs loads the rows behind already-authorized task IDs.
// It re-applies the owner fence instead of trusting the caller's ID list, so a
// stale or forged ID cannot leak a row from another owner.
func (r *Repository) TasksForControlOwnerIDs(ownerKind, ownerID string, ids []string) ([]model.Task, error) {
	if strings.TrimSpace(ownerKind) == "" || strings.TrimSpace(ownerID) == "" {
		return []model.Task{}, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		unique = append(unique, trimmed)
	}
	if len(unique) == 0 {
		return []model.Task{}, nil
	}
	if len(unique) > maxControlOwnerIDBatch {
		unique = unique[:maxControlOwnerIDBatch]
	}
	var tasks []model.Task
	err := r.db.Where("owner_kind = ? AND user_id = ? AND id IN ?", ownerKind, ownerID, unique).
		Order("created_at desc, id desc").
		Find(&tasks).Error
	return tasks, err
}

// CancelTaskForControlOwner cancels a queued/running task inside one owner
// scope. It reports false when no cancellable row matched.
func (r *Repository) CancelTaskForControlOwner(ownerKind, ownerID, taskID string, now time.Time) (bool, error) {
	result := r.db.Model(&model.Task{}).
		Where("id = ? AND owner_kind = ? AND user_id = ? AND status IN ?", taskID, ownerKind, ownerID, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
		Updates(map[string]any{
			"status": model.TaskStatusCancelled, "stage": "任务已取消", "error": "任务已取消", "completed_at": &now,
			"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// RetryTaskForControlOwner re-queues a failed/cancelled task and replaces its
// grant with a freshly authorized one in the same transaction.
func (r *Repository) RetryTaskForControlOwner(ownerKind, ownerID, taskID string, authorize func() (TaskControlGrant, error), now time.Time) (bool, error) {
	changed := false
	err := r.Transaction(func(repo *Repository) error {
		var task model.Task
		if err := repo.db.First(&task, "id = ? AND owner_kind = ? AND user_id = ?", taskID, ownerKind, ownerID).Error; err != nil {
			return err
		}
		if task.Status != model.TaskStatusFailed && task.Status != model.TaskStatusCancelled {
			return nil
		}
		grant, err := authorize()
		if err != nil {
			return err
		}
		result := repo.db.Model(&model.Task{}).
			Where("id = ? AND owner_kind = ? AND user_id = ? AND status IN ?", taskID, ownerKind, ownerID, []model.TaskStatus{model.TaskStatusFailed, model.TaskStatusCancelled}).
			Updates(map[string]any{
				"status": model.TaskStatusQueued, "stage": "", "error": "", "completed_at": nil, "attempts": 0,
				"grant_id": grant.ID, "control_epoch": grant.Epoch, "updated_at": now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		changed = true
		updated := repo.db.Model(&model.TaskControlBinding{}).Where("task_id = ?", taskID).Updates(map[string]any{
			"grant_id": grant.ID, "grant_subject": grant.Subject, "capabilities_json": grant.CapabilitiesJSON,
			"epoch": grant.Epoch, "grant_expires_at": grant.ExpiresAt, "updated_at": now,
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrTaskControlBindingMissing
		}
		return nil
	})
	return changed && err == nil, err
}

// ClaimNextControlTask claims one queued/running task whose durable binding is
// statically complete, unexpired, carries capabilities, and matches one of the
// granted consumer kinds. Legacy rows without a complete binding are skipped
// (the legacy ClaimNextTask path still drains them) instead of aborting the
// claim poll. A row selected here but failing the runtime binding check fails
// closed with ErrTaskControlBindingMissing.
func (r *Repository) ClaimNextControlTask(owner string, consumers []string, leaseDuration time.Duration) (*TaskControlRecord, error) {
	owner = strings.TrimSpace(owner)
	granted := make([]string, 0, len(consumers))
	for _, consumer := range consumers {
		if trimmed := strings.TrimSpace(consumer); trimmed != "" {
			granted = append(granted, trimmed)
		}
	}
	if owner == "" || len(granted) == 0 {
		return nil, ErrTaskControlConsumersRequired
	}
	var record TaskControlRecord
	now := time.Now()
	claimable := "(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)"
	// The EXISTS probe is an index lookup on task_control_bindings.task_id, so a
	// mixed queue does not degrade into a per-row binding fetch or full scan.
	completeBinding := "EXISTS (SELECT 1 FROM task_control_bindings tcb WHERE tcb.task_id = tasks.id" +
		" AND tcb.owner_kind <> '' AND tcb.owner_id <> ''" +
		" AND tcb.target_kind <> '' AND tcb.target_id <> ''" +
		" AND tcb.consumer_kind IN ? AND tcb.grant_id <> ''" +
		" AND tcb.epoch > 0 AND tcb.grant_expires_at > ?" +
		" AND tcb.capabilities_json <> '')"
	err := r.db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where(claimable+" AND "+completeBinding, model.TaskStatusQueued, model.TaskStatusRunning, now, now, granted, now).
			Order("created_at asc").Limit(1)
		if r.Dialect() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		if result := query.Find(&record.Task); result.Error != nil {
			return result.Error
		} else if result.RowsAffected == 0 {
			record = TaskControlRecord{}
			return nil
		}
		binding, err := controlBindingInTx(tx, record.Task.ID)
		if err != nil {
			return err
		}
		if !bindingComplete(binding, now) || !consumerGranted(binding.ConsumerKind, granted) {
			return ErrTaskControlBindingMissing
		}
		claim := tx.Model(&model.Task{}).Where("id = ?", record.Task.ID)
		if r.Dialect() != "postgres" {
			claim = claim.Where(claimable, model.TaskStatusQueued, model.TaskStatusRunning, now, now)
		}
		updated := claim.Updates(map[string]any{
			"status": model.TaskStatusRunning, "stage": "控制面接管任务", "progress": 15,
			"attempts": gorm.Expr("attempts + ?", 1), "started_at": gorm.Expr("COALESCE(started_at, ?)", now),
			"lease_owner": owner, "lease_expires_at": now.Add(leaseDuration), "next_poll_at": nil, "updated_at": now,
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			record = TaskControlRecord{}
			return nil
		}
		if err := tx.First(&record.Task, "id = ?", record.Task.ID).Error; err != nil {
			return err
		}
		record.Binding = *binding
		return nil
	})
	if err != nil {
		return nil, err
	}
	if record.Task.ID == "" {
		return nil, nil
	}
	return &record, nil
}

// TaskForControlLease reads one task only through a fully matching lease.
func (r *Repository) TaskForControlLease(ownerKind, ownerID, taskID, targetKind, targetID string, epoch int64, workerID string, now time.Time) (*TaskControlRecord, error) {
	var record TaskControlRecord
	err := r.db.First(&record.Task,
		"id = ? AND owner_kind = ? AND user_id = ? AND target_kind = ? AND target_id = ? AND control_epoch = ? AND lease_owner = ? AND status = ? AND lease_expires_at > ?",
		taskID, ownerKind, ownerID, targetKind, targetID, epoch, workerID, model.TaskStatusRunning, now,
	).Error
	if err != nil {
		return nil, err
	}
	binding, err := controlBindingInTx(r.db, taskID)
	if err != nil {
		return nil, err
	}
	if !bindingComplete(binding, now) || binding.OwnerKind != ownerKind || binding.OwnerID != ownerID ||
		binding.TargetKind != targetKind || binding.TargetID != targetID || binding.Epoch != epoch {
		return nil, ErrTaskControlLeaseMismatch
	}
	record.Binding = *binding
	return &record, nil
}

func controlBindingInTx(tx *gorm.DB, taskID string) (*model.TaskControlBinding, error) {
	var binding model.TaskControlBinding
	if err := tx.First(&binding, "task_id = ?", taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTaskControlBindingMissing
		}
		return nil, err
	}
	return &binding, nil
}

func bindingComplete(binding *model.TaskControlBinding, now time.Time) bool {
	if binding == nil {
		return false
	}
	if strings.TrimSpace(binding.OwnerKind) == "" || strings.TrimSpace(binding.OwnerID) == "" ||
		strings.TrimSpace(binding.TargetKind) == "" || strings.TrimSpace(binding.TargetID) == "" ||
		strings.TrimSpace(binding.GrantID) == "" || binding.Epoch <= 0 || !now.Before(binding.GrantExpiresAt) ||
		strings.TrimSpace(binding.CapabilitiesJSON) == "" {
		return false
	}
	return true
}

func consumerGranted(consumer string, granted []string) bool {
	consumer = strings.TrimSpace(consumer)
	for _, value := range granted {
		if value == consumer {
			return true
		}
	}
	return false
}

func applyControlGrant(binding *model.TaskControlBinding, grant TaskControlGrant) {
	binding.GrantID = grant.ID
	binding.GrantSubject = grant.Subject
	binding.CapabilitiesJSON = grant.CapabilitiesJSON
	binding.Epoch = grant.Epoch
	binding.GrantExpiresAt = grant.ExpiresAt
}

func isUniqueViolation(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique") || strings.Contains(text, "duplicate")
}
