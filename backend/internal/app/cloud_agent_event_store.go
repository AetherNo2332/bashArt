package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"

	"yingce/backend/internal/model"
)

// cloudAgentRunEventDeltaLimit 是增量读取（sinceSeq）单次返回的条数上限，
// 也是 HTTP 上 eventLimit 允许的最大值（越界的请求由 handler 拒绝）。
// 内部调用方不受它约束：续轮收束按 cloudAgentContinuationEventLimit 显式取更大的页。
// cloudAgentRunEventPageLimit 与 cloudAgentEventWindowSanityLimit 仍定义在
// cloud_agent_runtime.go：上游把这三者放在同一处，本分支的 runtime.go 已持有后两个，
// 这里不再重复声明。
const cloudAgentRunEventDeltaLimit = 500

// cloudAgentRunEventsForView 组装运行详情要返回的事件。
//
// 事件全量在 cloud_agent_event_records（一行一条 EventJSON，主键 run_id + sequence），
// 内存里只有最近一窗（repository.CloudAgentJournalWindow），所以两条读路径都要显式
// 说明"这一页在整条日志里的位置"：
//
//   - sinceSeq > 0：只返回该序号之后的增量（SSE 断线重连 / 滚动拉取），走
//     `sequence > ? ORDER BY sequence LIMIT ?` 的 keyset 读，不载入更早的行。
//   - sinceSeq == 0：返回最近 cloudAgentRunEventPageLimit 条；窗口不够时（eventLimit
//     大于窗口）再从事件表往前补一页，仍然只按 seq 读。
//
// 事件表里没有该运行的行时（升级前的旧检查点把事件放在 state_json 里），退回内存窗口，
// 保证老运行仍可读。
func (s *Service) cloudAgentRunEventsForView(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, sinceSeq, limit int, fromStart ...bool) []CloudAgentEvent {
	if sinceSeq > 0 || (len(fromStart) > 0 && fromStart[0]) {
		pageLimit := cloudAgentRunEventDeltaLimit
		if limit > 0 && limit < pageLimit {
			pageLimit = limit
		}
		rows, err := s.repo.CloudAgentEventRecords(userID, run.ID, sinceSeq, pageLimit)
		if err != nil {
			log.Printf("agent event delta %s: %v", run.ID, err)
			rows = nil
		}
		events := make([]CloudAgentEvent, 0, pageLimit)
		for _, row := range rows {
			events = append(events, cloudAgentEventFromRecord(row))
		}
		// 数据库页已达到上限时不能再拼接内存窗口，否则可能超过请求的页大小，
		// 或在表中间隔着未返回的历史记录直接跳到窗口尾部，制造序号缺口。
		if len(events) == pageLimit {
			return events
		}
		last := sinceSeq
		if len(rows) > 0 {
			last = rows[len(rows)-1].Sequence
		}
		// 表未填满这一页时，内存里可能还有本次转移尚未落库的事件，补在末尾。
		for _, event := range state.Events {
			if event.Seq > last {
				events = append(events, event)
				if len(events) == pageLimit {
					break
				}
			}
		}
		if len(events) > 0 {
			return events
		}
		// 表与窗口都没有更新的内容：按游标过滤内存窗口（旧检查点的运行走这里）。
		pending := make([]CloudAgentEvent, 0, len(state.Events))
		for _, event := range state.Events {
			if event.Seq > sinceSeq {
				pending = append(pending, event)
				if len(pending) == pageLimit {
					break
				}
			}
		}
		return pending
	}
	tail := state.Events
	if limit <= 0 {
		limit = cloudAgentRunEventPageLimit
	}
	if len(tail) >= limit {
		return append([]CloudAgentEvent(nil), tail[len(tail)-limit:]...)
	}
	// 窗口已经是全量（水位 0）：没有更早的记录可补，直接返回。
	if state.EventSeqBase == 0 {
		return append([]CloudAgentEvent(nil), tail...)
	}
	rows, err := s.repo.CloudAgentEventRecordsBefore(userID, run.ID, state.EventSeqBase+1, limit-len(tail))
	if err != nil {
		log.Printf("agent event page %s: %v", run.ID, err)
		return append([]CloudAgentEvent(nil), tail...)
	}
	events := make([]CloudAgentEvent, 0, len(rows)+len(tail))
	for _, row := range rows {
		events = append(events, cloudAgentEventFromRecord(row))
	}
	return append(events, tail...)
}

