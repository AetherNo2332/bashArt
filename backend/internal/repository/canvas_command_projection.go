package repository

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

func canvasEpochID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// syncLegacyCanvasDocWrite projects a whole-document mutation onto command events and S1 field rows.
func (r *Repository) syncLegacyCanvasDocWrite(before *model.CanvasProject, old map[string]any, after *model.CanvasProject, next map[string]any, reset bool) error {
	return r.projectCanvasWrite(before, old, after, next, reset, nil)
}

func (r *Repository) projectCanvasWrite(before *model.CanvasProject, old map[string]any, after *model.CanvasProject, next map[string]any, reset bool, agent *AgentActor) error {
	present, err := r.hasCommandSchema()
	if err != nil || !present {
		return err
	}
	if next == nil {
		return fmt.Errorf("canvas document is null")
	}
	if err := guardMediaVersionRecords(old, next); err != nil {
		return err
	}
	epoch, err := r.CommandEpoch(after.UserID, after.ID)
	newEpoch := r.IsMissing(err)
	if err != nil && !newEpoch {
		return err
	}
	if newEpoch {
		epoch = &model.CanvasDocumentEpoch{CanvasID: after.ID, OwnerID: after.UserID}
	}
	if newEpoch || reset || (epoch.Deleted && next["_deleted"] != true) {
		epoch.Epoch, err = canvasEpochID()
		if err != nil {
			return err
		}
		newEpoch = true
	}
	epoch.EventSeq++
	epoch.Deleted = next["_deleted"] == true
	epoch.UpdatedAt = time.Now()
	versions, err := r.CommandVersions(after.ID, epoch.Epoch)
	if err != nil {
		return err
	}
	rows, changedVersions, entities, changes := diffLegacyProjectionChanges(after.ID, epoch.Epoch, after.Revision, newEpoch, old, next, versions)
	if err = r.SaveCommandVersions(rows); err != nil {
		return err
	}
	if err = r.fenceLegacyMediaOutputOwners(after.UserID, after.ID, epoch.Epoch, old, next); err != nil {
		return err
	}
	values := map[string]int64{}
	generations, changedGenerations := map[string]int64{}, map[string]int64{}
	for _, value := range rows {
		versions[value.EntityKey] = value
		changedGenerations[value.EntityKey] = value.Generation
	}
	for key, value := range versions {
		values[key] = value.Version
		generations[key] = value.Generation
	}
	op := fmt.Sprintf("legacy:%d:%d", after.Revision, epoch.EventSeq)
	return r.finishLegacyCanvasProjection(after, epoch, op, next, rows, newEpoch, values, generations, changedVersions, changedGenerations, changes, entities, agent)
}

func diffLegacyProjectionChanges(canvasID, epochID string, revision int64, newEpoch bool, old, next map[string]any, versions map[string]model.CanvasEntityVersion) ([]model.CanvasEntityVersion, map[string]int64, []any, map[string]any) {
	rows := []model.CanvasEntityVersion{}
	changedVersions := map[string]int64{}
	entities := []any{}
	fields := map[string]any{}
	changes := map[string]any{"entities": entities, "fields": fields}
	write := func(key string, deleted bool) {
		v := model.CanvasEntityVersion{CanvasID: canvasID, Epoch: epochID, EntityKey: key, Version: revision, Deleted: deleted}
		rows = append(rows, v)
		versions[key] = v
		changedVersions[key] = v.Version
	}
	for _, group := range []struct{ field, prefix, orderKey string }{{"nodes", "node:", "nodeOrder"}, {"connections", "connection:", "connectionOrder"}} {
		diffLegacyEntityGroup(group.field, group.prefix, group.orderKey, newEpoch, old, next, write, &entities, changes)
	}
	for key, value := range next {
		if key != "nodes" && key != "connections" && (newEpoch || !reflect.DeepEqual(old[key], value)) {
			write("project:"+key, false)
			fields[key] = map[string]any{"value": value}
		}
	}
	for key := range old {
		if _, ok := next[key]; !ok && key != "nodes" && key != "connections" {
			write("project:"+key, true)
			fields[key] = map[string]any{"delete": true}
		}
	}
	return rows, changedVersions, entities, changes
}

