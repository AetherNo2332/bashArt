package repository

import (
	"errors"
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

// ErrCanvasEntityVersionConflict reports a per-entity CAS mismatch on canvas_entities.
var ErrCanvasEntityVersionConflict = errors.New("canvas entity version conflict")

// CanvasEntityMutation describes one target entity state transition inside a write transaction.
type CanvasEntityMutation struct {
	EntityKey       string
	Version         int64
	ExpectedVersion *int64
	Deleted         bool
	ForcedBirth     bool
	CommitRevision  int64
	UpdatedAt       time.Time
}

// CanvasEntities returns every entity metadata row (including tombstones) for (canvasID, epoch).
func (r *Repository) CanvasEntities(canvasID, epoch string) (map[string]model.CanvasEntity, error) {
	var rows []model.CanvasEntity
	if err := r.db.Where("canvas_id = ? AND epoch = ?", canvasID, epoch).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]model.CanvasEntity, len(rows))
	for _, row := range rows {
		out[row.EntityKey] = row
	}
	return out, nil
}

// ActiveCanvasFields returns all active (non-deleted) leaf field rows for (canvasID, epoch).
func (r *Repository) ActiveCanvasFields(canvasID, epoch string) ([]model.CanvasField, error) {
	var rows []model.CanvasField
	err := r.db.Where("canvas_id = ? AND epoch = ? AND deleted = ?", canvasID, epoch, false).
		Order("entity_key ASC, path ASC").
		Find(&rows).Error
	return rows, err
}

// ActiveCanvasEntityFields returns active leaf field rows for a single entity key.
func (r *Repository) ActiveCanvasEntityFields(canvasID, epoch, entityKey string) ([]model.CanvasField, error) {
	var rows []model.CanvasField
	err := r.db.Where("canvas_id = ? AND epoch = ? AND entity_key = ? AND deleted = ?", canvasID, epoch, entityKey, false).
		Order("path ASC").
		Find(&rows).Error
	return rows, err
}

// AssembleCanvasDocument reconstructs the full canvas JSON document projection from S1 field rows.
func (r *Repository) AssembleCanvasDocument(canvasID, epoch string) (map[string]any, error) {
	entitiesMap, err := r.CanvasEntities(canvasID, epoch)
	if err != nil {
		return nil, err
	}
	fields, err := r.ActiveCanvasFields(canvasID, epoch)
	if err != nil {
		return nil, err
	}
	entities := make([]model.CanvasEntity, 0, len(entitiesMap))
	for _, entity := range entitiesMap {
		entities = append(entities, entity)
	}
	sort.Slice(entities, func(i, j int) bool {
		return entities[i].EntityKey < entities[j].EntityKey
	})
	return fieldsource.AssembleDocument(entities, fields)
}

// AssembleCanvasEntity reconstructs a single active entity value (or returns exists=false if deleted/missing).
func (r *Repository) AssembleCanvasEntity(canvasID, epoch, entityKey string) (any, bool, error) {
	var entity model.CanvasEntity
	err := r.db.Where("canvas_id = ? AND epoch = ? AND entity_key = ?", canvasID, epoch, entityKey).First(&entity).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}
	if err == nil && entity.Deleted {
		return nil, false, nil
	}
	fields, err := r.ActiveCanvasEntityFields(canvasID, epoch, entityKey)
	if err != nil {
		return nil, false, err
	}
	if len(fields) == 0 {
		return nil, false, nil
	}
	val, err := fieldsource.AssembleEntity(fields)
	if err != nil {
		return nil, false, err
	}
	return val, true, nil
}