// cloudAgentEventFromRecord 把事件行解析成对外契约结构。
func cloudAgentEventFromRecord(row model.CloudAgentEventRecord) CloudAgentEvent {
	var event CloudAgentEvent
	if err := json.Unmarshal([]byte(row.EventJSON), &event); err != nil || event.EventID == "" {
		// 行存在但解不出来：仍按行给出身份与占位类型，避免整页读取失败。
		// 这条事件不代表运行的真实动作，客户端应以服务端画布与任务状态为准。
		return CloudAgentEvent{
			EventID: fmt.Sprintf("%s:%d", row.RunID, row.Sequence), RunID: row.RunID, Seq: row.Sequence,
			Type: "unreadable_event", Payload: map[string]any{"text": "该事件记录无法解析，请以服务端画布与任务状态为准"}, CreatedAt: row.CreatedAt,
		}
	}
	if event.RunID == "" {
		event.RunID = row.RunID
	}
	if event.Seq == 0 {
		event.Seq = row.Sequence
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = row.CreatedAt
	}
	return event
}

// cloudAgentRunEventCount 给出"这个运行一共产生过多少事件"：以事件表条数为准，再补上
// 本次转移还没落库的部分（内存里 seq 高于水位的窗口）与检查点水位，取三者最大值。
func (s *Service) cloudAgentRunEventCount(userID string, run *model.CloudAgentExecution, state *cloudAgentRuntime) int {
	stored, err := s.repo.CloudAgentEventRecordCount(userID, run.ID)
	if err != nil {
		log.Printf("agent event count %s: %v", run.ID, err)
		stored = 0
	}
	total := int(stored)
	if pending := state.EventSeqBase + len(state.Events); pending > total {
		total = pending
	}
	if run != nil && run.EventCount > total {
		total = run.EventCount
	}
	return total
}

// cloudAgentRestoreTranscript 从消息表与事件窗口重建内存态。
//
// 事件全量在上游 cloud_agent_event_records；hydrate 只载入最近一窗
// （repository.CloudAgentJournalWindow），所以这里校验的是"窗口的一致性"而不是全量：
//   - 消息按 kind 分别连续 1..n，且条数等于 run.MessageCount；
//   - 事件窗口的**最后一条** seq 必须等于 run.EventCount —— 否则说明有行没读到
//     （删一半、写失败），宁可判"记录不完整"也不带着缺口继续跑；
//   - EventSeqBase = EventCount - len(窗口)，窗口为空时只能是 EventCount==0。
func cloudAgentRestoreTranscript(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	canonical, history, err := cloudAgentRestoreMessages(run, state)
	if err != nil {
		return err
	}
	if err := agentcontext.ValidateMessageCount(len(run.Transcript), run.MessageCount); err != nil {
		return err
	}
	if c := state.ContextCompaction; c != nil && c.PiNative != nil && len(c.PiNative.Preparation) == 0 {
		return errors.New("Pi compaction preparation is missing")
	}
	events, eventSeqBase, err := cloudAgentRestoreJournal(run)
	if err != nil {
		return err
	}
	state.EventSeqBase = eventSeqBase
	state.Canonical.Messages, state.TextHistory = canonical, history
	state.Events = events
	return nil
}

func cloudAgentRestoreMessages(run *model.CloudAgentExecution, state *cloudAgentRuntime) ([]map[string]any, []providerTextMessage, error) {
	records := make([]agentcontext.TranscriptRecord, 0, len(run.Transcript))
	for _, row := range run.Transcript {
		records = append(records, agentcontext.TranscriptRecord{Kind: row.Kind, Sequence: row.Sequence, MessageJSON: row.MessageJSON})
	}
	var preparation *agentcontext.FrozenPreparation
	if c := state.ContextCompaction; c != nil && c.PiNative != nil {
		preparation = &agentcontext.FrozenPreparation{Preparation: c.PiNative.Preparation, PreparationDigest: c.PiNative.PreparationDigest}
	}
	restored, err := agentcontext.RestoreMessages(records, preparation)
	// Preserve the original incremental preparation restore even when a later record fails.
	if preparation != nil {
		state.ContextCompaction.PiNative.Preparation = preparation.Preparation
	}
	if err != nil {
		return nil, nil, err
	}
	canonical := make([]map[string]any, 0, len(restored.Canonical))
	for _, raw := range restored.Canonical {
		var message map[string]any
		if err := json.Unmarshal(raw, &message); err != nil {
			return nil, nil, fmt.Errorf("decode Agent message: %w", err)
		}
		canonical = append(canonical, message)
	}
	return canonical, restored.History, nil
}