func diffLegacyEntityGroup(field, prefix, orderKey string, newEpoch bool, old, next map[string]any, write func(string, bool), entities *[]any, changes map[string]any) {
	prior, priorOrder := indexLegacyEntities(old, field)
	current, currentOrder := indexLegacyEntities(next, field)
	for id, value := range current {
		if newEpoch || !reflect.DeepEqual(prior[id], value) {
			write(prefix+id, false)
			*entities = append(*entities, map[string]any{"key": prefix + id, "value": value})
			if field == "nodes" && (value["type"] == "drawing" || prior[id]["type"] == "drawing") {
				write("drawing:"+id, false)
			}
		}
	}
	for id, value := range prior {
		if current[id] == nil {
			write(prefix+id, true)
			*entities = append(*entities, map[string]any{"key": prefix + id, "delete": true})
			if value["type"] == "drawing" {
				write("drawing:"+id, true)
			}
		}
	}
	if newEpoch || !reflect.DeepEqual(priorOrder, currentOrder) {
		write("project:"+orderKey, false)
		changes[orderKey] = currentOrder
	}
}

func indexLegacyEntities(doc map[string]any, field string) (map[string]map[string]any, []string) {
	out, order := map[string]map[string]any{}, []string{}
	list, _ := fieldsource.ObjectSlice(doc[field])
	for _, raw := range list {
		if value, ok := raw.(map[string]any); ok {
			if id, ok := value["id"].(string); ok {
				out[id] = value
				order = append(order, id)
			}
		}
	}
	return out, order
}

