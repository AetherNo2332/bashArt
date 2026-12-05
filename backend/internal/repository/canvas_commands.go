package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// CommandTransaction makes all document, version, receipt, event, reference and
// history writes composable. Callers must not start a nested write transaction.
func (r *Repository) CommandTransaction(ctx context.Context, fn func(*Repository) error) error {
	return r.transact(r.db.WithContext(ctx), fn)
}

// InTransaction reports whether r is already bound to an open database transaction.
func (r *Repository) InTransaction() bool {
	_, active := r.db.Statement.ConnPool.(gorm.TxCommitter)
	return active
}

// CanvasAtomicWrite joins an Agent checkpoint transaction when present. Direct
// callers get the same account/canvas lock and atomic document/receipt boundary.
func (r *Repository) CanvasAtomicWrite(ctx context.Context, ownerID, canvasID string, fn func(*Repository) error) error {
	apply := func(tx *Repository) error {
		if err := tx.LockCanvasWrite(ownerID, canvasID); err != nil {
			return err
		}
		return fn(tx)
	}
	if r.InTransaction() {
		return apply(r)
	}
	return r.CommandTransaction(ctx, apply)
}
func (r *Repository) CommandEpoch(ownerID, canvasID string) (*model.CanvasDocumentEpoch, error) {
	var row model.CanvasDocumentEpoch
	err := r.db.Where("owner_id = ? AND canvas_id = ?", ownerID, canvasID).First(&row).Error
	return &row, err
}
func (r *Repository) SaveCommandEpoch(row *model.CanvasDocumentEpoch) error {
	return r.db.Save(row).Error
}
func (r *Repository) CommandVersions(canvasID, epoch string) (map[string]model.CanvasEntityVersion, error) {
	rows := []model.CanvasEntityVersion{}
	err := r.db.Where("canvas_id = ? AND epoch = ?", canvasID, epoch).Find(&rows).Error
	values := map[string]model.CanvasEntityVersion{}
	for _, v := range rows {
		values[v.EntityKey] = v
	}
	return values, err
}
func (r *Repository) SaveCommandVersions(rows []model.CanvasEntityVersion, recreated ...map[string]bool) error {
	if len(rows) == 0 {
		return nil
	}
	// Every caller holds the durable account/canvas lock. Centralizing births
	// here covers commands, undo/redo, Host writes, legacy saves and restores.
	type scope struct{ canvasID, epoch string }
	prior := map[scope]map[string]model.CanvasEntityVersion{}
	for i := range rows {
		row := &rows[i]
		key := scope{row.CanvasID, row.Epoch}
		if _, loaded := prior[key]; !loaded {
			values, err := r.CommandVersions(row.CanvasID, row.Epoch)
			if err != nil {
				return err
			}
			prior[key] = values
		}
		before, exists := prior[key][row.EntityKey]
		row.Generation = before.Generation
		forcedBirth := len(recreated) == 1 && recreated[0][row.EntityKey] && !row.Deleted
		if !exists || (before.Deleted && !row.Deleted) || forcedBirth {
			row.Generation = row.Version
		}
	}
	if err := r.db.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 200).Error; err != nil {
		return err
	}
	return r.syncEntityVersionsToEntities(rows)
}

func (r *Repository) syncEntityVersionsToEntities(rows []model.CanvasEntityVersion) error {
	if !r.db.Migrator().HasTable(&model.CanvasEntity{}) {
		return nil
	}
	now := time.Now().UTC()
	entities := make([]model.CanvasEntity, 0, len(rows))
	for _, row := range rows {
		entities = append(entities, model.CanvasEntity{
			CanvasID:       row.CanvasID,
			Epoch:          row.Epoch,
			EntityKey:      row.EntityKey,
			Version:        row.Version,
			Generation:     row.Generation,
			Deleted:        row.Deleted,
			CommitRevision: row.Version,
			UpdatedAt:      now,
		})
	}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "canvas_id"}, {Name: "epoch"}, {Name: "entity_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"version", "generation", "deleted", "commit_revision", "updated_at"}),
	}).CreateInBatches(entities, 200).Error
}
func (r *Repository) CommandReceipt(key model.CanvasCommandReceipt) (*model.CanvasCommandReceipt, error) {
	var row model.CanvasCommandReceipt
	err := r.db.Where("owner_id = ? AND canvas_id = ? AND epoch = ? AND actor_id = ? AND client_id = ? AND operation_id = ?", key.OwnerID, key.CanvasID, key.Epoch, key.ActorID, key.ClientID, key.OperationID).First(&row).Error
	return &row, err
}

