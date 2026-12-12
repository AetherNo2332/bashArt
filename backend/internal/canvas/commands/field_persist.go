package commands

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func loadCommandState(tx *repository.Repository, p identity.Principal, id string, allowDeleted ...bool) (*model.CanvasProject, *model.CanvasDocumentEpoch, map[string]model.CanvasEntityVersion, Document, error) {
	row, err := tx.CanvasProjectForUser(p.OwnerID, id)
	if err != nil {
		return nil, nil, nil, nil, failure("entity_deleted", "画布不存在")
	}
	epoch, seededDoc, err := ensureCommandEpoch(tx, p.OwnerID, row)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if epoch.Deleted && (len(allowDeleted) == 0 || !allowDeleted[0]) {
		return nil, nil, nil, nil, failure("entity_deleted", "画布已删除")
	}
	doc, err := loadFieldSourceDocument(tx, row, epoch, seededDoc)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	versions, err := tx.CommandVersions(id, epoch.Epoch)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return row, epoch, versions, doc, nil
}

func ensureCommandEpoch(tx *repository.Repository, ownerID string, row *model.CanvasProject) (*model.CanvasDocumentEpoch, Document, error) {
	epoch, err := tx.CommandEpoch(ownerID, row.ID)
	if err == nil {
		return epoch, nil, nil
	}
	if !tx.IsMissing(err) {
		return nil, nil, err
	}
	doc := Document{"nodes": []any{}, "connections": []any{}}
	epoch = &model.CanvasDocumentEpoch{CanvasID: row.ID, OwnerID: ownerID, Epoch: newID(), Deleted: false, UpdatedAt: time.Now()}
	if saveErr := tx.SaveCommandEpoch(epoch); saveErr != nil {
		return nil, nil, saveErr
	}
	if err := seedFieldSourceFromDocument(tx, row, epoch, doc); err != nil {
		return nil, nil, err
	}
	return epoch, doc, nil
}

func computeDocumentByteDelta(before, after Document) (int64, error) {
	afterRaw, err := canonical(after)
	if err != nil {
		return 0, err
	}
	beforeRaw, err := canonical(before)
	if err != nil {
		return 0, err
	}
	return int64(len(afterRaw) - len(beforeRaw)), nil
}

func savePersistedCommandRow(tx *repository.Repository, prior, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, before, after Document, opID string, changes ChangeSet, deltaBytes int64, event model.CanvasCommandEvent) error {
	changesJSON, _ := canonical(changes)
	writeRow := *row
	writeRow.Revision = prior.Revision
	if err := tx.SaveCanvasCommandRow(repository.CanvasRowWrite{
		Before: prior, After: &writeRow, BeforeDoc: before, AfterDoc: after,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
		DeltaBytes:  deltaBytes, Surface: repository.CanvasChangeSurfaceAgent, ChangeActor: repository.CanvasChangeActorAgent,
		OperationID: opID, Epoch: epoch, ChangesJSON: changesJSON, Events: []model.CanvasCommandEvent{event},
	}); err != nil {
		return err
	}
	*row = writeRow
	return nil
}

func loadFieldSourceDocument(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, seeded Document) (Document, error) {
	if seeded != nil {
		return seeded, nil
	}
	assembled, err := tx.AssembleCanvasDocument(row.ID, epoch.Epoch)
	if err != nil || assembled == nil {
		return nil, failure("invalid_document", "画布文档不可读取")
	}
	return Document(assembled), nil
}

func seedFieldSourceFromDocument(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, doc Document) error {
	existing, err := tx.CanvasEntities(row.ID, epoch.Epoch)
	if err != nil {
		return err
	}
	entities, fields, err := fieldsource.FlattenDocument(row.ID, epoch.Epoch, doc, row.Revision, "seed:commands", row.UpdatedAt, existing)
	if err != nil {
		return err
	}
	mutations := make([]repository.CanvasEntityMutation, 0, len(entities))
	for _, entity := range entities {
		mutations = append(mutations, repository.CanvasEntityMutation{
			EntityKey:      entity.EntityKey,
			Version:        entity.Version,
			Deleted:        entity.Deleted,
			CommitRevision: row.Revision,
			UpdatedAt:      entity.UpdatedAt,
		})
	}
	if _, err := tx.UpsertCanvasEntitiesCAS(row.ID, epoch.Epoch, mutations); err != nil {
		return err
	}
	return tx.UpsertCanvasFields(fields)
}

