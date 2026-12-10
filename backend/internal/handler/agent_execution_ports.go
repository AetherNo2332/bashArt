package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// Public Agent ports follow the responsibilities of the HTTP route groups.
// Identity is supplied separately through CurrentUserReader.
type AgentConversationPort interface {
	ArchiveCloudAgentConversation(userID, conversationID string) error
	ScopedCloudAgentConversations(userID string, selector service.AgentConversationSelector, before string, limit int) (json.RawMessage, error)
	PendingCloudAgentDirectorPreviews(userID string) (json.RawMessage, error)
	CloudAgentConversationRuns(userID, conversationID, after string, limit int) (json.RawMessage, error)
}

type AgentAvailabilityReader interface {
	AgentAvailability() (service.AgentAvailability, error)
}

type AgentSettingsPort interface {
	AgentAvailabilityReader
	AgentSkillDefaultsForBusiness(userID, businessType, definitionID string) (json.RawMessage, error)
	AgentCapabilities(userID string, scope service.AgentBusinessScope, definitionID string) (json.RawMessage, error)
	CloudAgentSkillUsage(userID string) (json.RawMessage, error)
}

type AgentRunCreationPort interface {
	AgentAvailabilityReader
	CreateCloudAgentRun(context.Context, string, service.CloudAgentRequest, string) (json.RawMessage, error)
}

type AgentRunReader interface {
	CloudAgentRun(userID, id string, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error)
}

type AgentRunControlPort interface {
	AgentRunReader
	InterjectCloudAgent(userID, id, messageID, text string) (int, error)
	ChangeCloudAgentPermission(userID, id, mode, requestID string) (json.RawMessage, error)
}

type AgentRunStatePort interface {
	AgentRunReader
	CancelCloudAgent(context.Context, string, string) error
	UndoCloudAgentRun(userID, runID, reason string) (json.RawMessage, error)
}

type AgentApprovalPort interface {
	AgentRunReader
	DecideCloudAgentOpApproval(userID, id, parentID, opID, decision, reason string) error
	DecideCloudAgentApproval(userID, id, approvalID, decision, reason string, mediaSettings ...*service.CloudAgentMediaSettings) error
	SubmitCloudAgentDirectorPreview(userID, runID, requestID, videoResourceID, errorMessage string) error
}

type AgentEventStreamPort interface {
	AgentRunReader
	CloudAgentRunIfChanged(userID, id string, revision int64, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error)
}

type AgentWorkerBootstrapPort interface {
	SeedAgentWorker() error
	StartAgentWakeListener()
}

// Authentication keeps grant validation and live lease checks at the same boundary.
type AgentWorkerAuthPort interface {
	AuthenticateAgentWorker(id, secret string) (*model.AgentWorker, error)
	CheckAgentRunGrant(token, userID, runID, owner string, epoch int64) (string, bool)
}

type AgentWorkerOwnerPort interface {
	AgentWorkerOwnsOwner(workerID, owner string) bool
}

type AgentRunGrantIssuer interface {
	IssueAgentRunGrant(workerID, owner, userID, runID string, epoch int64) (string, error)
}

type AgentWorkerRuntimePort interface {
	AgentSchedulerConfig() (model.AgentSchedulerSetting, error)
	PiCapacityReport(owner string, report model.AgentCapacityReport) error
}

type AgentWorkerLeasePort interface {
	PiRuntimePhase(userID, runID, owner string, input service.PiRuntimePhaseRequest) error
	PiControl(userID, runID, owner string) (json.RawMessage, error)
	PiRelease(userID, runID, owner string) error
	ClaimPiAgentForWorker(owner, userScope string) (json.RawMessage, error)
}

type AgentWorkerRunPort interface {
	PiAgentSnapshot(userID, runID, owner string) (json.RawMessage, error)
	PiSkillFile(userID, runID, owner string, request service.PiSkillFileRequest) (json.RawMessage, error)
	RenewPiAgentLease(userID, runID, owner string) error
	PiCheckpointMessageOutcome(userID, runID, owner string, input service.PiMessageCheckpoint) (json.RawMessage, error)
}

type AgentWorkerCompactionPort interface {
	PiBeginContextCompaction(userID, runID, owner string, input service.PiContextCompactionStart) (json.RawMessage, error)
	PiContextCompaction(userID, runID, owner, operationID string) (json.RawMessage, error)
	PiCommitContextCompaction(userID, runID, owner, operationID string, input service.PiContextCompactionCommit) (int64, error)
	PiNativeContextCompactionModel(userID, runID, owner, operationID string, input service.PiNativeCompactionModelRequest) (json.RawMessage, error)
	PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input service.PiNativeCompactionComplete) (json.RawMessage, error)
}

