package commands

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// DocumentCommitRequest executes a document-level canvas write through commands.Service
// so Browser and Program surfaces share locking, S1 field rows, history and change notifications.
type DocumentCommitRequest struct {
	Principal        identity.Principal
	CanvasID         string
	OperationID      string
	ClientID         string
	Surface          string
	Actor            string
	ActorKind        string
	LeaseHolder      repository.LeaseHolder
	AllowCreate      bool
	CreateOnly       bool
	ExpectedRevision *int64
	ResetEpoch       bool
	PreserveHistory  bool
	HistoryReason    string
	EditProofs       []model.CanvasEditProof
	QuotaCheck       func(tx *repository.Repository, creating bool, deltaBytes int64) error
	BeforeMutate     func(tx *repository.Repository) (handled bool, err error)
	Mutate           func(tx *repository.Repository, existing *model.CanvasProject, before Document, now time.Time) (DocumentCommitMutation, error)
}

// DocumentCommitMutation carries the mutated document and row attributes for CommitDocument.
type DocumentCommitMutation struct {
	Document         Document
	ProjectID        *string
	Title            *string
	PreserveTitle    bool
	ReconcileRefs    bool
	ClearConnections bool
	NoOp             bool
	AfterWrite       func(tx *repository.Repository, row *model.CanvasProject, before, after Document, receipt Receipt) error
}

// DocumentCommitResult reports the persisted canvas row, assembled document and receipt.
type DocumentCommitResult struct {
	Row      *model.CanvasProject
	Document Document
	Receipt  Receipt
	Created  bool
	NoOp     bool
}