func persistCreateFieldSource(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, opID string, doc Document, now time.Time) (map[string]model.CanvasEntityVersion, error) {
	entities, fields, err := fieldsource.FlattenDocument(row.ID, epoch.Epoch, doc, row.Revision, opID, now, nil)
	if err != nil {
		return nil, err
	}
	mutations := make([]repository.CanvasEntityMutation, 0, len(entities))
	for _, entity := range entities {
		mutations = append(mutations, repository.CanvasEntityMutation{
			EntityKey:      entity.EntityKey,
			Version:        entity.Version,
			Deleted:        entity.Deleted,
			CommitRevision: row.Revision,
			UpdatedAt:      now,
		})
	}
	saved, err := tx.UpsertCanvasEntitiesCAS(row.ID, epoch.Epoch, mutations)
	if err != nil {
		return nil, err
	}
	if err := tx.UpsertCanvasFields(fields); err != nil {
		return nil, err
	}
	if err := syncSavedEntitiesToLegacyVersions(tx, saved, nil); err != nil {
		return nil, err
	}
	versions := make(map[string]model.CanvasEntityVersion, len(saved))
	for _, entity := range saved {
		versions[entity.EntityKey] = model.CanvasEntityVersion{
			CanvasID:   entity.CanvasID,
			Epoch:      entity.Epoch,
			EntityKey:  entity.EntityKey,
			Version:    entity.Version,
			Generation: entity.Generation,
			Deleted:    entity.Deleted,
		}
	}
	return versions, nil
}

func persistFieldSourcePlan(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, opID string, plan PlanResult, fullReset bool) ([]model.CanvasEntity, error) {
	if fullReset {
		return persistFullDocumentFieldSource(tx, row, epoch, opID, plan)
	}
	existingFields, err := tx.ActiveCanvasFields(row.ID, epoch.Epoch)
	if err != nil {
		return nil, err
	}
	if len(existingFields) == 0 {
		return persistFullDocumentFieldSource(tx, row, epoch, opID, plan)
	}
	return persistIncrementalFieldSource(tx, row, epoch, opID, plan)
}

func persistFullDocumentFieldSource(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, opID string, plan PlanResult) ([]model.CanvasEntity, error) {
	entities, fields, err := fieldsource.FlattenDocument(row.ID, epoch.Epoch, plan.Document, row.Revision, opID, epoch.UpdatedAt, nil)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(entities))
	mutations := make([]repository.CanvasEntityMutation, 0, len(entities)+len(plan.WriteSet))
	for _, entity := range entities {
		seen[entity.EntityKey] = true
		mutations = append(mutations, repository.CanvasEntityMutation{
			EntityKey:      entity.EntityKey,
			Version:        row.Revision,
			Deleted:        entity.Deleted,
			ForcedBirth:    plan.Changes.RecreatedEntities[entity.EntityKey],
			CommitRevision: row.Revision,
			UpdatedAt:      epoch.UpdatedAt,
		})
	}
	for key := range plan.WriteSet {
		if seen[key] {
			continue
		}
		mutations = append(mutations, repository.CanvasEntityMutation{
			EntityKey:      key,
			Version:        row.Revision,
			Deleted:        planEntityDeleted(plan.Changes, key),
			ForcedBirth:    plan.Changes.RecreatedEntities[key],
			CommitRevision: row.Revision,
			UpdatedAt:      epoch.UpdatedAt,
		})
	}
	saved, err := tx.UpsertCanvasEntitiesCAS(row.ID, epoch.Epoch, mutations)
	if err != nil {
		return nil, err
	}
	if err := tx.UpsertCanvasFields(fields); err != nil {
		return nil, err
	}
	if err := syncSavedEntitiesToLegacyVersions(tx, saved, plan.Changes.RecreatedEntities); err != nil {
		return nil, err
	}
	return saved, nil
}

func persistIncrementalFieldSource(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, opID string, plan PlanResult) ([]model.CanvasEntity, error) {
	mutations := buildIncrementalEntityMutations(row.Revision, epoch.UpdatedAt, plan)
	saved, err := tx.UpsertCanvasEntitiesCAS(row.ID, epoch.Epoch, mutations)
	if err != nil {
		return nil, err
	}
	resetKeys, fieldsToUpsert, err := buildIncrementalFieldWrites(row.ID, epoch.Epoch, row.Revision, opID, plan.Changes)
	if err != nil {
		return nil, err
	}
	if err := tx.SoftDeleteCanvasEntityFields(row.ID, epoch.Epoch, resetKeys, row.Revision, opID); err != nil {
		return nil, err
	}
	if err := tx.UpsertCanvasFields(fieldsToUpsert); err != nil {
		return nil, err
	}
	if err := syncSavedEntitiesToLegacyVersions(tx, saved, plan.Changes.RecreatedEntities); err != nil {
		return nil, err
	}
	return saved, nil
}

