package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 回执只保存重放需要的摘要。每次 operations 都会写一条回执，写入整份画布会让表随编辑次数线性膨胀；
// 早期回执里残留的 document 字段在解码时被忽略，并随保留期过期清理。
type canvasMutationReceiptResult struct {
	Summary UserDataSummary `json:"summary"`
}

func decodeCanvasMutationReceipt(raw string, result *UserDataSummary) error {
	var stored canvasMutationReceiptResult
	if err := json.Unmarshal([]byte(raw), &stored); err == nil && stored.Summary.ID != "" {
		*result = stored.Summary
		return nil
	}
	return json.Unmarshal([]byte(raw), result)
}

// publicCanvasWriteReceipt 把一次写产生的内部 Receipt 投影为公共事件结构
// commands.CanvasEvent，与 GET /canvas-projects/:id/events 的读面同一 schema。
// occurredAt 取本次 commit 的 row.UpdatedAt（与事件行 CreatedAt 同源），不新造时钟；
// 幂等重放的零值 Receipt 返回 nil，不伪造事件或时间戳。
func publicCanvasWriteReceipt(r commands.Receipt, occurredAt time.Time) *commands.CanvasEvent {
	if r.OperationID == "" {
		return nil
	}
	return &commands.CanvasEvent{
		EventSeq:      r.EventSeq,
		DocumentEpoch: r.DocumentEpoch,
		Revision:      r.Revision,
		OperationID:   r.OperationID,
		ActorKind:     r.ActorKind,
		Changes:       r.Changes,
		OccurredAt:    occurredAt,
	}
}