func (r *Repository) CommandReceiptAnyEpoch(key model.CanvasCommandReceipt) (*model.CanvasCommandReceipt, error) {
	var row model.CanvasCommandReceipt
	err := r.db.Where("owner_id = ? AND canvas_id = ? AND actor_id = ? AND client_id = ? AND operation_id = ?", key.OwnerID, key.CanvasID, key.ActorID, key.ClientID, key.OperationID).Order("created_at desc").First(&row).Error
	return &row, err
}
func (r *Repository) InsertCommandReceipt(row *model.CanvasCommandReceipt) error {
	return r.db.Create(row).Error
}
func (r *Repository) InsertCommandEvent(row *model.CanvasCommandEvent) error {
	return r.db.Create(row).Error
}
func (r *Repository) CommandEvents(ownerID, canvasID string, after int64, limit int) ([]model.CanvasCommandEvent, error) {
	rows := []model.CanvasCommandEvent{}
	err := r.db.Where("owner_id = ? AND canvas_id = ? AND sequence > ?", ownerID, canvasID, after).Order("sequence ASC").Limit(limit).Find(&rows).Error
	return rows, err
}
func (r *Repository) SaveActorHistory(row *model.CanvasActorHistory) error {
	return r.db.Save(row).Error
}
func (r *Repository) ActorHistoryForCommand(key model.CanvasCommandReceipt, sequence int64) (*model.CanvasActorHistory, error) {
	var row model.CanvasActorHistory
	err := r.db.Where("owner_id = ? AND canvas_id = ? AND epoch = ? AND actor_id = ? AND client_id = ? AND operation_id = ? AND sequence = ?", key.OwnerID, key.CanvasID, key.Epoch, key.ActorID, key.ClientID, key.OperationID, sequence).First(&row).Error
	return &row, err
}
func (r *Repository) ActorHistory(ownerID, canvasID, epoch, actorID, clientID, state string) (*model.CanvasActorHistory, error) {
	var row model.CanvasActorHistory
	order := "sequence DESC"
	if state == "undone" {
		order = "sequence ASC"
	}
	err := r.db.Where("owner_id = ? AND canvas_id = ? AND epoch = ? AND actor_id = ? AND client_id = ? AND state = ?", ownerID, canvasID, epoch, actorID, clientID, state).Order(order).First(&row).Error
	return &row, err
}
func (r *Repository) AbandonRedo(ownerID, canvasID, epoch, actorID, clientID string) error {
	return r.db.Model(&model.CanvasActorHistory{}).Where("owner_id = ? AND canvas_id = ? AND epoch = ? AND actor_id = ? AND client_id = ? AND state = ?", ownerID, canvasID, epoch, actorID, clientID, "undone").Update("state", "abandoned").Error
}
func (r *Repository) SaveCommandResources(ownerID, canvasID, epoch, operationID string, current, history []string) error {
	rows, err := r.diffCurrentCommandResources(ownerID, canvasID, epoch, current)
	if err != nil {
		return err
	}
	historyRows, err := r.diffHistoryCommandResources(ownerID, canvasID, epoch, operationID, history)
	if err != nil {
		return err
	}
	rows = append(rows, historyRows...)
	if len(rows) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 200).Error
}

func (r *Repository) diffCurrentCommandResources(ownerID, canvasID, epoch string, current []string) ([]model.CanvasCommandResource, error) {
	var existing []model.CanvasCommandResource
	if err := r.db.Where("canvas_id = ? AND kind = ?", canvasID, "current").Find(&existing).Error; err != nil {
		return nil, err
	}
	want := uniqueResourceSet(current)
	have := make(map[string]bool, len(existing))
	var removeIDs []string
	staleEpoch := false
	for _, row := range existing {
		if row.Epoch != epoch {
			staleEpoch = true
			continue
		}
		if !want[row.ResourceID] {
			removeIDs = append(removeIDs, row.ResourceID)
			continue
		}
		have[row.ResourceID] = true
	}
	if staleEpoch {
		if err := r.db.Where("canvas_id = ? AND kind = ? AND epoch <> ?", canvasID, "current", epoch).Delete(&model.CanvasCommandResource{}).Error; err != nil {
			return nil, err
		}
	}
	if len(removeIDs) > 0 {
		if err := r.db.Where("canvas_id = ? AND epoch = ? AND kind = ? AND resource_id IN ?", canvasID, epoch, "current", removeIDs).Delete(&model.CanvasCommandResource{}).Error; err != nil {
			return nil, err
		}
	}
	var inserts []model.CanvasCommandResource
	for _, id := range current {
		if want[id] && !have[id] {
			have[id] = true
			inserts = append(inserts, model.CanvasCommandResource{OwnerID: ownerID, CanvasID: canvasID, Epoch: epoch, OperationID: "", Kind: "current", ResourceID: id})
		}
	}
	return inserts, nil
}