func cloudAgentRestoreJournal(run *model.CloudAgentExecution) ([]CloudAgentEvent, int, error) {
	events := make([]CloudAgentEvent, 0, len(run.Journal))
	window := make([]agentcontext.JournalEvent, 0, len(run.Journal))
	for _, row := range run.Journal {
		var event CloudAgentEvent
		if err := json.Unmarshal([]byte(row.EventJSON), &event); err != nil {
			return nil, 0, fmt.Errorf("decode Agent event: %w", err)
		}
		events = append(events, event)
		journalEvent := agentcontext.JournalEvent{
			RowSequence: row.Sequence,
			Sequence:    event.Seq,
			RunID:       event.RunID,
			EventID:     event.EventID,
		}
		if err := agentcontext.ValidateJournalEvent(run.ID, journalEvent); err != nil {
			return nil, 0, err
		}
		window = append(window, journalEvent)
	}
	eventSeqBase, err := agentcontext.JournalWatermark(run.EventCount, window)
	if err != nil {
		return nil, 0, err
	}
	return events, eventSeqBase, nil
}

// cloudAgentSave validates the runtime and writes it into the execution row:
// state JSON, row indexes, the event window and the transcript. Nothing is
// assigned to run before validation and encoding of the state succeed.
func cloudAgentSave(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil {
		return errors.New("Agent runtime state is missing")
	}
	if err := cloudAgentValidateSaveState(run, state); err != nil {
		return err
	}
	checkpoint := *state
	checkpoint.Canonical.Messages = nil
	checkpoint.TextHistory = nil
	checkpoint.Events = nil
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	if len(raw) > cloudAgentStateHardLimitBytes {
		return fmt.Errorf("%w: Agent 状态超过 512KB 上限", errCloudAgentCheckpoint)
	}
	cloudAgentApplySaveIndexes(run, state)
	if err := cloudAgentEncodeJournal(run, state); err != nil {
		return err
	}
	if err := cloudAgentEncodeTranscript(run, state); err != nil {
		return err
	}
	// 水位 = 窗口之前已入库的条数 + 本次载入/新增的窗口条数，必须与事件表里的
	// 最大 seq 一致，否则下一次载入的窗口与水位会对不上。
	run.CheckpointVersion, run.EventCount, run.MessageCount = cloudAgentCheckpointVersion, state.EventSeqBase+len(state.Events), len(run.Transcript)
	run.StateJSON = string(raw)
	return nil
}

func cloudAgentValidateSaveState(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run.ID == "" {
		return nil
	}
	if err := validateCloudAgentRuntime(run, state); err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	window := make([]agentcontext.JournalEvent, 0, len(state.Events))
	for _, event := range state.Events {
		window = append(window, agentcontext.JournalEvent{
			RowSequence: event.Seq,
			Sequence:    event.Seq,
			RunID:       event.RunID,
			EventID:     event.EventID,
		})
	}
	if err := agentcontext.ValidateJournalSequence(run.ID, state.EventSeqBase, window); err != nil {
		return fmt.Errorf("%w: %v", errCloudAgentCheckpoint, err)
	}
	return nil
}

func cloudAgentApplySaveIndexes(run *model.CloudAgentExecution, state *cloudAgentRuntime) {
	run.CanvasID, run.ActiveTaskID = state.Request.CanvasID, state.ActiveTaskID
	// media_task_id 列是“仍有待回写生成”的索引：巡检据此找出需要回写的运行（含已结束的运行）。
	run.MediaTaskID = cloudAgentPendingGenerationIndexID(state)
	run.ParentID = state.ParentID
	if run.Status == "waiting_approval" && state.Approval != nil {
		run.RuntimePhase = "waiting_approval"
		run.WaitKind = "approval"
		run.WaitID = state.Approval.ID
		run.WaitReason = "等待用户审批"
	}
	if run.Title == "" {
		run.Title = kernel.TruncateRunes(state.Request.Prompt, 80)
	}
}

