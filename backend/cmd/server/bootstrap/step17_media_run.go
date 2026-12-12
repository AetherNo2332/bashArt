package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The root supplies checkpoint callbacks; all other capabilities bind to the
// exact MutateCloudAgent transaction, retaining its notifier and quota hooks.
type step17MediaRunHooks struct {
	Snapshot func(*model.CloudAgentExecution) (mediaflow.Run, error)
	Bind     func(*repository.Repository, *model.CloudAgentExecution) (mediaflow.Transaction, error)
}
type step17MediaRunStore struct {
	repo    *repository.Repository
	storage sync.Locker
	hooks   step17MediaRunHooks
}

func newStep17MediaRunStore(repo *repository.Repository, storage sync.Locker, hooks step17MediaRunHooks) (*step17MediaRunStore, error) {
	if repo == nil || step17MediaNil(storage) || hooks.Snapshot == nil || hooks.Bind == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return &step17MediaRunStore{repo: repo, storage: storage, hooks: hooks}, nil
}
func (s *step17MediaRunStore) ReadRun(userID, runID string) (mediaflow.Run, error) {
	if s == nil || s.repo == nil {
		return mediaflow.Run{}, mediaflow.ErrUnavailable
	}
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return mediaflow.Run{}, step17MediaError(s.repo, err)
	}
	return s.hooks.Snapshot(run)
}
func (s *step17MediaRunStore) MutateRun(id mediaflow.Identity, mutate func(mediaflow.Transaction) error) error {
	if s == nil || s.repo == nil || mutate == nil {
		return mediaflow.ErrUnavailable
	}
	s.storage.Lock()
	defer s.storage.Unlock()
	err := s.repo.MutateCloudAgent(id.UserID, id.RunID, id.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		bound, err := s.hooks.Bind(tx, current)
		if err != nil {
			return err
		}
		if step17MediaNil(bound) {
			return mediaflow.ErrUnavailable
		}
		return mutate(bound)
	})
	if errors.Is(err, repository.ErrCreationConflict) {
		return step17Classify(mediaflow.ErrConflict, err)
	}
	return err
}

func (s *step17MediaRunStore) PendingRuns(limit int) ([]mediaflow.Identity, error) {
	if s == nil || s.repo == nil {
		return nil, mediaflow.ErrUnavailable
	}
	rows, err := s.repo.CloudAgentRunsWithPendingGenerations(limit)
	if err != nil {
		return nil, err
	}
	result := make([]mediaflow.Identity, 0, len(rows))
	for _, row := range rows {
		result = append(result, mediaflow.Identity{UserID: row.UserID, RunID: row.ID, Revision: row.Revision})
	}
	return result, nil
}

// Keep cancellation/lifetime registration with the same process-owned registry.
type step17MediaRunner struct {
	start func(string, string, func(context.Context) error) error
}

func (r *step17MediaRunner) Start(userID, runID string, run func(context.Context) error) error {
	if r == nil || r.start == nil || run == nil {
		return mediaflow.ErrUnavailable
	}
	return r.start(userID, runID, run)
}

var _ mediaflow.RunStore = (*step17MediaRunStore)(nil)

const (
	cloudAgentModelQueryMaxLimit   = 50
	cloudAgentModelQueryMaxDetails = 10
)

func cloudAgentModelListDescription() string {
	return cloudAgentToolText("model_list")
}