func (r *Repository) finishLegacyCanvasProjection(after *model.CanvasProject, epoch *model.CanvasDocumentEpoch, op string, next map[string]any, rows []model.CanvasEntityVersion, newEpoch bool, values, generations, changedVersions, changedGenerations map[string]int64, changes map[string]any, entities []any, agent *AgentActor) error {
	if err := r.syncProjectedFieldSource(after, epoch, op, next, rows, newEpoch); err != nil {
		return err
	}
	snapshot := map[string]any{"protocolVersion": 1, "canvasId": after.ID, "documentEpoch": epoch.Epoch, "revision": after.Revision, "eventSeq": epoch.EventSeq, "document": next, "entityVersions": values, "entityGenerations": generations}
	changes["entities"] = entities
	event := map[string]any{"protocolVersion": 1, "canvasId": after.ID, "documentEpoch": epoch.Epoch, "operationId": op, "clientId": "legacy", "actorId": after.UserID, "revision": after.Revision, "eventSeq": epoch.EventSeq, "changes": changes, "entityVersions": changedVersions, "entityGenerations": changedGenerations}
	if agent != nil {
		event["actorKind"] = "agent"
		event["clientId"] = "agent"
		if agent.RunID != "" {
			event["clientId"] = "agent:" + agent.RunID
		}
		if agent.UserID != "" {
			event["actorId"] = agent.UserID
		}
	}
	if newEpoch || epoch.Deleted {
		event["reset"] = snapshot
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err = r.InsertCommandEvent(&model.CanvasCommandEvent{CanvasID: after.ID, OwnerID: after.UserID, Epoch: epoch.Epoch, Sequence: epoch.EventSeq, OperationID: op, EventJSON: string(encoded), CreatedAt: epoch.UpdatedAt}); err != nil {
		return err
	}
	if err = r.SaveCommandEpoch(epoch); err != nil {
		return err
	}
	nextRaw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	refs, err := assets.CollectDocumentResourceReferences(string(nextRaw))
	if err != nil {
		return err
	}
	current := []string{}
	if !epoch.Deleted {
		for _, ref := range refs {
			current = append(current, ref.ResourceID)
		}
	}
	// 非命令事件只用于同步，不用于撤销。快照资源有自己的有界保留；只有真正的命令历史持有撤销引用。
	if err = r.SaveCommandResources(after.UserID, after.ID, epoch.Epoch, op, current, nil); err != nil {
		return err
	}
	return r.releaseOrphanLegacyCommandResources(after.UserID, after.ID)
}

func (r *Repository) releaseOrphanLegacyCommandResources(ownerID, canvasID string) error {
	retained := r.db.Model(&model.CanvasActorHistory{}).Select("1").
		Where("canvas_actor_histories.owner_id = canvas_command_resources.owner_id AND canvas_actor_histories.canvas_id = canvas_command_resources.canvas_id AND canvas_actor_histories.epoch = canvas_command_resources.epoch AND canvas_actor_histories.operation_id = canvas_command_resources.operation_id")
	return r.db.Where("owner_id = ? AND canvas_id = ? AND kind = ? AND operation_id LIKE ?", ownerID, canvasID, "history", "legacy:%").
		Where("NOT EXISTS (?)", retained).Delete(&model.CanvasCommandResource{}).Error
}

func (r *Repository) syncProjectedFieldSource(after *model.CanvasProject, epoch *model.CanvasDocumentEpoch, op string, next map[string]any, rows []model.CanvasEntityVersion, newEpoch bool) error {
	if !r.db.Migrator().HasTable(&model.CanvasField{}) {
		return nil
	}
	existing, err := r.CanvasEntities(after.ID, epoch.Epoch)
	if err != nil {
		return err
	}
	for _, row := range rows {
		existing[row.EntityKey] = model.CanvasEntity{
			CanvasID:       row.CanvasID,
			Epoch:          row.Epoch,
			EntityKey:      row.EntityKey,
			Version:        row.Version,
			Generation:     row.Generation,
			Deleted:        row.Deleted,
			CommitRevision: after.Revision,
			UpdatedAt:      epoch.UpdatedAt,
		}
	}
	if newEpoch {
		entities, fields, err := fieldsource.FlattenDocument(after.ID, epoch.Epoch, next, after.Revision, op, epoch.UpdatedAt, existing)
		if err != nil {
			return err
		}
		mutations := make([]CanvasEntityMutation, 0, len(entities))
		for _, entity := range entities {
			mutations = append(mutations, CanvasEntityMutation{EntityKey: entity.EntityKey, Version: entity.Version, Deleted: entity.Deleted, CommitRevision: after.Revision, UpdatedAt: epoch.UpdatedAt})
		}
		if _, err := r.UpsertCanvasEntitiesCAS(after.ID, epoch.Epoch, mutations); err != nil {
			return err
		}
		return r.UpsertCanvasFields(fields)
	}
	active, err := r.ActiveCanvasFields(after.ID, epoch.Epoch)
	if err != nil {
		return err
	}
	var oldKeys []string
	seen := map[string]bool{}
	for _, f := range active {
		if !seen[f.EntityKey] {
			seen[f.EntityKey] = true
			oldKeys = append(oldKeys, f.EntityKey)
		}
	}
	if err := r.SoftDeleteCanvasEntityFields(after.ID, epoch.Epoch, oldKeys, after.Revision, op); err != nil {
		return err
	}
	entities, fields, err := fieldsource.FlattenDocument(after.ID, epoch.Epoch, next, after.Revision, op, epoch.UpdatedAt, existing)
	if err != nil {
		return err
	}
	mutations := make([]CanvasEntityMutation, 0, len(entities))
	for _, entity := range entities {
		mutations = append(mutations, CanvasEntityMutation{EntityKey: entity.EntityKey, Version: entity.Version, Deleted: entity.Deleted, CommitRevision: after.Revision, UpdatedAt: epoch.UpdatedAt})
	}
	if _, err := r.UpsertCanvasEntitiesCAS(after.ID, epoch.Epoch, mutations); err != nil {
		return err
	}
	return r.UpsertCanvasFields(fields)
}