func (r *Repository) diffHistoryCommandResources(ownerID, canvasID, epoch, operationID string, history []string) ([]model.CanvasCommandResource, error) {
	want := uniqueResourceSet(history)
	if len(want) == 0 {
		return nil, nil
	}
	var existing []string
	if err := r.db.Model(&model.CanvasCommandResource{}).
		Where("canvas_id = ? AND epoch = ? AND operation_id = ? AND kind = ?", canvasID, epoch, operationID, "history").
		Pluck("resource_id", &existing).Error; err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(existing))
	for _, id := range existing {
		have[id] = true
	}
	var inserts []model.CanvasCommandResource
	for _, id := range history {
		if want[id] && !have[id] {
			have[id] = true
			inserts = append(inserts, model.CanvasCommandResource{OwnerID: ownerID, CanvasID: canvasID, Epoch: epoch, OperationID: operationID, Kind: "history", ResourceID: id})
		}
	}
	return inserts, nil
}

func uniqueResourceSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}
func (r *Repository) CommandCreateReceipt(key model.CanvasCreateReceipt) (*model.CanvasCreateReceipt, error) {
	var row model.CanvasCreateReceipt
	err := r.db.Where("owner_id = ? AND actor_id = ? AND client_id = ? AND operation_id = ?", key.OwnerID, key.ActorID, key.ClientID, key.OperationID).First(&row).Error
	return &row, err
}
func (r *Repository) InsertCommandCreateReceipt(row *model.CanvasCreateReceipt) error {
	return r.db.Create(row).Error
}

// CreateCanvasCommandRow inserts a new canvas row under account/canvas lock with explicit byte quota.
func (r *Repository) CreateCanvasCommandRow(row *model.CanvasProject, deltaBytes int64) error {
	if err := r.LockCanvasWrite(row.UserID, row.ID); err != nil {
		return err
	}
	if err := r.CheckStructuredCanvasQuota(row.UserID, true, deltaBytes); err != nil {
		return err
	}
	return r.db.Create(row).Error
}

// CanvasRowWrite describes one unified persistence write to canvas_projects and command events.
type CanvasRowWrite struct {
	Before      *model.CanvasProject
	After       *model.CanvasProject
	BeforeDoc   map[string]any
	AfterDoc    map[string]any
	LeaseHolder LeaseHolder
	DeltaBytes  int64
	Surface     string
	ChangeActor string
	OperationID string
	Epoch       *model.CanvasDocumentEpoch
	ChangesJSON string
	Events      []model.CanvasCommandEvent
}