func cloudAgentModelListSchema() map[string]any {
	str := cloudAgentToolStringSchema
	return map[string]any{
		"mode":               map[string]any{"type": "string", "enum": canvasruntime.GenerationModeNames()},
		"referenceNodeIds":   map[string]any{"type": "array", "maxItems": 16, "items": str(cloudAgentToolText("parameter_045"))},
		"storyboardNodeId":   str("分镜表节点 ID；与 storyboardRowId 或 storyboardRowIds 同时传入，输入与时长从行读取"),
		"storyboardRowId":    str("单个分镜行 ID"),
		"storyboardRowIds":   map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1}},
		"size":               str("画幅或比例，与 generate_media 同名；视频必填，图片可选"),
		"quality":            str("生成质量档位；视频表示输出分辨率"),
		"imageResolution":    str("图片分辨率档位，与模型目录一致"),
		"imageParameters":    str("自定义图片参数 JSON 字符串，与 generate_media 相同口径"),
		"durationSeconds":    map[string]any{"type": "integer", "minimum": 0, "maximum": 60},
		"videoGenerateAudio": map[string]any{"type": "boolean"},
		"view":               map[string]any{"type": "string", "enum": []string{"candidates", "excluded", "details"}, "description": "默认 candidates"},
		"offset":             map[string]any{"type": "integer", "minimum": 0},
		"limit":              map[string]any{"type": "integer", "minimum": 1, "maximum": cloudAgentModelQueryMaxLimit},
		"detailSelectionIds": map[string]any{"type": "array", "minItems": 1, "maxItems": cloudAgentModelQueryMaxDetails, "uniqueItems": true, "items": str("model_list 返回的 selectionId")},
	}
}

type pinnedLogicalRoute = logicalmodel.PinnedRoute

// 批量生成：一次审批覆盖一组占位节点的收费生成。批准后由服务端执行器按并发提交、
// 逐条回写画布，阶段结束（试跑完成或全部结束）再把结果交回 Agent。
// 每次实际提交仍走 CreateTask 的完整准入：模型能力、参考归属、额度与报价都重新校验，
// 批次授权只放宽"每条都要用户点一次"，不放宽任何业务校验。
type cloudAgentMediaBatch = mediaflow.Batch

type cloudAgentMediaSelection struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
}

func (s *Host) advanceCloudAgentMediaBatchControl(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil || run == nil || state == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return err
	}
	checkpoint, err := json.Marshal(state)
	if err != nil {
		return err
	}
	controlErr := s.AgentMedia.ControlBatchFromState(snapshot, call, checkpoint)
	latest, readErr := s.repo.CloudAgent(run.UserID, run.ID)
	if readErr == nil {
		decoded, decodeErr := cloudAgentDecode(latest)
		if decodeErr == nil {
			*state = decoded
		} else if controlErr == nil {
			controlErr = decodeErr
		}
	} else if controlErr == nil {
		controlErr = readErr
	}
	return controlErr
}

func validateCloudAgentMediaBatch(state *cloudAgentRuntime) error {
	if state == nil {
		return mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return mediaflow.ValidateBatch(raw)
}

func (s *Host) startCloudAgentMediaBatchRunner(userID, runID string) {
	if s == nil || s.AgentMedia == nil {
		return
	}
	if err := s.AgentMedia.StartBatchRunner(userID, runID); err != nil {
		log.Printf("[Agent] media runner registration failed run=%s: %v", runID, err)
	}
}

type cloudAgentSelection = mediaflow.Selection

type CloudAgentMediaSettings = mediaflow.CloudAgentMediaSettings

func (s *Host) updateCloudAgentMediaApproval(runtime *mediaflow.Runtime, run *model.CloudAgentExecution, state *cloudAgentRuntime, settings CloudAgentMediaSettings) error {
	if s == nil || runtime == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return err
	}
	commit, err := runtime.EditBoundApproval(snapshot, mediaflow.CloudAgentMediaSettings(settings))
	if err != nil {
		return err
	}
	return cloudAgentApplyCheckpointChanges(state, commit.Changes)
}

// Checkpoints are read-only projections; adoption names only operation-owned fields.
func piStateCheckpoint(state *cloudAgentRuntime) (agentruntime.Checkpoint, error) {
	raw, err := json.Marshal(state)
	return agentruntime.Checkpoint{Raw: raw}, err
}

type piCheckpointField struct {
	path   string
	decode func(json.RawMessage) (func(), error)
}

func piCheckpointTarget[T any](path string, target *T) piCheckpointField {
	return piCheckpointField{path: path, decode: func(raw json.RawMessage) (func(), error) {
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return func() { *target = value }, nil
	}}
}