// 事件按"窗口 + 水位"落库：run.Journal 只是内存窗口的映射（窗口之外的历史仍在
// 事件表里），写入侧（repository.MutateCloudAgent）只追加 seq > 旧水位的行，
// 因此窗口左移不会丢历史。
func cloudAgentEncodeJournal(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	run.Journal = make([]model.CloudAgentEventRecord, 0, len(state.Events))
	for _, event := range state.Events {
		body, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("%w: encode Agent event: %v", errCloudAgentCheckpoint, err)
		}
		run.Journal = append(run.Journal, model.CloudAgentEventRecord{RunID: run.ID, UserID: run.UserID, Sequence: event.Seq, EventJSON: string(body), CreatedAt: event.CreatedAt})
	}
	return nil
}

// cloudAgentEncodeTranscript keeps the Pi rows as they are, then writes the Pi
// native compaction preparation, canonical messages and text history.
func cloudAgentEncodeTranscript(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	piRecords := make([]model.CloudAgentMessageRecord, 0)
	for _, record := range run.Transcript {
		if record.Kind == cloudAgentMessageKindPi {
			piRecords = append(piRecords, record)
		}
	}
	run.Transcript = make([]model.CloudAgentMessageRecord, 0, len(state.Canonical.Messages)+len(state.TextHistory)+len(piRecords))
	run.Transcript = append(run.Transcript, piRecords...)
	if c := state.ContextCompaction; c != nil && c.PiNative != nil {
		if len(c.PiNative.Preparation) == 0 || cloudAgentTextDigest(string(c.PiNative.Preparation)) != c.PiNative.PreparationDigest {
			return errors.New("Pi compaction preparation is missing or changed")
		}
		run.Transcript = append(run.Transcript, model.CloudAgentMessageRecord{RunID: run.ID, UserID: run.UserID, Kind: cloudAgentMessageKindCompaction, Sequence: 1, MessageJSON: string(c.PiNative.Preparation)})
	}
	for index, message := range state.Canonical.Messages {
		body, err := json.Marshal(message)
		if err != nil {
			return fmt.Errorf("%w: encode Agent message: %v", errCloudAgentCheckpoint, err)
		}
		run.Transcript = append(run.Transcript, model.CloudAgentMessageRecord{RunID: run.ID, UserID: run.UserID, Kind: cloudAgentMessageKindCanonical, Sequence: index + 1, MessageJSON: string(body)})
	}
	for index, message := range state.TextHistory {
		body, err := json.Marshal(message)
		if err != nil {
			return fmt.Errorf("%w: encode Agent history: %v", errCloudAgentCheckpoint, err)
		}
		run.Transcript = append(run.Transcript, model.CloudAgentMessageRecord{RunID: run.ID, UserID: run.UserID, Kind: cloudAgentMessageKindHistory, Sequence: index + 1, MessageJSON: string(body)})
	}
	return nil
}

func prepareCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall) (*canvasruntime.HistoryPlan, error) {
	return canvasruntime.PrepareHistory(repo, userID, canvasID, runID, call)
}
func applyCloudAgentHistory(repo *repository.Repository, userID, canvasID, runID string, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting) (any, error) {
	return canvasruntime.ApplyHistory(repo, userID, canvasID, runID, call, canvasDocumentWriter{policy: policy}, func(tx *repository.Repository, input canvasruntime.Mutation) error {
		return emitCloudAgentCanvasChange(tx, runID, state, input)
	})
}

const cloudAgentCompilerVersion = agentcontext.PolicyCompilerVersion
const cloudAgentDefaultReasoning = agentcontext.DefaultReasoning
const cloudAgentWorkspaceSegmentMarker = agentcontext.WorkspaceSegmentMarker

type cloudAgentPolicySnapshot = agentcontext.PolicySnapshot
type cloudAgentContextSegment = agentcontext.PolicySegment