func syncSavedEntitiesToLegacyVersions(tx *repository.Repository, saved []model.CanvasEntity, recreated map[string]bool) error {
	if len(saved) == 0 {
		return nil
	}
	rows := make([]model.CanvasEntityVersion, 0, len(saved))
	for _, entity := range saved {
		rows = append(rows, model.CanvasEntityVersion{
			CanvasID:   entity.CanvasID,
			Epoch:      entity.Epoch,
			EntityKey:  entity.EntityKey,
			Version:    entity.Version,
			Generation: entity.Generation,
			Deleted:    entity.Deleted,
		})
	}
	return tx.SaveCommandVersions(rows, recreated)
}

func buildIncrementalEntityMutations(revision int64, updatedAt time.Time, plan PlanResult) []repository.CanvasEntityMutation {
	keys := make(map[string]bool, len(plan.WriteSet)+len(plan.Changes.Fields)+2)
	for key := range plan.WriteSet {
		keys[key] = true
	}
	for _, change := range plan.Changes.Entities {
		keys[change.Key] = true
	}
	if plan.Changes.NodeOrder != nil {
		keys[fieldsource.NodeOrderEntityKey] = true
	}
	if plan.Changes.ConnectionOrder != nil {
		keys[fieldsource.ConnectionOrderEntityKey] = true
	}
	for field := range plan.Changes.Fields {
		keys[fieldsource.ProjectEntityPrefix+field] = true
	}
	mutations := make([]repository.CanvasEntityMutation, 0, len(keys))
	for key := range keys {
		mutations = append(mutations, repository.CanvasEntityMutation{
			EntityKey:      key,
			Version:        revision,
			Deleted:        planEntityDeleted(plan.Changes, key),
			ForcedBirth:    plan.Changes.RecreatedEntities[key],
			CommitRevision: revision,
			UpdatedAt:      updatedAt,
		})
	}
	return mutations
}

func buildIncrementalFieldWrites(canvasID, epoch string, revision int64, opID string, changes ChangeSet) ([]string, []model.CanvasField, error) {
	var resetKeys []string
	var writes []model.CanvasField
	for _, change := range changes.Entities {
		resetKeys = append(resetKeys, change.Key)
		if change.Delete || change.Value == nil {
			continue
		}
		rows, err := fieldsource.FlattenMap(canvasID, epoch, change.Key, change.Value, revision, opID)
		if err != nil {
			return nil, nil, err
		}
		writes = append(writes, rows...)
	}
	if changes.NodeOrder != nil {
		encoded, err := json.Marshal(changes.NodeOrder)
		if err != nil {
			return nil, nil, err
		}
		writes = append(writes, model.CanvasField{CanvasID: canvasID, Epoch: epoch, EntityKey: fieldsource.NodeOrderEntityKey, Path: "", ValueJSON: string(encoded), Deleted: false, CommitRevision: revision, OperationID: opID})
	}
	if changes.ConnectionOrder != nil {
		encoded, err := json.Marshal(changes.ConnectionOrder)
		if err != nil {
			return nil, nil, err
		}
		writes = append(writes, model.CanvasField{CanvasID: canvasID, Epoch: epoch, EntityKey: fieldsource.ConnectionOrderEntityKey, Path: "", ValueJSON: string(encoded), Deleted: false, CommitRevision: revision, OperationID: opID})
	}
	for key, fc := range changes.Fields {
		entityKey := fieldsource.ProjectEntityPrefix + key
		resetKeys = append(resetKeys, entityKey)
		if fc.Delete {
			continue
		}
		rows, err := fieldsource.FlattenValue(canvasID, epoch, entityKey, fc.Value, revision, opID)
		if err != nil {
			return nil, nil, err
		}
		writes = append(writes, rows...)
	}
	return resetKeys, writes, nil
}

func planEntityDeleted(changes ChangeSet, entityKey string) bool {
	for _, change := range changes.Entities {
		if change.Key == entityKey {
			return change.Delete
		}
	}
	if strings.HasPrefix(entityKey, fieldsource.ProjectEntityPrefix) {
		field := strings.TrimPrefix(entityKey, fieldsource.ProjectEntityPrefix)
		if fc, ok := changes.Fields[field]; ok {
			return fc.Delete
		}
	}
	return false
}

func recordPersistedCanvasChange(tx *repository.Repository, ownerID, canvasID string, revision int64, opID string, epoch *model.CanvasDocumentEpoch, changes ChangeSet) {
	changesJSON, _ := canonical(changes)
	wm := NewCanvasWatermark(canvasID, epoch.Epoch, revision, epoch.EventSeq)
	tx.RecordCanvasChange(repository.CanvasChange{
		UserID:        ownerID,
		CanvasID:      wm.CanvasID,
		Revision:      wm.Revision,
		Actor:         repository.CanvasChangeActorAgent,
		Surface:       repository.CanvasChangeSurfaceAgent,
		OperationID:   opID,
		DocumentEpoch: wm.DocumentEpoch,
		EventSeq:      wm.EventSeq,
		ChangesJSON:   changesJSON,
	})
}