func validateCanvasOperationsRequest(req CanvasOperationsRequest) error {
	if req.MutationID == "" || len(req.MutationID) > 160 || len(req.Operations) == 0 || len(req.Operations) > 500 {
		return kernel.BadAuthRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if req.BaseRevision != nil && (*req.BaseRevision < 0 || *req.BaseRevision >= 9007199254740991) {
		return kernel.BadAuthRequest("画布基线版本无效")
	}
	if len(req.EditProofs) > 500 {
		return kernel.BadAuthRequest("画布编辑凭据数量超出限制")
	}
	if err := validateCanvasClientCapabilities(req.ClientCapabilities); err != nil {
		return err
	}
	seenProofs := make(map[string]bool, len(req.EditProofs))
	for _, proof := range req.EditProofs {
		if proof.NodeID == "" || len(proof.NodeID) > 160 || proof.SessionID == "" || len(proof.SessionID) > 160 || proof.Token == "" || len(proof.Token) > 80 || seenProofs[proof.NodeID] {
			return kernel.BadAuthRequest("画布编辑凭据无效或重复")
		}
		seenProofs[proof.NodeID] = true
	}
	return nil
}

// ApplyUserCanvasOperations applies only the objects changed by the caller to the
// latest server document. The request is idempotent by mutation ID and commits
// the canvas row plus its receipt in one database transaction.
func (s *Service) ApplyUserCanvasOperations(userID, canvasID string, req CanvasOperationsRequest) (UserDataSummary, error) {
	if canvasID == "" || len(canvasID) > 80 {
		return UserDataSummary{}, kernel.BadAuthRequest("画布操作请求 ID、操作内容或批次大小无效")
	}
	if err := validateCanvasOperationsRequest(req); err != nil {
		return UserDataSummary{}, err
	}
	quota, err := s.host.CanvasQuotaCheck(userID)
	if err != nil {
		return UserDataSummary{}, err
	}
	digest := CanvasOperationsDigest(req)
	var result UserDataSummary
	var committed commands.DocumentCommitResult
	err = s.host.WithStorageLock(func() error {
		var err error
		committed, err = s.commandService().CommitDocument(context.Background(), s.browserOperationsCommitRequest(userID, canvasID, req, digest, quota, &result))
		return err
	})
	if err == nil {
		var occurredAt time.Time
		if committed.Row != nil {
			occurredAt = committed.Row.UpdatedAt
		}
		result.Receipt = publicCanvasWriteReceipt(committed.Receipt, occurredAt)
		return result, nil
	}
	switch {
	case errors.Is(err, ErrCanvasObjectMissing):
		return UserDataSummary{}, canvasMutationError("canvas_object_missing", err.Error())
	case errors.Is(err, ErrCanvasOperationConflict):
		return UserDataSummary{}, canvasMutationError("canvas_field_conflict", err.Error())
	case errors.Is(err, repository.ErrCanvasRevisionConflict):
		retry := canvasMutationError("canvas_concurrent_write", "画布正在更新，将自动重放原请求")
		retry.Retryable = true
		return UserDataSummary{}, retry
	case errors.Is(err, repository.ErrCanvasEditLease):
		return UserDataSummary{}, canvasMutationError("canvas_edit_lease_conflict", err.Error())
	default:
		return UserDataSummary{}, err
	}
}

func (s *Service) browserOperationsCommitRequest(userID, canvasID string, req CanvasOperationsRequest, digest string, quota func(*repository.Repository, bool, int64) error, result *UserDataSummary) commands.DocumentCommitRequest {
	candidate := &model.CanvasMutationReceipt{ID: kernel.NewID(), UserID: userID, CanvasID: canvasID, MutationID: req.MutationID, PayloadDigest: digest}
	return commands.DocumentCommitRequest{
		// 统一身份口径：主体只能由 authz 铸造，或由 task.ExecutionLease 派生；
		// 消费端不得从 userID/binding/metadata/请求体/cookie/持久化记录临时构造 Principal，
		// 缺失权威必须 fail closed。本直调点仍属 ID-08 迁移债务，退出阶段 R6
		// （见 docs/design/task-control-plane-construction.md §13.9.7 与 ADAPTER-01）。
		Principal:       identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read", "canvas.write"}},
		CanvasID:        canvasID,
		OperationID:     req.MutationID,
		ClientID:        "browser",
		Surface:         repository.CanvasChangeSurfaceFrontend,
		Actor:           repository.CanvasChangeActorBrowser,
		LeaseHolder:     repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		AllowCreate:     true,
		PreserveHistory: true,
		HistoryReason:   "automatic",
		EditProofs:      req.EditProofs,
		QuotaCheck:      quota,
		BeforeMutate: func(tx *repository.Repository) (bool, error) {
			if err := tx.LockCanvasMutation(userID, canvasID); err != nil {
				return false, err
			}
			created, err := tx.TryCreateCanvasMutationReceipt(candidate)
			if err != nil {
				return false, err
			}
			if created {
				return false, nil
			}
			receipt, err := tx.CanvasMutationReceiptForUser(userID, canvasID, req.MutationID)
			if err != nil {
				return false, err
			}
			if receipt.PayloadDigest != digest {
				return false, canvasMutationError("canvas_mutation_id_reused", "同一画布请求 ID 对应的操作内容不一致")
			}
			return true, decodeCanvasMutationReceipt(receipt.ResultJSON, result)
		},
		Mutate: func(tx *repository.Repository, existing *model.CanvasProject, beforeDoc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			raw, err := prepareCanvasOperationDocument(tx, userID, canvasID, existing, beforeDoc, req, now)
			if err != nil {
				return commands.DocumentCommitMutation{}, err
			}
			project, err := canvasProjectFromJSON(userID, raw)
			if err != nil {
				return commands.DocumentCommitMutation{}, err
			}
			if project.ID != canvasID {
				return commands.DocumentCommitMutation{}, kernel.BadAuthRequest("画布 ID 与请求路径不一致")
			}
			var nextDoc commands.Document
			if err := json.Unmarshal(raw, &nextDoc); err != nil {
				return commands.DocumentCommitMutation{}, err
			}
			title, projectID := project.Title, project.ProjectID
			nodesBefore := len(docObjectList(beforeDoc["nodes"]))
			nodesAfter := len(docObjectList(nextDoc["nodes"]))
			return commands.DocumentCommitMutation{
				Document:  nextDoc,
				Title:     &title,
				ProjectID: &projectID,
				AfterWrite: func(tx *repository.Repository, row *model.CanvasProject, _ commands.Document, _ commands.Document, _ commands.Receipt) error {
					*result = UserDataSummary{
						ID: row.ID, Title: row.Title, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Revision: row.Revision,
						SaveAudit: &CanvasSaveAudit{NodesBefore: nodesBefore, NodesAfter: nodesAfter},
					}
					encoded, err := json.Marshal(canvasMutationReceiptResult{Summary: *result})
					if err != nil {
						return err
					}
					candidate.ResultJSON, candidate.Revision = string(encoded), row.Revision
					return tx.FinalizeCanvasMutationReceipt(candidate)
				},
			}, nil
		},
	}
}

func docObjectList(raw any) []any {
	list, _ := fieldsource.ObjectSlice(raw)
	return list
}

func prepareCanvasOperationDocument(tx *repository.Repository, userID, canvasID string, existing *model.CanvasProject, beforeDoc map[string]any, req CanvasOperationsRequest, now time.Time) ([]byte, error) {
	payload, operations, err := canvasOperationsPayload(canvasID, existing, beforeDoc, req)
	if err != nil {
		return nil, err
	}
	// Existing field-reference documents must never interpret connection operations.
	// A create request is different: it may carry legacy nodes and connections that
	// adoptDeclarativeReferences normalizes before the document format is validated.
	if existing != nil {
		if err := validateCanvasDocumentOperationFormat(payload, operations, req); err != nil {
			return nil, err
		}
	}
	explicitReferenceFormat := existing == nil && canvasDocumentUsesFieldReferences(payload)
	legacyConnectionWrites := hasCanvasConnectionOperations(operations)
	if err := applyCanvasOperations(payload, operations); err != nil {
		if errors.Is(err, ErrCanvasObjectMissing) || errors.Is(err, ErrCanvasOperationConflict) {
			return nil, err
		}
		var appError *kernel.AppError
		if errors.As(err, &appError) {
			return nil, err
		}
		return nil, kernel.BadAuthRequest(err.Error())
	}
	adoptedReferenceFormat := false
	if existing == nil {
		if canvasClientSupportsReferenceFields(req) {
			// ApplyUserCanvasOperations 每批最多 500 个操作；满批说明客户端拆分了创建。
			adopted, err := adoptDeclarativeReferences(payload, len(req.Operations) >= 500)
			if err != nil {
				return nil, err
			}
			adoptedReferenceFormat = adopted
		}
	}
	if err := finishCanvasReferenceCreate(payload, explicitReferenceFormat, legacyConnectionWrites, adoptedReferenceFormat); err != nil {
		return nil, err
	}
	if err := validateCanvasDocumentOperationFormat(payload, nil, req); err != nil {
		return nil, err
	}
	delete(payload, "revision")
	delete(payload, "remoteContentHash")
	payload["id"] = jsonRawValue(canvasID)
	payload["updatedAt"] = jsonRawValue(now)
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		beforeRaw, mergeErr := snapshots.MergeRowMetadata(*existing, beforeDoc)
		if mergeErr != nil {
			return nil, mergeErr
		}
		raw, err = New(tx, nil).repairPurgedCanvasMediaReferences(userID, beforeRaw, raw)
		if err != nil {
			return nil, err
		}
	}
	if err := New(tx, nil).ValidateCanvasMediaAssets(userID, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func finishCanvasReferenceCreate(payload map[string]json.RawMessage, explicit, legacyWrites, adopted bool) error {
	if !explicit {
		return nil
	}
	if !legacyWrites {
		payload["connections"] = json.RawMessage(`[]`)
		return nil
	}
	if !adopted {
		return canvasMutationError("canvas_document_format_conflict", "旧引用无法规范化为字段引用格式，画布未保存")
	}
	return nil
}

func canvasMutationError(reason kernel.ErrorReason, message string) *kernel.AppError {
	err := kernel.NewAppError(http.StatusConflict, message)
	err.Reason = reason
	return err
}
