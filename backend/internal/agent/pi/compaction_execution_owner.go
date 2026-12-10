package pi

import (
	"encoding/json"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/kernel"
)

type CompactionSession struct {
	ID, ActiveRunID, ActiveLeafID string
	Revision                      int64
}
type CompactionBoundary struct {
	OperationID, SourceLeafID, FirstKeptEntryID, SourceDigest string
	SessionRevision                                           int64
	TokensBefore                                              int
}

func ValidateCompactionStart(input CompactionStart) error {
	if input.SessionRevision < 1 || input.TokensBefore < 0 || input.TokensBefore > 10_000_000 {
		return kernel.BadAuthRequest("Pi 压缩会话版本或 token 读数无效")
	}
	if input.Reason != "manual" && input.Reason != "threshold" && input.Reason != "overflow" {
		return kernel.BadAuthRequest("Pi 压缩原因无效")
	}
	return nil
}
func CompactionStartGate(session CompactionSession, runID, operationID, activeOperation string, hasActive bool, count, limit int, input CompactionStart) (bool, error) {
	if session.ActiveRunID != runID || session.Revision != input.SessionRevision || session.ActiveLeafID != input.ActiveLeafID {
		return false, kernel.Forbidden("Pi 压缩源会话已变化")
	}
	if hasActive {
		if activeOperation != operationID {
			return false, kernel.Forbidden("另一个上下文压缩操作仍在进行")
		}
		return true, nil
	}
	if count >= limit {
		return false, kernel.Forbidden("本轮上下文压缩次数已达到上限")
	}
	return false, nil
}
func ValidateNativeSession(session CompactionSession, boundary CompactionBoundary, runID string) error {
	if session.Revision != boundary.SessionRevision || session.ActiveLeafID != boundary.SourceLeafID || session.ActiveRunID != runID {
		return kernel.Forbidden("Pi 原生压缩源会话已变化")
	}
	return nil
}

type CompactionCommitPorts struct {
	Expected func(CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error)
	Session  func() (CompactionSession, error)
	Append   func(CompactionSession, CompactionCommitEntry) (int64, error)
	Apply    func(agentcontext.Checkpoint, string, string) error
}

func CommitCompaction(runID, operationID string, boundary *CompactionBoundary, input CompactionCommitRequest, entry CompactionCommitEntry, details CompactionDetails, p CompactionCommitPorts) (int64, error) {
	if p.Expected == nil || p.Session == nil || p.Append == nil || p.Apply == nil {
		return 0, ErrOwnerUnavailable
	}
	if boundary == nil || boundary.OperationID != operationID {
		return 0, kernel.Forbidden("Pi 压缩操作已失效")
	}
	if !compactionBoundaryMatches(*boundary, input, entry, details) {
		return 0, kernel.Forbidden("Pi 压缩条目与服务端源上下文不一致")
	}
	expected, mode, reason, err := p.Expected(entry)
	if err != nil {
		return 0, err
	}
	framed, err := agentcontext.Frame(expected)
	if err != nil {
		return 0, err
	}
	if entry.Summary != framed || textDigest(framed) != details.CheckpointDigest {
		return 0, kernel.Forbidden("Pi 压缩结果与服务端任务结果不一致")
	}
	session, err := p.Session()
	if err != nil {
		return 0, err
	}
	if session.Revision != input.SessionRevision || session.ActiveRunID != runID || session.ActiveLeafID != boundary.SourceLeafID {
		return 0, kernel.Forbidden("Pi 压缩会话版本已变化")
	}
	revision, err := p.Append(session, entry)
	if err != nil {
		return 0, err
	}
	checkpoint, err := agentcontext.ParseFrame(framed)
	if err != nil {
		return 0, err
	}
	if err = p.Apply(checkpoint, mode, reason); err != nil {
		return 0, err
	}
	return revision, nil
}

func compactionBoundaryMatches(boundary CompactionBoundary, input CompactionCommitRequest, entry CompactionCommitEntry, details CompactionDetails) bool {
	return entry.ParentID != nil && input.SessionRevision == boundary.SessionRevision && *entry.ParentID == boundary.SourceLeafID && entry.FirstKeptEntryID == boundary.FirstKeptEntryID && entry.TokensBefore == boundary.TokensBefore && details.SourceDigest == boundary.SourceDigest
}

func ExpectedCompactionCheckpoint(native *NativeCompaction, fallback *agentcontext.Checkpoint, reason string, entry CompactionCommitEntry) (agentcontext.Checkpoint, string, string, error) {
	if native != nil {
		if native.Checkpoint == nil {
			return agentcontext.Checkpoint{}, "", "", kernel.BadAuthRequest("Pi 原生摘要尚未完成")
		}
		if !NativeUsageMatches(entry.Usage, native.Usage) {
			return agentcontext.Checkpoint{}, "", "", kernel.Forbidden("Pi 摘要 usage 与模型任务记录不一致")
		}
		return *native.Checkpoint, native.Mode, native.Reason, nil
	}
	if fallback != nil {
		return *fallback, "fallback", reason, nil
	}
	return agentcontext.Checkpoint{}, "", "", kernel.NotFound("Pi 压缩检查点不存在")
}

func FindCompactionEntry(entries []json.RawMessage, operationID string) (CompactionCommitEntry, bool) {
	for _, raw := range entries {
		var entry CompactionCommitEntry
		if json.Unmarshal(raw, &entry) != nil || entry.Type != "compaction" {
			continue
		}
		var details CompactionDetails
		if json.Unmarshal(entry.Details, &details) == nil && details.OperationID == operationID && details.ProtocolVersion == CompactionProtocol {
			return entry, true
		}
	}
	return CompactionCommitEntry{}, false
}
