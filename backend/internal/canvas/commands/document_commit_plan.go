package commands

import (
	gomaps "maps"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func buildDocumentCommitPlan(beforeDoc, nextDoc Document, fullReset bool) PlanResult {
	changes := Diff(beforeDoc, nextDoc)
	inverse := Diff(nextDoc, beforeDoc)
	writeSet := map[string]bool{}
	for _, e := range changes.Entities {
		writeSet[e.Key] = true
	}
	for k := range changes.Fields {
		writeSet["project:"+k] = true
	}
	if changes.NodeOrder != nil {
		writeSet["project:nodeOrder"] = true
	}
	if changes.ConnectionOrder != nil {
		writeSet["project:connectionOrder"] = true
	}
	if fullReset {
		for _, n := range maps(nextDoc["nodes"]) {
			if id := text(n["id"]); id != "" {
				writeSet["node:"+id] = true
			}
		}
		for _, c := range maps(nextDoc["connections"]) {
			if id := text(c["id"]); id != "" {
				writeSet["connection:"+id] = true
			}
		}
		for k := range nextDoc {
			if k != "nodes" && k != "connections" {
				writeSet["project:"+k] = true
			}
		}
	}
	return PlanResult{
		Document:    gomaps.Clone(nextDoc),
		Changes:     changes,
		Inverse:     inverse,
		WriteSet:    writeSet,
		ResourceIDs: resourceIDs(nextDoc),
	}
}

func persistLegacyCreateVersions(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, doc Document) (map[string]model.CanvasEntityVersion, error) {
	rows := legacyEntityVersionsFromDoc(row, epoch, doc)
	if err := tx.SaveCommandVersions(rows); err != nil {
		return nil, err
	}
	out := make(map[string]model.CanvasEntityVersion, len(rows))
	for _, r := range rows {
		out[r.EntityKey] = r
	}
	return out, nil
}

func persistLegacyPlanVersions(tx *repository.Repository, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, plan PlanResult) ([]model.CanvasEntity, error) {
	mutations := buildIncrementalEntityMutations(row.Revision, epoch.UpdatedAt, plan)
	rows := make([]model.CanvasEntityVersion, 0, len(mutations))
	out := make([]model.CanvasEntity, 0, len(mutations))
	for _, m := range mutations {
		rows = append(rows, model.CanvasEntityVersion{
			CanvasID: row.ID, Epoch: epoch.Epoch, EntityKey: m.EntityKey, Version: m.Version, Deleted: m.Deleted,
		})
	}
	if err := tx.SaveCommandVersions(rows, plan.Changes.RecreatedEntities); err != nil {
		return nil, err
	}
	versions, err := tx.CommandVersions(row.ID, epoch.Epoch)
	if err != nil {
		return nil, err
	}
	for _, m := range mutations {
		v := versions[m.EntityKey]
		out = append(out, model.CanvasEntity{
			CanvasID: row.ID, Epoch: epoch.Epoch, EntityKey: m.EntityKey,
			Version: v.Version, Generation: v.Generation, Deleted: v.Deleted,
			CommitRevision: row.Revision, UpdatedAt: epoch.UpdatedAt,
		})
	}
	return out, nil
}

func legacyEntityVersionsFromDoc(row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, doc Document) []model.CanvasEntityVersion {
	rows := []model.CanvasEntityVersion{}
	for _, n := range maps(doc["nodes"]) {
		if id := text(n["id"]); id != "" {
			rows = append(rows, model.CanvasEntityVersion{CanvasID: row.ID, Epoch: epoch.Epoch, EntityKey: "node:" + id, Version: row.Revision})
		}
	}
	for _, c := range maps(doc["connections"]) {
		if id := text(c["id"]); id != "" {
			rows = append(rows, model.CanvasEntityVersion{CanvasID: row.ID, Epoch: epoch.Epoch, EntityKey: "connection:" + id, Version: row.Revision})
		}
	}
	for k := range doc {
		if k != "nodes" && k != "connections" {
			rows = append(rows, model.CanvasEntityVersion{CanvasID: row.ID, Epoch: epoch.Epoch, EntityKey: "project:" + k, Version: row.Revision})
		}
	}
	return rows
}

func normalizedCommitOperationID(opID string) string {
	if opID != "" {
		return opID
	}
	return "commit:" + newID()
}

func normalizeCommitAttribution(req DocumentCommitRequest) (string, string) {
	surface := req.Surface
	if surface == "" {
		surface = repository.CanvasChangeSurfaceProgram
	}
	actor := req.Actor
	if actor == "" {
		if surface == repository.CanvasChangeSurfaceAgent {
			actor = repository.CanvasChangeActorAgent
		} else {
			actor = repository.CanvasChangeActorBrowser
		}
	}
	return surface, actor
}

func normalizeLeaseHolder(req DocumentCommitRequest) repository.LeaseHolder {
	if req.LeaseHolder.Kind != "" {
		return req.LeaseHolder
	}
	if req.Actor == repository.CanvasChangeActorAgent || req.Surface == repository.CanvasChangeSurfaceAgent {
		return repository.LeaseHolder{Kind: repository.LeaseHolderAgent}
	}
	return repository.LeaseHolder{Kind: repository.LeaseHolderBrowser}
}
