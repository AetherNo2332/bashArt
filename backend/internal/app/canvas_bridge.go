package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

type (
	CanvasShareRequest                 = canvas.CanvasShareRequest
	CanvasShareStatus                  = canvas.CanvasShareStatus
	PublicCanvasShare                  = canvas.PublicCanvasShare
	AssetsSyncRequest                  = canvas.AssetsSyncRequest
	CanvasHistoryList                  = canvas.CanvasHistoryList
	UserDataSummary                    = canvas.UserDataSummary
	UserDataSnapshot                   = canvas.UserDataSnapshot
	CanvasLibrarySummary               = canvas.CanvasLibrarySummary
	CanvasLibraryPage                  = canvas.CanvasLibraryPage
	CanvasOperationsRequest            = canvas.CanvasOperationsRequest
	CanvasReferenceMigrationPreview    = canvas.CanvasReferenceMigrationPreview
	CanvasReferenceMigrationRequest    = canvas.CanvasReferenceMigrationRequest
	CanvasShotMigrationPreview         = canvas.CanvasShotMigrationPreview
	CanvasShotMigrationRequest         = canvas.CanvasShotMigrationRequest
	CanvasShotMigrationResult          = canvas.CanvasShotMigrationResult
	CanvasShotMigrationRollbackRequest = canvas.CanvasShotMigrationRollbackRequest
	CanvasShotMigrationRollbackResult  = canvas.CanvasShotMigrationRollbackResult
	CanvasOperation                    = canvas.CanvasOperation
	CanvasEditLeaseRequest             = canvas.CanvasEditLeaseRequest
	CanvasSyncStatus                   = canvas.CanvasSyncStatus
)

type canvasHost struct {
	svc *Service
}

func (h canvasHost) EncryptSecret(value string) (string, error) {
	if h.svc == nil {
		return value, nil
	}
	return h.svc.encryptSettingSecret(value)
}

func (h canvasHost) DecryptSecret(value string) (string, error) {
	if h.svc == nil {
		return value, nil
	}
	return h.svc.decryptSettingSecret(value)
}

func (h canvasHost) OpenResourceRange(userID string, resource *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.openResourceRange(userID, resource, rangeHeader)
}

func (h canvasHost) PrepareResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.prepareResourceDelivery(userID, resource, options, rangeHeader)
}

func (h canvasHost) WithStorageLock(fn func() error) error {
	if h.svc == nil {
		if fn == nil {
			return nil
		}
		return fn()
	}
	h.svc.storageMu.Lock()
	defer h.svc.storageMu.Unlock()
	return fn()
}

func (h canvasHost) CanvasQuotaCheck(userID string) (func(*repository.Repository, bool, int64) error, error) {
	if h.svc == nil {
		return func(*repository.Repository, bool, int64) error { return nil }, nil
	}
	policy, err := h.svc.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	return func(repo *repository.Repository, creating bool, deltaBytes int64) error {
		usage, err := repo.UserStructuredStorageUsage(userID)
		if err != nil {
			return err
		}
		return validateStructuredStorageQuotaWithPolicy(usage, "canvas", creating, deltaBytes, policy.Resource)
	}, nil
}

func (h canvasHost) StructuredQuota(userID, kind string, creating bool, deltaBytes int64) error {
	if h.svc == nil {
		return nil
	}
	policy, err := h.svc.RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.svc.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return validateStructuredStorageQuotaWithPolicy(usage, kind, creating, deltaBytes, policy.Resource)
}

func (h canvasHost) StructuredReplacementQuota(userID, kind string, count int, bytes int64) error {
	if h.svc == nil {
		return nil
	}
	policy, err := h.svc.RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := h.svc.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return validateStructuredReplacementQuotaWithPolicy(usage, kind, count, bytes, policy.Resource)
}

func (h canvasHost) DeleteUserAssetWithResources(userID, assetID string, purge bool) error {
	if h.svc == nil {
		return nil
	}
	return h.svc.deleteUserAssetWithResources(userID, assetID, purge)
}

func (h canvasHost) PurgeUserAssetsWithResources(userID string, assetIDs []string) error {
	return h.svc.deleteUserAssetsWithResources(userID, assetIDs, true)
}

func (h canvasHost) RecordActivity(userID, event string, count int) {
	if h.svc == nil {
		return
	}
	h.svc.recordActivity(userID, event, count)
}

func (h canvasHost) CanvasCommands() *commands.Service {
	if h.svc == nil {
		return nil
	}
	cmds, _ := h.svc.CanvasCommandServices()
	return cmds
}