// CommitDocument runs a document-level commit, joining an active transaction if present.
func (s *Service) CommitDocument(ctx context.Context, req DocumentCommitRequest) (DocumentCommitResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo.InTransaction() {
		return s.commitDocumentInTx(s.repo, req)
	}
	var out DocumentCommitResult
	err := s.repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		res, err := s.commitDocumentInTx(tx, req)
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

// CommitDocumentInTx runs a document-level commit inside an existing database transaction.
func (s *Service) CommitDocumentInTx(tx *repository.Repository, req DocumentCommitRequest) (DocumentCommitResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commitDocumentInTx(tx, req)
}

func (s *Service) commitDocumentInTx(tx *repository.Repository, req DocumentCommitRequest) (DocumentCommitResult, error) {
	ownerID, err := commitOwnerID(req)
	if err != nil {
		return DocumentCommitResult{}, err
	}
	tx = tx.WithCanvasEditProofs(req.EditProofs)
	if err := tx.LockCanvasWrite(ownerID, req.CanvasID); err != nil {
		return DocumentCommitResult{}, err
	}
	if handled, err := runBeforeCommitHook(tx, req.BeforeMutate); err != nil || handled {
		return DocumentCommitResult{NoOp: handled}, err
	}
	existing, beforeDoc, epoch, stop, err := loadCommitTarget(tx, ownerID, req)
	if err != nil || stop {
		return DocumentCommitResult{Row: existing, NoOp: stop}, err
	}
	now := time.Now().UTC()
	nextDoc, mutation, stop, err := runCommitMutation(tx, existing, beforeDoc, req, now)
	if err != nil || stop {
		return DocumentCommitResult{Row: existing, Document: beforeDoc, NoOp: stop}, err
	}
	nextRaw, deltaBytes, err := checkCommitQuota(tx, existing == nil, beforeDoc, nextDoc, req.QuotaCheck)
	if err != nil {
		return DocumentCommitResult{}, err
	}
	if existing == nil {
		return commitCreateDocument(tx, ownerID, req, mutation, beforeDoc, nextDoc, nextRaw, deltaBytes, now)
	}
	return commitUpdateDocument(tx, ownerID, req, mutation, existing, epoch, beforeDoc, nextDoc, nextRaw, deltaBytes, now)
}

func commitOwnerID(req DocumentCommitRequest) (string, error) {
	ownerID := req.Principal.OwnerID
	if ownerID == "" {
		ownerID = req.Principal.ID
	}
	if ownerID == "" || req.CanvasID == "" {
		return "", failure("permission_denied", "缺少画布归属身份")
	}
	return ownerID, nil
}

func runBeforeCommitHook(tx *repository.Repository, fn func(*repository.Repository) (bool, error)) (bool, error) {
	if fn == nil {
		return false, nil
	}
	return fn(tx)
}

func loadCommitTarget(tx *repository.Repository, ownerID string, req DocumentCommitRequest) (*model.CanvasProject, Document, *model.CanvasDocumentEpoch, bool, error) {
	existing, err := tx.CanvasProjectForUser(ownerID, req.CanvasID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		existing = nil
		err = nil
	}
	if err != nil {
		return nil, nil, nil, false, err
	}
	if existing == nil && !req.AllowCreate {
		return nil, nil, nil, false, gorm.ErrRecordNotFound
	}
	if existing != nil && req.CreateOnly {
		return existing, nil, nil, true, nil
	}
	if err := checkCommitExpectedRevision(existing, req.ExpectedRevision); err != nil {
		return nil, nil, nil, false, err
	}
	beforeDoc := Document{"nodes": []any{}, "connections": []any{}}
	if existing == nil {
		return nil, beforeDoc, nil, false, nil
	}
	loadedDoc, epoch, loadErr := tx.CanvasDocumentForProject(existing)
	if loadErr != nil {
		return nil, nil, nil, false, loadErr
	}
	return existing, Document(loadedDoc), epoch, false, nil
}

func checkCommitExpectedRevision(existing *model.CanvasProject, expected *int64) error {
	if expected == nil {
		return nil
	}
	if existing == nil && *expected != 0 {
		return repository.ErrCanvasRevisionConflict
	}
	if existing != nil && existing.Revision != *expected {
		return repository.ErrCanvasRevisionConflict
	}
	return nil
}

func runCommitMutation(tx *repository.Repository, existing *model.CanvasProject, beforeDoc Document, req DocumentCommitRequest, now time.Time) (Document, DocumentCommitMutation, bool, error) {
	input, err := cloneDocument(beforeDoc)
	if err != nil {
		return nil, DocumentCommitMutation{}, false, err
	}
	mutation, err := req.Mutate(tx, existing, input, now)
	if err != nil || mutation.NoOp {
		return nil, mutation, mutation.NoOp, err
	}
	nextDoc := mutation.Document
	if nextDoc == nil {
		nextDoc = Document{}
	}
	nextDoc["id"] = req.CanvasID
	if mutation.ReconcileRefs && references.Enabled(nextDoc) {
		var prev map[string]any
		if existing != nil {
			prev = beforeDoc
		}
		reconciled, recErr := references.Reconcile(prev, nextDoc, capability.BuiltinRegistry(), uuid.NewString)
		if recErr != nil {
			return nil, mutation, false, recErr
		}
		nextDoc = Document(reconciled.Document)
		if mutation.ClearConnections {
			nextDoc["connections"] = []any{}
		}
	}
	return nextDoc, mutation, false, nil
}

func checkCommitQuota(tx *repository.Repository, creating bool, beforeDoc, nextDoc Document, fn func(*repository.Repository, bool, int64) error) (string, int64, error) {
	nextRaw, err := canonical(nextDoc)
	if err != nil {
		return "", 0, err
	}
	deltaBytes := int64(len(nextRaw))
	if !creating {
		beforeRaw, err := canonical(beforeDoc)
		if err != nil {
			return "", 0, err
		}
		deltaBytes -= int64(len(beforeRaw))
	}
	if fn != nil {
		if err := fn(tx, creating, deltaBytes); err != nil {
			return "", 0, err
		}
	}
	return nextRaw, deltaBytes, nil
}

func commitCreateDocument(tx *repository.Repository, ownerID string, req DocumentCommitRequest, mutation DocumentCommitMutation, beforeDoc, nextDoc Document, nextRaw string, deltaBytes int64, now time.Time) (DocumentCommitResult, error) {
	title := text(nextDoc["title"])
	if mutation.Title != nil {
		title = *mutation.Title
	}
	if title == "" {
		title = "未命名画布"
	}
	projectID := text(nextDoc["projectId"])
	if mutation.ProjectID != nil {
		projectID = *mutation.ProjectID
	}
	row := &model.CanvasProject{
		ID:        req.CanvasID,
		UserID:    ownerID,
		ProjectID: projectID,
		Title:     title,
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := tx.CreateCanvasCommandRow(row, deltaBytes); err != nil {
		return DocumentCommitResult{}, err
	}
	opID := normalizedCommitOperationID(req.OperationID)
	epoch, receipt, err := persistDocumentCreateArtifacts(tx, ownerID, req, row, opID, beforeDoc, nextDoc, now)
	if err != nil {
		return DocumentCommitResult{}, err
	}
	if req.PreserveHistory && req.HistoryReason == "initial" {
		if err := snapshots.CaptureDocumentHistory(tx, nil, nil, *row, nextDoc, "initial"); err != nil {
			return DocumentCommitResult{}, err
		}
	}
	surface, actor := normalizeCommitAttribution(req)
	changesJSON, _ := canonical(receipt.Changes)
	epochID, eventSeq := "", int64(0)
	if epoch != nil {
		epochID, eventSeq = epoch.Epoch, epoch.EventSeq
	}
	wm := NewCanvasWatermark(row.ID, epochID, row.Revision, eventSeq)
	tx.RecordCanvasChange(repository.CanvasChange{
		UserID: ownerID, CanvasID: wm.CanvasID, Revision: wm.Revision,
		Actor: actor, Surface: surface, OperationID: opID,
		DocumentEpoch: wm.DocumentEpoch, EventSeq: wm.EventSeq, ChangesJSON: changesJSON,
	})
	if mutation.AfterWrite != nil {
		if err := mutation.AfterWrite(tx, row, beforeDoc, nextDoc, receipt); err != nil {
			return DocumentCommitResult{}, err
		}
	}
	return DocumentCommitResult{Row: row, Document: nextDoc, Receipt: receipt, Created: true}, nil
}

func commitUpdateDocument(tx *repository.Repository, ownerID string, req DocumentCommitRequest, mutation DocumentCommitMutation, existing *model.CanvasProject, epoch *model.CanvasDocumentEpoch, beforeDoc, nextDoc Document, nextRaw string, deltaBytes int64, now time.Time) (DocumentCommitResult, error) {
	prior := *existing
	row := *existing
	row.UpdatedAt = now
	if mutation.Title != nil {
		row.Title = *mutation.Title
	} else if !mutation.PreserveTitle {
		if title, ok := nextDoc["title"].(string); ok {
			row.Title = title
		}
	}
	if mutation.ProjectID != nil {
		row.ProjectID = *mutation.ProjectID
	} else if pid, ok := nextDoc["projectId"].(string); ok {
		row.ProjectID = pid
	}
	opID := normalizedCommitOperationID(req.OperationID)
	hasCmdSchema, err := tx.HasCommandSchema()
	if err != nil {
		return DocumentCommitResult{}, err
	}
	hasFieldSchema := tx.HasFieldSourceSchema()
	leaseHolder := normalizeLeaseHolder(req)
	if err := tx.CheckCanvasEditLeasesDocs(ownerID, row.ID, beforeDoc, nextDoc, leaseHolder); err != nil {
		return DocumentCommitResult{}, err
	}
	var receipt Receipt
	var events []model.CanvasCommandEvent
	if hasCmdSchema {
		epoch, receipt, events, err = persistDocumentUpdateArtifacts(tx, ownerID, req, &prior, &row, epoch, opID, beforeDoc, nextDoc, hasFieldSchema, now)
		if err != nil {
			return DocumentCommitResult{}, err
		}
	} else {
		row.Revision = prior.Revision + 1
		changes := Diff(beforeDoc, nextDoc)
		inverse := Diff(nextDoc, beforeDoc)
		receipt = Receipt{
			Protocol: ProtocolVersion, CanvasWatermark: NewCanvasWatermark(row.ID, "", row.Revision, 0),
			OperationID: opID, ClientID: req.ClientID,
			ActorID: req.Principal.ID, ActorKind: req.ActorKind,
			Changes: changes, Inverse: &inverse,
		}
	}
	surface, actor := normalizeCommitAttribution(req)
	changesJSON, _ := canonical(receipt.Changes)
	writeRow := row
	writeRow.Revision = prior.Revision
	if err := tx.SaveCanvasCommandRow(repository.CanvasRowWrite{
		Before: &prior, After: &writeRow, BeforeDoc: beforeDoc, AfterDoc: nextDoc,
		LeaseHolder: leaseHolder, DeltaBytes: deltaBytes,
		Surface: surface, ChangeActor: actor, OperationID: opID,
		Epoch: epoch, ChangesJSON: changesJSON, Events: events,
	}); err != nil {
		return DocumentCommitResult{}, err
	}
	row.Revision = writeRow.Revision
	if req.PreserveHistory {
		reason := req.HistoryReason
		if reason == "" {
			reason = "automatic"
		}
		if err := snapshots.CaptureDocumentHistory(tx, &prior, beforeDoc, row, nextDoc, reason); err != nil {
			return DocumentCommitResult{}, err
		}
	}
	if mutation.AfterWrite != nil {
		if err := mutation.AfterWrite(tx, &row, beforeDoc, nextDoc, receipt); err != nil {
			return DocumentCommitResult{}, err
		}
	}
	return DocumentCommitResult{Row: &row, Document: nextDoc, Receipt: receipt}, nil
}

func persistDocumentCreateArtifacts(tx *repository.Repository, ownerID string, req DocumentCommitRequest, row *model.CanvasProject, opID string, beforeDoc, nextDoc Document, now time.Time) (*model.CanvasDocumentEpoch, Receipt, error) {
	changes := Diff(beforeDoc, nextDoc)
	inverse := Diff(nextDoc, beforeDoc)
	receipt := Receipt{
		Protocol: ProtocolVersion, CanvasWatermark: NewCanvasWatermark(row.ID, "", row.Revision, 0),
		OperationID: opID,
		ClientID:    req.ClientID, ActorID: req.Principal.ID, ActorKind: req.ActorKind,
		Changes: changes, Inverse: &inverse,
	}
	hasCmdSchema, err := tx.HasCommandSchema()
	if err != nil || !hasCmdSchema {
		return nil, receipt, err
	}
	nextSeq := int64(1)
	if prevEpoch, epochErr := tx.CommandEpoch(ownerID, row.ID); epochErr == nil && prevEpoch.EventSeq > 0 {
		nextSeq = prevEpoch.EventSeq + 1
	} else if epochErr != nil && !errors.Is(epochErr, gorm.ErrRecordNotFound) {
		return nil, Receipt{}, epochErr
	}
	epoch := &model.CanvasDocumentEpoch{
		CanvasID: row.ID, OwnerID: ownerID, Epoch: newID(),
		EventSeq: nextSeq, Deleted: nextDoc["_deleted"] == true, UpdatedAt: now,
	}
	if err := tx.SaveCommandEpoch(epoch); err != nil {
		return nil, Receipt{}, err
	}
	var versions map[string]model.CanvasEntityVersion
	if tx.HasFieldSourceSchema() {
		versions, err = persistCreateFieldSource(tx, row, epoch, opID, nextDoc, now)
	} else {
		versions, err = persistLegacyCreateVersions(tx, row, epoch, nextDoc)
	}
	if err != nil {
		return nil, Receipt{}, err
	}
	if err := tx.SaveCommandResources(ownerID, row.ID, epoch.Epoch, opID, resourceIDs(nextDoc), resourceIDs(nextDoc)); err != nil {
		return nil, Receipt{}, err
	}
	receipt.CanvasWatermark = NewCanvasWatermark(row.ID, epoch.Epoch, row.Revision, epoch.EventSeq)
	expected, gens := map[string]int64{}, map[string]int64{}
	for key, v := range versions {
		expected[key] = v.Version
		gens[key] = v.Generation
	}
	receipt.EntityVersions = expected
	receipt.EntityGenerations = gens
	encoded, err := canonical(receipt)
	if err != nil {
		return nil, Receipt{}, err
	}
	actionJSON, err := commitActionIntent(req, beforeDoc, opID, 0, receipt)
	if err != nil {
		return nil, Receipt{}, err
	}
	wm := receipt.Watermark()
	if err := tx.InsertCommandEvent(&model.CanvasCommandEvent{
		CanvasID: wm.CanvasID, Sequence: wm.EventSeq, OwnerID: ownerID,
		Epoch: wm.DocumentEpoch, OperationID: opID, EventJSON: encoded, ActionJSON: actionJSON, CreatedAt: now,
	}); err != nil {
		return nil, Receipt{}, err
	}
	return epoch, receipt, nil
}

func persistDocumentUpdateArtifacts(tx *repository.Repository, ownerID string, req DocumentCommitRequest, prior, row *model.CanvasProject, epoch *model.CanvasDocumentEpoch, opID string, beforeDoc, nextDoc Document, hasFieldSchema bool, now time.Time) (*model.CanvasDocumentEpoch, Receipt, []model.CanvasCommandEvent, error) {
	newEpoch := epoch == nil
	if newEpoch {
		epoch = &model.CanvasDocumentEpoch{CanvasID: row.ID, OwnerID: ownerID, Epoch: newID()}
	} else {
		copied := *epoch
		epoch = &copied
	}
	fullReset := newEpoch || req.ResetEpoch || (epoch.Deleted && nextDoc["_deleted"] != true)
	if !newEpoch && fullReset {
		// Ensure an initial/seed baseline exists on old epoch if migrating mid-stream, then rotate epoch.
		epoch.Epoch = newID()
	}
	row.Revision = prior.Revision + 1
	epoch.EventSeq++
	epoch.Deleted = nextDoc["_deleted"] == true
	epoch.UpdatedAt = now
	if err := tx.SaveCommandEpoch(epoch); err != nil {
		return nil, Receipt{}, nil, err
	}
	plan := buildDocumentCommitPlan(beforeDoc, nextDoc, fullReset)
	var savedEntities []model.CanvasEntity
	var err error
	if hasFieldSchema {
		if newEpoch {
			// Ensure pre-change baseline doesn't overwrite recreate; persistFullDocumentFieldSource sets all fields.
			fullReset = true
		}
		savedEntities, err = persistFieldSourcePlan(tx, row, epoch, opID, plan, fullReset)
	} else {
		savedEntities, err = persistLegacyPlanVersions(tx, row, epoch, plan)
	}
	if err != nil {
		return nil, Receipt{}, nil, err
	}
	if err := tx.FenceChangedMediaOutputOwners(ownerID, row.ID, epoch.Epoch, maps(beforeDoc["nodes"]), maps(nextDoc["nodes"]), plan.Changes.RecreatedEntities); err != nil {
		return nil, Receipt{}, nil, err
	}
	historyRes := resourceIDs(beforeDoc)
	historyRes = append(historyRes, plan.ResourceIDs...)
	if err := tx.SaveCommandResources(ownerID, row.ID, epoch.Epoch, opID, plan.ResourceIDs, historyRes); err != nil {
		return nil, Receipt{}, nil, err
	}
	expected := make(map[string]int64, len(savedEntities))
	gens := make(map[string]int64, len(savedEntities))
	for _, e := range savedEntities {
		expected[e.EntityKey] = e.Version
		gens[e.EntityKey] = e.Generation
	}
	inverse := plan.Inverse
	receipt := Receipt{
		Protocol: ProtocolVersion, CanvasWatermark: NewCanvasWatermark(row.ID, epoch.Epoch, row.Revision, epoch.EventSeq),
		OperationID: opID, ClientID: req.ClientID, ActorID: req.Principal.ID,
		ActorKind: req.ActorKind,
		Changes:   plan.Changes, Inverse: &inverse,
		EntityVersions: expected, EntityGenerations: gens,
	}
	encoded, err := canonical(receipt)
	if err != nil {
		return nil, Receipt{}, nil, err
	}
	// row.Revision is still the post-write revision here; commitActionIntent
	// derives the pre-write CAS baseline from it before the restore below.
	actionJSON, err := commitActionIntent(req, beforeDoc, opID, row.Revision-1, receipt)
	if err != nil {
		return nil, Receipt{}, nil, err
	}
	wm := receipt.Watermark()
	event := model.CanvasCommandEvent{
		CanvasID: wm.CanvasID, Sequence: wm.EventSeq, OwnerID: ownerID,
		Epoch: wm.DocumentEpoch, OperationID: opID, EventJSON: encoded, ActionJSON: actionJSON, CreatedAt: now,
	}
	// Restore row.Revision before SaveCanvasCommandRow checks CAS against prior.Revision.
	row.Revision = prior.Revision
	return epoch, receipt, []model.CanvasCommandEvent{event}, nil
}