func piAdoptCheckpoint(checkpoint agentruntime.Checkpoint, fields ...piCheckpointField) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint.Raw, &root); err != nil {
		return err
	}
	apply := make([]func(), 0, len(fields))
	for _, field := range fields {
		object := root
		parts := strings.Split(field.path, ".")
		for _, part := range parts[:len(parts)-1] {
			var nested map[string]json.RawMessage
			if err := json.Unmarshal(object[part], &nested); err != nil {
				return err
			}
			object = nested
		}
		commit, err := field.decode(object[parts[len(parts)-1]])
		if err != nil {
			return err
		}
		apply = append(apply, commit)
	}
	for _, commit := range apply {
		commit()
	}
	return nil
}

// piApplyCheckpointToState updates run state for a new checkpoint before its
// transcript row is appended.
func (s *Host) piApplyCheckpointToState(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	return pi.ApplyCheckpoint(commit.input, commit.message, state.SkillRuntimeMode == cloudAgentSkillRuntimeNative, pi.CheckpointApplyPorts{
		RecoverOverflow: func() error {
			checkpoint, err := piStateCheckpoint(state)
			if err != nil {
				return err
			}
			next, err := pi.RecoverOverflowCheckpoint(checkpoint, func(id string) (pi.NativeTask, string, error) {
				task, err := store.TaskForUser(commit.userID, id)
				if err != nil {
					return pi.NativeTask{}, "", err
				}
				return piNativeTaskView(task), task.Error, nil
			})
			if err != nil {
				return err
			}
			return piAdoptCheckpoint(next, piCheckpointTarget("activeTaskId", &state.ActiveTaskID), piCheckpointTarget("piModelStepFingerprint", &state.PiModelStepFingerprint))
		},
		SettleRejected: func() { piSettleLocallyRejectedTool(current, state, commit.input.Message) }, NativeSkillRead: func() error { return s.piCheckpointNativeSkillRead(store, current, state, commit) }, ModelTaskOutput: func() error { return s.piCheckpointModelTaskOutput(store, state, commit) },
	})
}

// piCheckpointNativeSkillRead validates a native Skill read result and records
// its success or failure event.
func (s *Host) piCheckpointNativeSkillRead(store cloudAgentPiCheckpointStore, current *model.CloudAgentExecution, state *cloudAgentRuntime, commit *piCheckpointCommit) error {
	return pi.CheckpointNativeRead(commit.input.Message, pi.NativeReadResultPorts{
		Validate: func(result pi.NativeReadResult) error {
			return s.validatePiNativeRawRead(store, commit.userID, state, current.Transcript, result.ToolCallID, result.IsError)
		},
		Resolve: func(callID string, require bool) (pi.NativeReadSelection, error) {
			return pi.NativeReadCheckpointCall(pi.Messages(current.Transcript), callID, func(raw json.RawMessage) (pi.NativeReadSelection, error) {
				return pi.NativeReadFile(piNativeReadSkills(state), raw, require, normalizeNativeSkillReadPath)
			})
		},
		Publish: func(event pi.NativeReadEvent) error {
			payload := map[string]any{"toolName": "read"}
			if event.Selection.Index >= 0 {
				skill := state.Skills[event.Selection.Index]
				payload["skillId"], payload["nativeName"], payload["skillName"] = skill.ID, skill.NativeName, skill.Name
				payload["path"], payload["version"] = event.Selection.Path, kernel.FirstNonEmpty(skill.VersionLabel, skill.Version)
			}
			state.event(commit.runID, event.Kind, payload)
			return nil
		},
	})
}

func nativeReadCheckpointCall(state *cloudAgentRuntime, transcript []model.CloudAgentMessageRecord, callID string, requireFile bool) (*cloudAgentSkill, string, error) {
	selection, err := pi.NativeReadCheckpointCall(pi.Messages(transcript), callID, func(raw json.RawMessage) (pi.NativeReadSelection, error) {
		return pi.NativeReadFile(piNativeReadSkills(state), raw, requireFile, normalizeNativeSkillReadPath)
	})
	if err != nil || selection.Index < 0 {
		return nil, "", err
	}
	return &state.Skills[selection.Index], selection.Path, nil
}