func (s *Service) canvasDomain() *canvas.Service {
	if s == nil {
		return canvas.New(nil, nil)
	}
	if s.canvas != nil {
		return s.canvas
	}
	return canvas.New(s.repo, canvasHost{svc: s})
}

func (s *Service) CanvasShareStatus(userID string, projectID string) (CanvasShareStatus, error) {
	return s.canvasDomain().CanvasShareStatus(userID, projectID)
}

func (s *Service) CreateCanvasShare(userID string, projectID string, req CanvasShareRequest) (CanvasShareStatus, error) {
	return s.canvasDomain().CreateCanvasShare(userID, projectID, req)
}

func (s *Service) DeleteCanvasShare(userID string, projectID string) error {
	return s.canvasDomain().DeleteCanvasShare(userID, projectID)
}

func (s *Service) PublicCanvasShare(token string) (PublicCanvasShare, error) {
	return s.canvasDomain().PublicCanvasShare(token)
}

func (s *Service) OpenSharedCanvasResource(token string, resourceID string) (*model.Resource, io.ReadCloser, error) {
	return s.canvasDomain().OpenSharedCanvasResource(token, resourceID)
}

func (s *Service) OpenSharedCanvasResourceRange(token string, resourceID string, rangeHeader string) (*ResourceStream, error) {
	return s.canvasDomain().OpenSharedCanvasResourceRange(token, resourceID, rangeHeader)
}

func (s *Service) PrepareSharedCanvasResourceDelivery(token string, resourceID string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	return s.canvasDomain().PrepareSharedCanvasResourceDelivery(token, resourceID, options, rangeHeader)
}

func (s *Service) validateCanvasMediaAssets(userID string, raw json.RawMessage) error {
	return s.canvasDomain().ValidateCanvasMediaAssets(userID, raw)
}

func (s *Service) validateAssetCanvasReferences(userID string, asset model.Asset) error {
	return s.canvasDomain().ValidateAssetCanvasReferences(userID, asset)
}

func (s *Service) validateAssetReplacementCanvasReferences(userID string, replacement []model.Asset) error {
	return s.canvasDomain().ValidateAssetReplacementCanvasReferences(userID, replacement)
}

func (s *Service) UserDataSnapshot(userID string) (UserDataSnapshot, error) {
	return s.canvasDomain().UserDataSnapshot(userID)
}

func (s *Service) UserAssetSummaries(userID string) ([]UserDataSummary, error) {
	return s.canvasDomain().UserAssetSummaries(userID)
}

func (s *Service) UserAsset(userID string, id string) (json.RawMessage, error) {
	return s.canvasDomain().UserAsset(userID, id)
}

func (s *Service) UpsertUserAsset(userID string, raw json.RawMessage) (UserDataSummary, error) {
	return s.canvasDomain().UpsertUserAsset(userID, raw)
}

func (s *Service) DeleteUserAsset(userID string, id string) error {
	return s.canvasDomain().DeleteUserAsset(userID, id)
}

func (s *Service) PurgeUserAsset(userID string, id string) error {
	return s.canvasDomain().PurgeUserAsset(userID, id)
}

func (s *Service) PurgeUserAssets(userID string, ids []string) error {
	return s.canvasDomain().PurgeUserAssets(userID, ids)
}

func (s *Service) UserAssets(userID string) ([]json.RawMessage, error) {
	return s.canvasDomain().UserAssets(userID)
}

func (s *Service) ReplaceUserAssets(userID string, req AssetsSyncRequest) ([]json.RawMessage, error) {
	return s.canvasDomain().ReplaceUserAssets(userID, req)
}

func (s *Service) UserCanvasProjects(userID string) ([]json.RawMessage, error) {
	return s.canvasDomain().UserCanvasProjects(userID)
}

func (s *Service) UserCanvasProjectSummaries(userID string) ([]UserDataSummary, error) {
	return s.canvasDomain().UserCanvasProjectSummaries(userID)
}

func (s *Service) UserCanvasProjectMetadata(userID string, id string) (*model.CanvasProject, error) {
	return s.canvasDomain().UserCanvasProjectMetadata(userID, id)
}

func (s *Service) UserCanvasSyncStatus(userID, id string) (CanvasSyncStatus, error) {
	return s.canvasDomain().UserCanvasSyncStatus(userID, id)
}

func (s *Service) ChangeUserCanvasEditLease(userID, id string, req CanvasEditLeaseRequest) (map[string]any, error) {
	return s.canvasDomain().ChangeUserCanvasEditLease(userID, id, req)
}