type AgentWorkerModelPort interface {
	PiNoToolTurn(userID, runID, owner, taskID string) (json.RawMessage, error)
	PiModelPreflight(userID, runID, owner string, request json.RawMessage) (json.RawMessage, error)
	PiModelStep(userID, runID, owner string, request json.RawMessage) (json.RawMessage, error)
	PiModelStepView(userID, runID, owner, taskID string) (json.RawMessage, error)
	PiModelStepAck(userID, runID, owner, taskID string) error
	PiFailModelStepResult(userID, runID, owner, taskID string) (json.RawMessage, error)
}

type AgentWorkerToolPort interface {
	PiToolBatch(userID, runID, owner string, batch service.PiToolBatchRequest) error
	PiFailRun(userID, runID, owner, reason string) error
	PiWorkerRecovery(userID, runID, owner string, input service.PiWorkerRecoveryRequest) (json.RawMessage, error)
	PiToolAdvanceAsync(userID, runID, owner, taskID, callID string) (json.RawMessage, error)
}

// InternalAgentPorts is assembled by cmd/server. Each route receives only its
// execution responsibility and the authorization capabilities it calls.
type InternalAgentPorts struct {
	Bootstrap  AgentWorkerBootstrapPort
	Auth       AgentWorkerAuthPort
	Owners     AgentWorkerOwnerPort
	Grants     AgentRunGrantIssuer
	Runtime    AgentWorkerRuntimePort
	Leases     AgentWorkerLeasePort
	Runs       AgentWorkerRunPort
	Compaction AgentWorkerCompactionPort
	Models     AgentWorkerModelPort
	Tools      AgentWorkerToolPort
	Wake       AgentWakePort
}

// Control views decode only fields owned by the HTTP transport. Payloads retain
// their original JSON, including unknown fields and integers above 2^53.
type agentRunFrame struct {
	Revision       int64
	Status         string
	CleanupPending bool
	Events         []agentRunEvent
	Snapshot       json.RawMessage
}

type agentRunEvent struct {
	Seq int64
	Raw json.RawMessage
}

func decodeAgentRunFrame(raw json.RawMessage) (*agentRunFrame, error) {
	var view struct {
		Revision       *int64            `json:"revision"`
		Status         string            `json:"status"`
		CleanupPending bool              `json:"cleanupPending"`
		Events         []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, fmt.Errorf("decode Agent stream state: %w", err)
	}
	if view.Revision == nil || *view.Revision < 0 || view.Status == "" {
		return nil, fmt.Errorf("Agent stream state lacks revision or status")
	}
	frame := &agentRunFrame{Revision: *view.Revision, Status: view.Status, CleanupPending: view.CleanupPending}
	for _, event := range view.Events {
		var cursor struct {
			Seq int64 `json:"seq"`
		}
		if err := json.Unmarshal(event, &cursor); err != nil {
			return nil, fmt.Errorf("decode Agent event cursor: %w", err)
		}
		if cursor.Seq <= 0 {
			return nil, fmt.Errorf("Agent event lacks a positive sequence")
		}
		frame.Events = append(frame.Events, agentRunEvent{Seq: cursor.Seq, Raw: event})
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, fmt.Errorf("decode Agent snapshot: %w", err)
	}
	delete(snapshot, "events")
	var err error
	frame.Snapshot, err = json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("serialize Agent snapshot: %w", err)
	}
	return frame, nil
}

func agentJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func decodeAgentRunUpdate(raw json.RawMessage, err error) (*agentRunFrame, error) {
	if err != nil || raw == nil || agentJSONNull(raw) {
		return nil, err
	}
	return decodeAgentRunFrame(raw)
}

func agentRunStreamFinished(run *agentRunFrame) bool {
	if run.CleanupPending {
		return false
	}
	switch run.Status {
	case "completed", "failed", "cancelled", "rejected":
		return true
	}
	return false
}

func decodeAgentClaim(raw json.RawMessage) (string, string, int64, error) {
	var view struct {
		UserID string `json:"userId"`
		RunID  string `json:"runId"`
		Epoch  int64  `json:"piSessionLeaseEpoch"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return "", "", 0, fmt.Errorf("decode Agent claim: %w", err)
	}
	if view.UserID == "" || view.RunID == "" || view.Epoch <= 0 {
		return "", "", 0, fmt.Errorf("Agent claim lacks user, run or lease epoch")
	}
	return view.UserID, view.RunID, view.Epoch, nil
}
