package runops

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/repository"
)

// CanvasStateRead is the transaction-bound canvas state read port. Identity is
// fixed at construction so the caller cannot widen the run's read scope.
type CanvasStateRead struct {
	repo             *repository.Repository
	userID, canvasID string
	models           *canvasruntime.NodeModels
	projection       canvasruntime.ReadProjection
}

func NewCanvasStateRead(repo *repository.Repository, userID, canvasID string, models *canvasruntime.NodeModels, projection canvasruntime.ReadProjection) (CanvasStatePort, error) {
	if repo == nil || userID == "" || canvasID == "" {
		return nil, ErrUnavailable
	}
	return &CanvasStateRead{repo, userID, canvasID, models, projection}, nil
}

func (h *CanvasStateRead) ReadSnapshot(userID, canvasID string) (CanvasReadSnapshot, error) {
	if h == nil || h.repo == nil || h.userID != userID || h.canvasID != canvasID {
		return CanvasReadSnapshot{}, ErrUnavailable
	}
	row, _, doc, err := h.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return CanvasReadSnapshot{}, err
	}
	if row == nil || doc == nil {
		return CanvasReadSnapshot{}, ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	return CanvasReadSnapshot{CanvasID: row.ID, OwnerID: row.UserID, Revision: row.Revision, Document: raw}, err
}

func (h *CanvasStateRead) ReadPage(req CanvasPageRequest, delivered func(json.RawMessage, []string, bool)) (json.RawMessage, error) {
	if h == nil || h.repo == nil || delivered == nil || req.Snapshot.OwnerID != h.userID || req.Snapshot.CanvasID != h.canvasID {
		return nil, ErrUnavailable
	}
	var doc map[string]any
	if err := json.Unmarshal(req.Snapshot.Document, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrUnavailable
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
	result, err := (canvasruntime.ReadAdapter{Host: h.projection}).PageSelected(h.repo, h.userID, h.canvasID, doc, a.Offset, a.NodeIDs, a.FocusNodeIDs, req.Depth, req.Related, a.StoryboardOffset, a.ConnectionOffset, 0, read)
	if err != nil {
		return nil, err
	}
	if marshalErr != nil {
		return nil, marshalErr
	}
	return json.Marshal(result)
}

func (h *CanvasStateRead) RecordDeliveryRevisions(raw json.RawMessage, nodes []DeliveredCanvasNode) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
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

// CanvasRevision is the owned-revision reader for a run's canvas. It never
// returns a revision for another owner or a missing canvas.
type CanvasRevision struct{ repo *repository.Repository }

func NewCanvasRevision(repo *repository.Repository) (CanvasRevisionReader, error) {
	if repo == nil {
		return nil, ErrUnavailable
	}
	return CanvasRevision{repo}, nil
}

func (h CanvasRevision) CanvasRevision(userID, canvasID string) (int64, error) {
	if h.repo == nil {
		return 0, ErrUnavailable
	}
	row, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, ErrUnavailable
	}
	return row.Revision, nil
}

var _ CanvasStatePort = (*CanvasStateRead)(nil)
var _ CanvasRevisionReader = CanvasRevision{}