func (s *Service) UserCanvasProject(userID string, id string) (json.RawMessage, error) {
	return s.canvasDomain().UserCanvasProject(userID, id)
}

func (s *Service) UpsertUserCanvasProject(userID string, raw json.RawMessage) (UserDataSummary, error) {
	return s.canvasDomain().UpsertUserCanvasProject(userID, raw)
}

func (s *Service) ApplyUserCanvasOperations(userID, canvasID string, req CanvasOperationsRequest) (UserDataSummary, error) {
	return s.canvasDomain().ApplyUserCanvasOperations(userID, canvasID, req)
}

func (s *Service) PreviewCanvasReferenceMigration(userID, canvasID string) (CanvasReferenceMigrationPreview, error) {
	return s.canvasDomain().PreviewCanvasReferenceMigration(userID, canvasID)
}

func (s *Service) MigrateCanvasReferences(userID, canvasID string, req CanvasReferenceMigrationRequest) (UserDataSummary, error) {
	return s.canvasDomain().MigrateCanvasReferences(userID, canvasID, req)
}

func (s *Service) PreviewCanvasShotMigration(userID, canvasID string) (CanvasShotMigrationPreview, error) {
	return s.canvasDomain().PreviewCanvasShotMigration(userID, canvasID)
}

func (s *Service) MigrateCanvasShots(userID, canvasID string, req CanvasShotMigrationRequest) (CanvasShotMigrationResult, error) {
	return s.canvasDomain().MigrateCanvasShots(userID, canvasID, req)
}

func (s *Service) RollbackCanvasShots(userID, canvasID string, req CanvasShotMigrationRollbackRequest) (CanvasShotMigrationRollbackResult, error) {
	return s.canvasDomain().RollbackCanvasShots(userID, canvasID, req)
}

func (s *Service) RepairUserCanvasProject(userID string, raw json.RawMessage) (UserDataSummary, error) {
	return s.canvasDomain().RepairUserCanvasProject(userID, raw)
}

func (s *Service) DeleteUserCanvasProject(userID string, id string) error {
	return s.canvasDomain().DeleteUserCanvasProject(userID, id)
}

func (s *Service) CanvasHistory(userID, canvasID string) (CanvasHistoryList, error) {
	return s.canvasDomain().CanvasHistory(userID, canvasID)
}

func (s *Service) CanvasHistorySnapshot(userID, canvasID, snapshotID string) (*model.CanvasSnapshot, error) {
	return s.canvasDomain().CanvasHistorySnapshot(userID, canvasID, snapshotID)
}

func (s *Service) RestoreCanvasHistory(userID, canvasID, snapshotID string, revision *int64) (UserDataSummary, error) {
	return s.canvasDomain().RestoreCanvasHistory(userID, canvasID, snapshotID, revision)
}

// newStrictCanvasCommands builds the production canvas command service around an
// explicit repository. Callers inside a transaction must pass that transaction's
// repository so authorization, validation, and the write share one connection.
// Construction errors fail closed; there is no empty-options fallback.
func newStrictCanvasCommands(repo *repository.Repository, validation func(context.Context, *repository.Repository, identity.Principal) (commands.ValidationContext, error)) (*commands.Service, error) {
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(repo, commands.ServiceOptions{
		Validation: validation,
		Authorize:  canvasadapter.CommandAuthorizer(authorizer),
	})
}