// SaveCanvasCommandRow commits a unified CAS revision bump, optional command events,
// and surface-attributed post-commit notification without requiring PayloadJSON strings.
func (r *Repository) SaveCanvasCommandRow(w CanvasRowWrite) error {
	if w.Before == nil || w.After == nil || w.Before.ID != w.After.ID || w.Before.UserID != w.After.UserID {
		return errors.New("canvas write requires matching before and after canvas")
	}
	write := func(tx *Repository) error {
		if err := tx.LockCanvasWrite(w.After.UserID, w.After.ID); err != nil {
			return err
		}
		current, err := tx.CanvasProjectForUser(w.After.UserID, w.After.ID)
		if err != nil {
			if tx.IsMissing(err) {
				return ErrCanvasRevisionConflict
			}
			return err
		}
		expected := w.Before.Revision
		if current.Revision != expected {
			return ErrCanvasRevisionConflict
		}
		beforeDoc := w.BeforeDoc
		if beforeDoc == nil {
			beforeDoc, _, err = tx.CanvasDocumentForProject(current)
			if err != nil {
				return err
			}
		}
		if err = tx.CheckCanvasEditLeasesDocs(w.After.UserID, w.After.ID, beforeDoc, w.AfterDoc, w.LeaseHolder); err != nil {
			return err
		}
		if err = tx.CheckStructuredCanvasQuota(w.After.UserID, false, w.DeltaBytes); err != nil {
			return err
		}
		result := tx.db.Model(&model.CanvasProject{}).Where("id = ? AND user_id = ? AND revision = ?", w.After.ID, w.After.UserID, expected).
			Updates(map[string]any{"project_id": w.After.ProjectID, "revision": expected + 1, "title": w.After.Title, "updated_at": w.After.UpdatedAt})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrCanvasRevisionConflict
		}
		w.After.Revision = expected + 1
		epochID, eventSeq := "", int64(0)
		if w.Epoch != nil {
			epochID, eventSeq = w.Epoch.Epoch, w.Epoch.EventSeq
		}
		tx.RecordCanvasChange(CanvasChange{
			UserID:        w.After.UserID,
			CanvasID:      w.After.ID,
			Revision:      w.After.Revision,
			Actor:         w.ChangeActor,
			Surface:       w.Surface,
			OperationID:   w.OperationID,
			DocumentEpoch: epochID,
			EventSeq:      eventSeq,
			ChangesJSON:   w.ChangesJSON,
		})
		for i := range w.Events {
			if w.Events[i].CanvasID != w.After.ID || w.Events[i].OwnerID != w.After.UserID {
				return errors.New("agent canvas event does not belong to the written canvas")
			}
			if err = tx.InsertCommandEvent(&w.Events[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if _, active := r.db.Statement.ConnPool.(gorm.TxCommitter); active {
		return write(r)
	}
	return r.Transaction(write)
}

// AgentActor identifies the Agent run behind a canvas write. It is attribution
// only; ownership and permissions are checked by the caller before persisting.
type AgentActor struct{ RunID, UserID string }

// SaveAgentCanvasDocument persists an Agent-attributed canvas write using S1 document maps.
func (r *Repository) SaveAgentCanvasDocument(before, after *model.CanvasProject, beforeDoc, afterDoc map[string]any, actor AgentActor, events []model.CanvasCommandEvent) error {
	if before == nil || after == nil || before.ID != after.ID || before.UserID != after.UserID {
		return errors.New("agent canvas write requires the same canvas before and after")
	}
	write := func(tx *Repository) error {
		if err := tx.LockCanvasWrite(after.UserID, after.ID); err != nil {
			return err
		}
		current, err := tx.CanvasProjectForUser(after.UserID, after.ID)
		if err != nil {
			if tx.IsMissing(err) {
				return ErrCanvasRevisionConflict
			}
			return err
		}
		expected := before.Revision
		if current.Revision != expected {
			return ErrCanvasRevisionConflict
		}
		if beforeDoc == nil {
			beforeDoc, _, err = tx.CanvasDocumentForProject(current)
			if err != nil {
				return err
			}
		}
		if err = tx.CheckCanvasEditLeasesDocs(after.UserID, after.ID, beforeDoc, afterDoc, agentLeaseHolder); err != nil {
			return err
		}
		beforeRaw, _ := json.Marshal(beforeDoc)
		afterRaw, _ := json.Marshal(afterDoc)
		if err = tx.CheckStructuredCanvasQuota(after.UserID, false, int64(len(afterRaw)-len(beforeRaw))); err != nil {
			return err
		}
		result := tx.db.Model(&model.CanvasProject{}).Where("id = ? AND user_id = ? AND revision = ?", after.ID, after.UserID, expected).
			Updates(map[string]any{"project_id": after.ProjectID, "revision": expected + 1, "title": after.Title, "updated_at": after.UpdatedAt})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrCanvasRevisionConflict
		}
		after.Revision = expected + 1
		// 浏览器的多端同步依赖画布变更通知；Agent 写入同样要触发，否则打开的画布感知不到。
		tx.canvasRevisionChanged(after.UserID, after.ID, after.Revision, CanvasChangeActorAgent)
		if events == nil {
			return tx.projectCanvasWrite(current, beforeDoc, after, afterDoc, false, &actor)
		}
		for i := range events {
			if events[i].CanvasID != after.ID || events[i].OwnerID != after.UserID {
				return errors.New("agent canvas event does not belong to the written canvas")
			}
			if err = tx.InsertCommandEvent(&events[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if _, active := r.db.Statement.ConnPool.(gorm.TxCommitter); active {
		return write(r)
	}
	return r.Transaction(write)
}
func (r *Repository) IsMissing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
func (r *Repository) UpdateCommandReceiptEvent(key model.CanvasCommandReceipt, encoded string, sequence int64) error {
	if err := r.db.Model(&model.CanvasCommandReceipt{}).Where("owner_id = ? AND canvas_id = ? AND epoch = ? AND actor_id = ? AND client_id = ? AND operation_id = ?", key.OwnerID, key.CanvasID, key.Epoch, key.ActorID, key.ClientID, key.OperationID).Update("receipt_json", encoded).Error; err != nil {
		return err
	}
	return r.db.Model(&model.CanvasCommandEvent{}).Where("canvas_id = ? AND sequence = ?", key.CanvasID, sequence).Update("event_json", encoded).Error
}
