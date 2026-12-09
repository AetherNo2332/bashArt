package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"

	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// createCloudAgentRunWithinStorageQuota 是"建 run"的存储配额边界。占位任务、报价预留与
// 执行记录必须在同一事务里提交，所以配额校验与写入共用同一个 storageMu 临界区。
func (s *Service) createCloudAgentRunWithinStorageQuota(run *model.CloudAgentExecution, task *model.Task, billingOrder *model.BillingOrder, policy platform.RuntimePolicySetting, skillRows ...[]model.AgentConversationSkill) error {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	usage, err := s.repo.UserStorageUsage(task.UserID)
	if err != nil {
		return err
	}
	incomingBytes := int64(len([]byte(task.Prompt)) + len([]byte(task.InputJSON)) + len([]byte(task.Error)))
	if err := taskmod.ValidateTaskQuota(usage, incomingBytes, policy.Resource); err != nil {
		return err
	}
	return s.repo.CreateCloudAgentHoldingTask(task, billingOrder, run, policy.Task.ActiveTaskLimit, skillRows...)
}

// structuredWriteQuota 是 Agent 画布命令与媒体版本写入的结构化数据额度；策略与用量都从
// 已加锁的事务里读取，不走根连接池。
func (s *Service) structuredWriteQuota(tx *repository.Repository, ownerID, kind string, countDelta, deltaBytes int64) error {
	reader := &Service{repo: tx, dataDir: s.dataDir}
	policy, err := reader.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	usage, err := tx.UserStructuredStorageUsage(ownerID)
	if err != nil {
		return err
	}
	if countDelta <= 0 {
		return taskmod.ValidateStructuredQuota(usage, kind, false, deltaBytes, policy.Resource)
	}
	count, bytes := usage.CanvasCount+countDelta, usage.CanvasBytes+deltaBytes
	if kind == "asset" {
		count, bytes = usage.AssetCount+countDelta, usage.AssetBytes+deltaBytes
	}
	return taskmod.ValidateStructuredReplacementQuota(usage, kind, int(count), bytes, policy.Resource)
}

// CanvasCommandValidation 汇总当前可用媒体模型的参考素材上限，供画布命令校验 Agent 写入的生成配置。
func (s *Service) CanvasCommandValidation(ctx context.Context, tx *repository.Repository, p identity.Principal) (commands.ValidationContext, error) {
	v := commands.ValidationContext{Principal: p, ModelInputLimits: map[string]map[string]int{}}
	// 只读取参考素材上限，不做授权；授权在任务准入和账单预留中按用户分组完成。
	access, err := s.ModelSystemAccess()
	if err != nil {
		return v, err
	}
	catalog, err := agentModelCatalog(s, access)
	if err != nil {
		return v, err
	}
	for _, channel := range catalog.Channels {
		for _, m := range channel.Models {
			mode := analytics.NormalizeCapability(m.Capability)
			if !m.Available || (mode != "image" && mode != "video") {
				continue
			}
			raw, err := json.Marshal(m.CapabilityConfig)
			if err != nil {
				return v, err
			}
			var profile generation.ModelCapabilityConfig
			if err = json.Unmarshal(raw, &profile); err != nil {
				return v, err
			}
			limits := map[string]int{}
			if mode == "image" && profile.Image != nil {
				limits["image"] = profile.Image.References.MaxImages
			}
			if mode == "video" && profile.Video != nil {
				limits["image"], limits["video"], limits["audio"] = profile.Video.References.MaxImages, profile.Video.References.MaxVideos, profile.Video.References.MaxAudios
			}
			if v.ModelInputLimits[mode] == nil {
				v.ModelInputLimits[mode] = map[string]int{"image": 0, "video": 0, "audio": 0}
			}
			for kind, count := range limits {
				if count > v.ModelInputLimits[mode][kind] {
					v.ModelInputLimits[mode][kind] = count
				}
			}
		}
	}
	return v, nil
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
		return kernel.BadAuthRequest("画布数据格式无效")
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

func saveCloudAgentDocument(repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any, policy platform.RuntimePolicySetting) error {
	beforeDoc, _, err := repo.CanvasDocumentForProject(canvas)
	if err == nil {
		err = storyboardAdapter().ReconcileReferenceFieldsDoc(doc, beforeDoc)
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
		return kernel.BadAuthRequest("画布大小超限")
	}
	beforeRaw, _ := json.Marshal(beforeDoc)
	usage, err := repo.UserStorageUsage(canvas.UserID)
	if err == nil {
		err = taskmod.ValidateStructuredQuota(usage, "canvas", false, int64(len(raw)-len(beforeRaw)), policy.Resource)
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

// SaveLegacyCanvasDocument uses the same revision/history writer as creation.
func (s *Service) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	canvas, err := s.repo.CanvasProjectForUser(userID, id)
	if err != nil {
		return err
	}
	var current, desired map[string]any
	if err := json.Unmarshal(before, &current); err != nil {
		return err
	}
	if err := json.Unmarshal(after, &desired); err != nil {
		return err
	}
	return saveCreationCanvasDocumentWithHistory(s.repo, canvas, current, desired)
}

// Canvas accessors return only the authorities installed by cmd/server.
func (s *Service) Canvas() *canvas.Service {
	if s == nil {
		return nil
	}
	return s.canvas
}
func (s *Service) CanvasHost() canvas.Host {
	if s == nil {
		return nil
	}
	return s.canvasHost
}
func (s *Service) CanvasRealtimeHub() *canvas.RealtimeHub {
	if s == nil {
		return nil
	}
	return s.canvasRealtime
}
func (s *Service) CanvasCommandServices() (*commands.Service, *tasks.Service) {
	if s == nil {
		return nil, nil
	}
	return s.canvasCommands, s.canvasTasks
}
func (s *Service) CanvasCommandServicesStrict() (*commands.Service, *tasks.Service, error) {
	if s == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	if s.canvasCommandErr != nil {
		return nil, nil, s.canvasCommandErr
	}
	if s.repo == nil {
		return nil, nil, commands.ErrRepositoryRequired
	}
	if s.canvasCommands == nil || s.canvasTasks == nil || s.canvasResultSink == nil || s.canvasResultRouter == nil || s.canvas == nil {
		return nil, nil, canvasapp.ErrUnavailable
	}
	return s.canvasCommands, s.canvasTasks, nil
}
func (s *Service) CanvasTaskResultSink() (*canvasadapter.ResultSink, error) {
	if s == nil {
		return nil, canvasapp.ErrUnavailable
	}
	if s.canvasResultSinkErr != nil {
		return nil, s.canvasResultSinkErr
	}
	if s.canvasResultSink == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return s.canvasResultSink, nil
}
func (s *Service) GrantTaskTarget(ctx context.Context, p identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if s == nil || s.taskControl == nil {
		return identity.Grant{}, errTaskControlUnavailable
	}
	return s.taskControl.GrantForTarget(ctx, p, target)
}