// saveCreationCanvasDocumentWithHistory 是创作提交和剩余旧路径的整份写回落库入口，
// 统一经过 commands.Service.CommitDocument 写入 S1 字段行并记录历史快照与变更事件。
func saveCreationCanvasDocumentWithHistory(repo *repository.Repository, project *model.CanvasProject, current, desired map[string]any) error {
	if desired == nil {
		return BadAuthRequest("画布数据格式无效")
	}
	// 主体只能由 authz 铸造；这里复用 app 的单一 TaskPrincipal 入口，账号缺失
	// 或不可用时 fail closed，不再从 userID 自造 owner 主体。
	principal, err := (&Service{repo: repo}).TaskPrincipal(project.UserID)
	if err != nil {
		return err
	}
	cmds, err := newStrictCanvasCommands(repo, nil)
	if err != nil {
		return err
	}
	expectedRev := project.Revision
	res, err := cmds.CommitDocument(context.Background(), commands.DocumentCommitRequest{
		Principal:        principal,
		CanvasID:         project.ID,
		ClientID:         "program:bridge",
		Surface:          repository.CanvasChangeSurfaceAgent,
		Actor:            repository.CanvasChangeActorAgent,
		ActorKind:        commands.ActorKindAgent,
		LeaseHolder:      repository.LeaseHolder{Kind: repository.LeaseHolderAgent},
		ExpectedRevision: &expectedRev,
		PreserveHistory:  true,
		HistoryReason:    "automatic",
		Mutate: func(_ *repository.Repository, existing *model.CanvasProject, beforeDoc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			if current != nil && !reflect.DeepEqual(withoutCanvasBookkeeping(map[string]any(beforeDoc)), withoutCanvasBookkeeping(current)) {
				return commands.DocumentCommitMutation{}, repository.ErrCreationConflict
			}
			// 只刷新簿记字段（updatedAt 等）不算编辑，不产生新 revision。
			if reflect.DeepEqual(withoutCanvasBookkeeping(desired), withoutCanvasBookkeeping(map[string]any(beforeDoc))) {
				return commands.DocumentCommitMutation{NoOp: true}, nil
			}
			next := commands.Document{}
			for k, v := range desired {
				next[k] = v
			}
			delete(next, "revision")
			delete(next, "remoteContentHash")
			next["id"], next["updatedAt"] = existing.ID, now.Format(time.RFC3339Nano)
			mut := commands.DocumentCommitMutation{Document: next, PreserveTitle: true}
			if title, ok := next["title"].(string); ok {
				trimmed := strings.TrimSpace(title)
				mut.Title = &trimmed
				mut.PreserveTitle = false
			}
			if projectID, ok := next["projectId"].(string); ok {
				trimmed := strings.TrimSpace(projectID)
				mut.ProjectID = &trimmed
			}
			return mut, nil
		},
	})
	if errors.Is(err, repository.ErrCanvasRevisionConflict) {
		return repository.ErrCreationConflict
	}
	if err != nil {
		return err
	}
	if res.NoOp || res.Row == nil {
		return nil
	}
	project.Title, project.ProjectID = res.Row.Title, res.Row.ProjectID
	project.Revision, project.UpdatedAt = res.Row.Revision, res.Row.UpdatedAt
	return nil
}

func canvasDocumentMapWithJSON(repo *repository.Repository, userID, canvasID string) (*model.CanvasProject, map[string]any, string, error) {
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, nil, "", err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, "", err
	}
	return canvas, doc, string(raw), nil
}

func saveCloudAgentDocument(repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any, policy RuntimePolicySetting) error {
	beforeDoc, _, err := repo.CanvasDocumentForProject(canvas)
	if err == nil {
		err = reconcileCloudAgentReferenceFieldsDoc(doc, beforeDoc)
	}
	if err == nil {
		err = validateCloudAgentOwnedReferences(repo, canvas.UserID, doc)
	}
	if err != nil {
		return err
	}
	doc["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if len(raw) > 8<<20 {
		return BadAuthRequest("画布大小超限")
	}
	beforeRaw, _ := json.Marshal(beforeDoc)
	usage, err := repo.UserStorageUsage(canvas.UserID)
	if err == nil {
		err = validateStructuredStorageQuotaWithPolicy(usage, "canvas", false, int64(len(raw)-len(beforeRaw)), policy.Resource)
	}
	if err != nil {
		return err
	}
	return saveCreationCanvasDocumentWithHistory(repo, canvas, beforeDoc, doc)
}

func withoutCanvasBookkeeping(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for key, value := range doc {
		if key != "updatedAt" && key != "revision" && key != "remoteContentHash" {
			out[key] = value
		}
	}
	return out
}

func (s *Service) UserAssetsByIDs(userID string, ids []string) ([]json.RawMessage, error) {
	return s.canvasDomain().UserAssetsByIDs(userID, ids)
}

func (s *Service) UserCanvasProjectsPage(userID string, page int, pageSize int, projectID string, search string, sort string) (CanvasLibraryPage, error) {
	return s.canvasDomain().UserCanvasProjectsPage(userID, page, pageSize, projectID, search, sort)
}

func clientAssetPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetPayload(asset)
}

func clientAssetListPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetListPayload(asset)
}

func validateSyncedPayload(raw json.RawMessage, label string) error {
	return canvas.ValidateSyncedPayload(raw, label)
}

func containsInlineMediaDataURL(value interface{}) bool {
	return canvas.ContainsInlineMediaDataURL(value)
}

func assetFromJSON(userID string, raw json.RawMessage) (model.Asset, error) {
	return canvas.AssetFromJSON(userID, raw)
}