func cloudAgentRecordSystemSegment(policy *cloudAgentPolicySnapshot, key, label, text string) {
	agentcontext.RecordSystemSegment(policy, key, label, text, estimateCloudAgentTokens)
}
func cloudAgentReasoningMode(req CloudAgentRequest) string {
	return agentcontext.ReasoningMode(req.ReasoningMode)
}
func validCloudAgentReasoningMode(mode string) bool { return agentcontext.ValidReasoningMode(mode) }
func cloudAgentReasoningEnabled(mode string) bool   { return agentcontext.ReasoningEnabled(mode) }
func cloudAgentThinkingLevel(mode string, forceOff bool) string {
	return agentcontext.ThinkingLevel(mode, forceOff)
}
func cloudAgentCapabilityGuide() string { return canvasruntime.CapabilityGuide() }
func cloudAgentRecordHarnessSegments(policy *cloudAgentPolicySnapshot, parts *cloudAgentHarnessSnapshot, system string) {
	if policy == nil || parts == nil {
		return
	}
	for _, segment := range agentcontext.HarnessSegments(parts.Context, system) {
		cloudAgentRecordSystemSegment(policy, segment.Key, segment.Label, segment.Text)
	}
}

func agentProfilePromptsEnabled() bool {
	return os.Getenv("CANVAS_AGENT_PROFILE_PROMPTS") == "1"
}

func compileCloudAgentPolicies(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary string) (string, cloudAgentPolicySnapshot, error) {
	return compileCloudAgentPoliciesForRuntime(req, skills, canvasSummary, cloudAgentSkillRuntimeNative)
}

func (req CloudAgentRequest) ScopeBusinessType() string {
	if req.Scope != nil {
		return req.Scope.Type
	}
	if req.DramaEpisodeID != "" {
		return "drama"
	}
	return "canvas"
}

func compileCloudAgentPoliciesForRuntime(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary string, skillMode string) (string, cloudAgentPolicySnapshot, error) {
	businessType := req.ScopeBusinessType()
	system, media, err := prompts.LoadAgentPoliciesForBusiness(businessType)
	if err != nil {
		return "", cloudAgentPolicySnapshot{}, err
	}
	// P3 兼容窗口：Profile 提示片段默认不生效，部署方逐环境开启后再切换合同哈希。
	if agentProfilePromptsEnabled() {
		if source, ok := profilePromptSource(businessType, req); ok {
			system = prompts.Policy{ID: source.ID, Version: source.Version, Text: source.Text, Hash: source.Hash}
			// 结构校验要求媒体策略身份非空；片段已包含媒体规则，这里只保留身份与哈希。
			media = prompts.Policy{ID: media.ID, Version: media.Version, Hash: media.Hash}
		}
	}
	mode := cloudAgentReasoningMode(req)
	snapshot := cloudAgentPolicySnapshot{
		SystemPolicyID: system.ID, SystemPolicyVersion: system.Version, SystemPolicyHash: system.Hash,
		MediaPolicyID: media.ID, MediaPolicyVersion: media.Version, MediaPolicyHash: media.Hash,
		CapabilitySetVersion: cloudAgentCapabilitySetVersion, CapabilitySetHash: cloudAgentCapabilitySetHash(),
		ReasoningMode: mode, CompilerVersion: cloudAgentCompilerVersion,
	}
	parts := []agentcontext.PolicyPart{{Key: "policy", Label: "系统行为策略", Text: system.Text + "\n\n"}}
	if businessType == "canvas" {
		parts = append(parts, agentcontext.PolicyPart{Key: "mediaPolicy", Label: "媒体策略", Text: media.Text + "\n\n"})
		parts = append(parts, agentcontext.PolicyPart{Key: "capabilities", Label: "节点能力与选型", Text: canvasruntime.CapabilityPolicyText(len(req.ContextScope) == 0 || req.readOnlyProfile)})
	}
	if agentBusinessScope(req).Type == "canvas" {
		parts = append(parts, agentcontext.PolicyPart{Key: "canvasReferences", Label: "画布素材引用规则", Text: canvasruntime.ReferencePolicyText})
	}
	_ = canvasSummary
	return agentcontext.CompilePolicy(parts, snapshot, estimateCloudAgentTokens)
}