func piNativeReadSkills(state *cloudAgentRuntime) []pi.NativeSkillReadView {
	values := make([]pi.NativeSkillReadView, 0, len(state.Skills))
	for _, skill := range state.Skills {
		item := pi.NativeSkillReadView{ID: skill.ID, Name: skill.Name, NativeName: skill.NativeName}
		for _, file := range skill.NativeFiles {
			if file.Text {
				item.TextPaths = append(item.TextPaths, file.Path)
			}
		}
		values = append(values, item)
	}
	return values
}

type cloudAgentMediaPlan struct {
	Args                cloudAgentMediaArgs
	CallID              string
	TransientReferences map[string]cloudAgentTransientReference
	CurrentTitle        string   `json:"currentTitle,omitempty"`
	CurrentVersion      string   `json:"currentVersion,omitempty"`
	Consumers           []string `json:"consumers,omitempty"`
	// Prepared is checkpointed separately for auto mode and approval mode.
	Prepared *cloudAgentPreparedMedia `json:"-"`
}

func cloudAgentMediaDomainArgs(a cloudAgentMediaArgs) (mediaflow.Args, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return mediaflow.Args{}, err
	}
	var next mediaflow.Args
	if err := json.Unmarshal(raw, &next); err != nil {
		return next, err
	}
	next.DraftRunID, next.ResolvedBindings = a.DraftRunID, a.ResolvedBindings
	for id, version := range a.CharacterVersions {
		next.Characters = append(next.Characters, mediaflow.Character{NodeID: id, VersionID: version})
	}
	if a.Prepared != nil {
		raw, err := json.Marshal(a.Prepared)
		if err != nil {
			return next, err
		}
		next.Prepared = &mediaflow.Prepared{}
		if err := json.Unmarshal(raw, next.Prepared); err != nil {
			return next, err
		}
	}
	return next, nil
}
func cloudAgentMediaDomainPlan(plan *cloudAgentMediaPlan) (mediaflow.Plan, error) {
	if plan == nil {
		return mediaflow.Plan{}, mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(plan.Args)
	if err != nil {
		return mediaflow.Plan{}, err
	}
	transient, err := json.Marshal(plan.TransientReferences)
	if err != nil {
		return mediaflow.Plan{}, err
	}
	return mediaflow.Plan{Args: args, CallID: plan.CallID, TransientReferences: transient, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}, nil
}

func cloudAgentMediaAdoptDomainArgs(target *cloudAgentMediaArgs, next mediaflow.Args) error {
	if target == nil {
		return mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return err
	}
	target.DraftRunID, target.ResolvedBindings = next.DraftRunID, next.ResolvedBindings
	target.CharacterVersions = map[string]string{}
	target.CharacterLabels = nil
	for _, character := range next.Characters {
		target.CharacterVersions[character.NodeID] = character.VersionID
		target.CharacterLabels = append(target.CharacterLabels, fmt.Sprintf("%s（第%d版）", character.Name, character.Version))
	}
	target.Prepared = nil
	if next.Prepared != nil {
		raw, err := json.Marshal(next.Prepared)
		if err != nil {
			return err
		}
		target.Prepared = &cloudAgentPreparedMedia{}
		if err := json.Unmarshal(raw, target.Prepared); err != nil {
			return err
		}
	}
	return nil
}

func (s *Host) persistCloudAgentVisionCache(runtime *mediaflow.Runtime, userID, canvasID string, inspection cloudAgentImageInspection) error {
	if s == nil || runtime == nil {
		return mediaflow.ErrUnavailable
	}
	receipt, err := json.Marshal(inspection.Receipt)
	if err != nil {
		return err
	}
	summary, err := json.Marshal(inspection.Summary)
	if err != nil {
		return err
	}
	return runtime.PersistVisionCache(userID, canvasID, mediaflow.Inspection{Receipt: receipt, Summary: summary, ResourceSHA: inspection.ResourceSHA})
}