// UpsertCanvasEntitiesCAS applies per-entity CAS checks (when ExpectedVersion != nil),
// preserves or advances generation counters, and persists entity rows in batches.
func (r *Repository) UpsertCanvasEntitiesCAS(canvasID, epoch string, mutations []CanvasEntityMutation) ([]model.CanvasEntity, error) {
	if len(mutations) == 0 {
		return nil, nil
	}
	existing, err := r.CanvasEntities(canvasID, epoch)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var upserts []model.CanvasEntity
	results := make([]model.CanvasEntity, 0, len(mutations))
	for _, mut := range mutations {
		row := buildCanvasEntityUpdate(canvasID, epoch, mut, existing[mut.EntityKey], now)
		if mut.ExpectedVersion != nil {
			res := r.db.Model(&model.CanvasEntity{}).
				Where("canvas_id = ? AND epoch = ? AND entity_key = ? AND version = ? AND deleted = ?", canvasID, epoch, mut.EntityKey, *mut.ExpectedVersion, false).
				Updates(map[string]any{
					"version":         row.Version,
					"generation":      row.Generation,
					"deleted":         row.Deleted,
					"commit_revision": row.CommitRevision,
					"updated_at":      row.UpdatedAt,
				})
			if res.Error != nil {
				return nil, res.Error
			}
			if res.RowsAffected != 1 {
				return nil, ErrCanvasEntityVersionConflict
			}
		} else {
			upserts = append(upserts, row)
		}
		existing[mut.EntityKey] = row
		results = append(results, row)
	}
	if len(upserts) > 0 {
		err := r.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "canvas_id"}, {Name: "epoch"}, {Name: "entity_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"version", "generation", "deleted", "commit_revision", "updated_at"}),
		}).CreateInBatches(upserts, 200).Error
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func buildCanvasEntityUpdate(canvasID, epoch string, mut CanvasEntityMutation, prev model.CanvasEntity, fallbackNow time.Time) model.CanvasEntity {
	ts := mut.UpdatedAt
	if ts.IsZero() {
		ts = fallbackNow
	}
	generation := prev.Generation
	if prev.EntityKey == "" || (prev.Deleted && !mut.Deleted) || (mut.ForcedBirth && !mut.Deleted) {
		generation = mut.Version
	}
	return model.CanvasEntity{
		CanvasID:       canvasID,
		Epoch:          epoch,
		EntityKey:      mut.EntityKey,
		Version:        mut.Version,
		Generation:     generation,
		Deleted:        mut.Deleted,
		CommitRevision: mut.CommitRevision,
		UpdatedAt:      ts,
	}
}

// UpsertCanvasFields writes or soft-deletes leaf field rows using revision-monotonic upsert
// across both SQLite and PostgreSQL, preserving deleted updates on conflict.
func (r *Repository) UpsertCanvasFields(fields []model.CanvasField) error {
	if len(fields) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "canvas_id"}, {Name: "epoch"}, {Name: "entity_key"}, {Name: "path"}},
		DoUpdates: clause.AssignmentColumns([]string{"value_json", "deleted", "commit_revision", "operation_id"}),
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "canvas_fields.commit_revision <= EXCLUDED.commit_revision"},
		}},
	}).CreateInBatches(fields, 200).Error
}

// SoftDeleteCanvasEntityFields marks all active field rows of the given entity keys deleted.
func (r *Repository) SoftDeleteCanvasEntityFields(canvasID, epoch string, entityKeys []string, commitRevision int64, operationID string) error {
	if len(entityKeys) == 0 {
		return nil
	}
	return r.db.Model(&model.CanvasField{}).
		Where("canvas_id = ? AND epoch = ? AND entity_key IN ? AND deleted = ?", canvasID, epoch, entityKeys, false).
		Updates(map[string]any{
			"deleted":         true,
			"commit_revision": commitRevision,
			"operation_id":    operationID,
		}).Error
}

// ReplaceCanvasFieldSource replaces active entity/field rows for (userID, canvasID)
// from a complete document map under the canvas's active epoch.
func (r *Repository) ReplaceCanvasFieldSource(userID, canvasID string, doc map[string]any) error {
	project, err := r.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return err
	}
	epoch, err := r.CommandEpoch(userID, canvasID)
	if err != nil {
		return err
	}
	existing, err := r.CanvasEntities(canvasID, epoch.Epoch)
	if err != nil {
		return err
	}
	active, err := r.ActiveCanvasFields(canvasID, epoch.Epoch)
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	var keys []string
	for _, row := range active {
		if !seen[row.EntityKey] {
			seen[row.EntityKey] = true
			keys = append(keys, row.EntityKey)
		}
	}
	if err := r.SoftDeleteCanvasEntityFields(canvasID, epoch.Epoch, keys, project.Revision, "seed:replace"); err != nil {
		return err
	}
	entities, fields, err := fieldsource.FlattenDocument(canvasID, epoch.Epoch, doc, project.Revision, "seed:replace", project.UpdatedAt, existing)
	if err != nil {
		return err
	}
	mutations := make([]CanvasEntityMutation, 0, len(entities))
	for _, entity := range entities {
		mutations = append(mutations, CanvasEntityMutation{
			EntityKey:      entity.EntityKey,
			Version:        entity.Version,
			Deleted:        entity.Deleted,
			CommitRevision: project.Revision,
			UpdatedAt:      entity.UpdatedAt,
		})
	}
	if _, err := r.UpsertCanvasEntitiesCAS(canvasID, epoch.Epoch, mutations); err != nil {
		return err
	}
	return r.UpsertCanvasFields(fields)
}
