package pi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/kernel"
)

const CompactionProtocol = "canvas-pi-compaction/v1"

type CompactionStart struct {
	SessionRevision int64           `json:"sessionRevision"`
	ActiveLeafID    string          `json:"activeLeafId"`
	Reason          string          `json:"reason"`
	WillRetry       bool            `json:"willRetry"`
	TokensBefore    int             `json:"tokensBefore"`
	Preparation     json.RawMessage `json:"preparation,omitempty"`
}

type CompactionCommitEntry struct {
	Type             string          `json:"type"`
	ID               string          `json:"id"`
	ParentID         *string         `json:"parentId"`
	Summary          string          `json:"summary"`
	FirstKeptEntryID string          `json:"firstKeptEntryId"`
	TokensBefore     int             `json:"tokensBefore"`
	Details          json.RawMessage `json:"details"`
	Usage            json.RawMessage `json:"usage,omitempty"`
}

type CompactionDetails struct {
	ProtocolVersion  string `json:"protocolVersion"`
	OperationID      string `json:"operationId"`
	SourceDigest     string `json:"sourceDigest"`
	CheckpointDigest string `json:"checkpointDigest"`
}

type CompactionCommitRequest struct {
	SessionRevision int64           `json:"sessionRevision"`
	Entry           json.RawMessage `json:"entry"`
}

func ValidateCompactionCommitEntry(operationID string, input CompactionCommitRequest) (CompactionCommitEntry, CompactionDetails, error) {
	var entry CompactionCommitEntry
	var details CompactionDetails
	if input.SessionRevision < 1 || len(input.Entry) == 0 || len(input.Entry) > 1<<20 || !json.Valid(input.Entry) {
		return entry, details, kernel.BadAuthRequest("Pi 压缩检查点无效")
	}
	if err := json.Unmarshal(input.Entry, &entry); err != nil || entry.Type != "compaction" || strings.TrimSpace(entry.ID) == "" || len(entry.ID) > 160 {
		return entry, details, kernel.BadAuthRequest("Pi 压缩条目格式无效")
	}
	if entry.ParentID == nil {
		return entry, details, kernel.BadAuthRequest("Pi 压缩条目缺少父节点")
	}
	if err := json.Unmarshal(entry.Details, &details); err != nil || details.ProtocolVersion != CompactionProtocol || details.OperationID != operationID {
		return entry, details, kernel.BadAuthRequest("Pi 压缩操作身份无效")
	}
	if details.CheckpointDigest != textDigest(entry.Summary) {
		return entry, details, kernel.BadAuthRequest("Pi 压缩检查点摘要校验失败")
	}
	if _, err := agentcontext.ParseFrame(entry.Summary); err != nil {
		return entry, details, kernel.BadAuthRequest("Pi 压缩检查点不符合服务端合同")
	}
	return entry, details, nil
}

func CompactionCommitReplay(existing, entry CompactionCommitEntry, details CompactionDetails, revision int64) (int64, error) {
	if entry.ParentID == nil {
		return 0, kernel.Forbidden("Pi 压缩条目缺少父节点")
	}
	var oldDetails CompactionDetails
	_ = json.Unmarshal(existing.Details, &oldDetails)
	parentID := ""
	if existing.ParentID != nil {
		parentID = *existing.ParentID
	}
	if existing.ID != entry.ID || parentID != *entry.ParentID || existing.Summary != entry.Summary ||
		existing.FirstKeptEntryID != entry.FirstKeptEntryID || existing.TokensBefore != entry.TokensBefore || oldDetails != details || !NativeUsageMatches(existing.Usage, entry.Usage) {
		return 0, kernel.Forbidden("Pi 压缩操作重试内容不一致")
	}
	return revision, nil
}

func CompactionOperationID(sessionID, runID string, input CompactionStart, sourceDigest string) string {
	identity := fmt.Sprintf("%s\n%s\n%s\n%d\n%s\n%s\n%t\n%d", CompactionProtocol,
		sessionID, runID, input.SessionRevision, input.ActiveLeafID, sourceDigest, input.WillRetry, input.TokensBefore)
	identity += "\n" + input.Reason
	if len(input.Preparation) > 0 {
		identity += "\n" + textDigest(string(input.Preparation))
	}
	digest := sha256.Sum256([]byte(identity))
	return "pi-compact-" + hex.EncodeToString(digest[:])
}
