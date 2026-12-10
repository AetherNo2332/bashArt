package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type step17CanvasRead struct {
	repo             *repository.Repository
	userID, canvasID string
	models           *canvasruntime.NodeModels
}

func newStep17CanvasStateRead(repo *repository.Repository, userID, canvasID string, models *canvasruntime.NodeModels) (runops.CanvasStatePort, error) {
	if repo == nil || userID == "" || canvasID == "" {
		return nil, runops.ErrUnavailable
	}
	return &step17CanvasRead{repo, userID, canvasID, models}, nil
}
func (h *step17CanvasRead) ReadSnapshot(userID, canvasID string) (runops.CanvasReadSnapshot, error) {
	if h == nil || h.repo == nil || h.userID != userID || h.canvasID != canvasID {
		return runops.CanvasReadSnapshot{}, runops.ErrUnavailable
	}
	row, _, doc, err := h.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return runops.CanvasReadSnapshot{}, err
	}
	if row == nil || doc == nil {
		return runops.CanvasReadSnapshot{}, runops.ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	return runops.CanvasReadSnapshot{CanvasID: row.ID, OwnerID: row.UserID, Revision: row.Revision, Document: raw}, err
}
func (h *step17CanvasRead) ReadPage(req runops.CanvasPageRequest, delivered func(json.RawMessage, []string, bool)) (json.RawMessage, error) {
	if h == nil || h.repo == nil || delivered == nil || req.Snapshot.OwnerID != h.userID || req.Snapshot.CanvasID != h.canvasID {
		return nil, runops.ErrUnavailable
	}
	var doc map[string]any
	if err := json.Unmarshal(req.Snapshot.Document, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, runops.ErrUnavailable
	}
	read := canvasruntime.CanvasReadOptions{View: req.View, Connections: req.Connections}
	read.Revision = &req.Snapshot.Revision
	read.Models = h.models
	var marshalErr error
	read.Delivered = func(node map[string]any, keys []string, whole bool) {
		if marshalErr != nil {
			return
		}
		raw, err := json.Marshal(node)
		if err != nil {
			marshalErr = err
			return
		}
		delivered(raw, keys, whole)
	}
	a := req.Args
	result, err := (canvasruntime.ReadAdapter{Host: step17ReadProjection()}).PageSelected(h.repo, h.userID, h.canvasID, doc, a.Offset, a.NodeIDs, a.FocusNodeIDs, req.Depth, req.Related, a.StoryboardOffset, a.ConnectionOffset, 0, read)
	if err != nil {
		return nil, err
	}
	if marshalErr != nil {
		return nil, marshalErr
	}
	return json.Marshal(result)
}
func (h *step17CanvasRead) RecordDeliveryRevisions(raw json.RawMessage, nodes []runops.DeliveredCanvasNode) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	var ledger *canvasruntime.CanvasReadLedger
	if err := json.Unmarshal(raw, &ledger); err != nil {
		return nil, err
	}
	delivered := make([]canvasruntime.DeliveredNode, 0, len(nodes))
	for _, item := range nodes {
		var node map[string]any
		if err := json.Unmarshal(item.Node, &node); err != nil {
			return nil, err
		}
		delivered = append(delivered, canvasruntime.DeliveredNode{Node: node, Keys: item.Keys, Whole: item.Whole})
	}
	canvasruntime.CloudAgentRecordDeliveredRevisions(h.repo, h.userID, h.canvasID, ledger, delivered)
	return json.Marshal(ledger)
}

type step17CanvasRevision struct{ repo *repository.Repository }

func (h step17CanvasRevision) CanvasRevision(userID, canvasID string) (int64, error) {
	if h.repo == nil {
		return 0, runops.ErrUnavailable
	}
	row, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, runops.ErrUnavailable
	}
	return row.Revision, nil
}
