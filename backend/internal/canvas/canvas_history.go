package canvas

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const canvasHistoryLimit = snapshots.CanvasHistoryLimit
const canvasHistoryInterval = snapshots.CanvasHistoryInterval
const canvasHistoryReplayLimit = 1000

// 这些原因代表不可重建的审计前像，必须绕过自动快照的 5 分钟节流。
func canvasHistoryForceCapture(reason string) bool {
	return snapshots.ForceCapture(reason)
}

// SaveDocumentMapWithHistory reconciles reference fields on document maps and persists a snapshot + resource protection.
func SaveDocumentMapWithHistory(repo *repository.Repository, before *model.CanvasProject, beforeDoc map[string]any, after *model.CanvasProject, afterDoc map[string]any, reason string) error {
	if references.Enabled(afterDoc) {
		result, err := references.Reconcile(beforeDoc, afterDoc, capability.BuiltinRegistry(), uuid.NewString)
		if err != nil {
			return err
		}
		if reason == "before_restore" {
			result.Document["connections"] = []any{}
		}
		afterDoc = result.Document
	}
	snapshot, resourceIDs, err := snapshots.BuildSnapshot(before, beforeDoc, *after, afterDoc, reason, snapshots.SnapshotEventSeq(repo, after.UserID, after.ID))
	if err != nil {
		return err
	}
	encodedAfter, err := json.Marshal(afterDoc)
	if err != nil {
		return err
	}
	refs := map[string]struct{}{}
	if err := assets.CollectOwnedDocumentReferences(string(encodedAfter), refs); err != nil {
		return err
	}
	resourceIDs, err = retainReadyCanvasHistoryResources(repo, after.UserID, resourceIDs)
	if err != nil {
		return err
	}
	return repo.SaveCanvasWithSnapshot(after, snapshot, resourceIDs, assets.SortedIDs(refs), after.UpdatedAt.Add(-canvasHistoryInterval), canvasHistoryLimit, canvasHistoryForceCapture(reason))
}

// 历史快照保存的是修改前文档。旧文档引用的资源可能已被清理，不能在正常保存时
// 因这份历史前像阻断；仍被当前文档引用的资源由 CaptureCanvasSnapshot 严格校验。
func retainReadyCanvasHistoryResources(repo *repository.Repository, userID string, resourceIDs []string) ([]string, error) {
	return snapshots.RetainReadyResources(repo, userID, resourceIDs)
}

// Explicit repair keeps the damaged preimage for audit/undo, but only protects
// resources that still exist. The incoming document remains strictly validated.
func (s *Service) RepairUserCanvasProject(userID string, raw json.RawMessage) (UserDataSummary, error) {
	return s.upsertUserCanvasProjectWithHistory(userID, raw, "before_resource_repair")
}

func canvasRevisionConflict() error {
	return kernel.NewAppError(http.StatusConflict, "云端画布已有更新，未确认操作会保留并按原请求自动重放")
}

type CanvasHistoryList struct {
	Snapshots       []model.CanvasSnapshot `json:"snapshots"`
	CurrentRevision int64                  `json:"currentRevision"`
}

func (s *Service) scopedCanvasHistoryProject(userID string, canvasID string) (*model.CanvasProject, error) {
	project, err := s.repo.CanvasProjectMetadata(userID, strings.TrimSpace(canvasID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	return project, nil
}

func (s *Service) CanvasHistory(userID string, canvasID string) (CanvasHistoryList, error) {
	project, err := s.scopedCanvasHistoryProject(userID, canvasID)
	if err != nil {
		return CanvasHistoryList{}, err
	}
	items, err := s.repo.CanvasSnapshots(project.UserID, project.ID, canvasHistoryLimit)
	return CanvasHistoryList{Snapshots: items, CurrentRevision: project.Revision}, err
}

func (s *Service) CanvasHistorySnapshot(userID string, canvasID, snapshotID string) (*model.CanvasSnapshot, error) {
	project, err := s.scopedCanvasHistoryProject(userID, canvasID)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.CanvasSnapshot(project.UserID, project.ID, snapshotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NewAppError(http.StatusNotFound, "历史版本不存在或已过期，请刷新历史列表")
	}
	if err != nil {
		return nil, err
	}
	attachHistoryProjection(s.repo, project, item)
	return item, nil
}

// attachHistoryProjection assembles the explicit field-row baseline and replays
// action events after its anchor. Any failure leaves ProjectJSON empty so the
// caller degrades to the compatibility payload copy instead of returning 500.
func attachHistoryProjection(repo *repository.Repository, project *model.CanvasProject, item *model.CanvasSnapshot) {
	if item.BaselineJSON == "" {
		return
	}
	baseline, err := snapshots.DecodeCanvasSnapshotBaseline(item.BaselineJSON)
	if err != nil {
		slog.Warn("canvas history baseline decode failed; degrading to payload copy", "canvasID", project.ID, "snapshotID", item.ID, "error", err)
		return
	}
	rows, err := repo.CommandEvents(project.UserID, project.ID, baseline.EventSeq, canvasHistoryReplayLimit)
	if err != nil {
		slog.Warn("canvas history action log query failed; degrading to payload copy", "canvasID", project.ID, "snapshotID", item.ID, "error", err)
		return
	}
	events := make([]commands.ActionEvent, 0, len(rows))
	for _, row := range rows {
		// Pre-epoch baselines have no sequence anchor: keep only events created
		// strictly after the snapshot so the replay starts at the baseline point.
		if baseline.EventSeq == 0 && !row.CreatedAt.After(item.CreatedAt) {
			continue
		}
		events = append(events, commands.ActionEvent{
			CanvasID: row.CanvasID, Sequence: row.Sequence, OwnerID: row.OwnerID,
			Epoch: row.Epoch, OperationID: row.OperationID,
			EventJSON: row.EventJSON, ActionJSON: row.ActionJSON, CreatedAt: row.CreatedAt,
		})
	}
	raw, err := commands.ReplaySnapshotBaseline(baseline, events)
	if err != nil {
		slog.Warn("canvas history action replay failed; degrading to payload copy", "canvasID", project.ID, "snapshotID", item.ID, "error", err)
		return
	}
	item.ProjectJSON = string(raw)
}

func (s *Service) RestoreCanvasHistory(userID string, canvasID, snapshotID string, revision *int64) (UserDataSummary, error) {
	if revision == nil {
		return UserDataSummary{}, kernel.NewAppError(http.StatusPreconditionRequired, "请先刷新画布版本再恢复")
	}
	current, err := s.scopedCanvasHistoryProject(userID, canvasID)
	if err != nil {
		return UserDataSummary{}, err
	}
	if current.Revision != *revision {
		return UserDataSummary{}, canvasRevisionConflict()
	}
	item, err := s.CanvasHistorySnapshot(userID, canvasID, snapshotID)
	if err != nil {
		return UserDataSummary{}, err
	}
	// Prefer the assembled+replayed projection; legacy snapshots fall back to
	// the compatibility payload copy. CanvasHistorySnapshot already attached it.
	source := item.ProjectJSON
	if source == "" {
		source = item.PayloadJSON
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(source), &payload); err != nil {
		return UserDataSummary{}, err
	}
	// Restore document content while retaining its present ownership and business association.
	for key, value := range map[string]any{
		"id": current.ID, "revision": *revision, "createdAt": current.CreatedAt,
		"projectId": current.ProjectID,
	} {
		payload[key], _ = json.Marshal(value)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return UserDataSummary{}, err
	}
	return s.upsertUserCanvasProjectWithHistory(userID, raw, "before_restore")
}
