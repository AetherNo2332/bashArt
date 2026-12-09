package canvasruntime

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Call preserves the worker wire shape. MutationID is server-authored context.
type Call struct {
	ID               string `json:"id"`
	Type             string `json:"type,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
	MutationID       string `json:"-"`
	Function         struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (call Call) StoryboardCall() storyboardagent.Call {
	return storyboardagent.Call{ID: call.ID, Name: call.Function.Name,
		Arguments: call.Function.Arguments, MutationID: call.MutationID}
}

type CanvasArgs struct {
	Ops []CanvasOp `json:"ops"`
}

type CanvasOp struct {
	VersionID    string         `json:"versionId"`
	NodeID       string         `json:"nodeId"`
	Type         string         `json:"type"`
	ID           string         `json:"id"`
	NodeType     string         `json:"nodeType"`
	Title        *string        `json:"title"`
	Content      *string        `json:"content"`
	Patch        map[string]any `json:"patch"`
	X            *float64       `json:"x"`
	Y            *float64       `json:"y"`
	FromNodeID   string         `json:"fromNodeId"`
	ToNodeID     string         `json:"toNodeId"`
	SourceNodeID string         `json:"sourceNodeId"`
	ParentID     string         `json:"parentId"`
	Match        string         `json:"match"`
	Replacement  string         `json:"replacement"`
	NodeIDs      []string       `json:"nodeIds"`
	RowIDs       []string       `json:"rowIds"`
	FromHandleID string         `json:"fromHandleId"`
	ToHandleID   string         `json:"toHandleId"`
}

// State binds effects to the caller's staged runtime. A failed transaction must
// discard that staged runtime together with its events and snapshot changes.
type State interface {
	Event(runID, kind string, payload json.RawMessage)
	SnapshotHashes() map[string]string
}

type Context struct {
	UserID         string
	CanvasID       string
	RunID          string
	CallID         string
	HasCall        bool
	PermissionMode string
	State          State
}

type ReadOptions struct {
	CanvasReadOptions
	Host ReadHost
}

type ReadAdapter struct {
	Host ReadHost
}

type cloudAgentApprovalPreview = agentadapter.MutationPreview
type cloudAgentMutationInput = Mutation
type cloudAgentMutationRecorder = MutationRecorder
type cloudAgentMediaBatchArgs = RunBatchArgs

// WriteContext binds the read ledger and model resolver to the current operation.
type WriteContext struct {
	Ledger      *CanvasReadLedger
	Models      *NodeModels
	RequireRead bool
	// Bind the original repo/user-only projection used for new-node receipts.
	NewFieldProjection ProjectionFactory
}

type cloudAgentCanvasWriteContext = WriteContext

// GenerateHost retains the media admission, budget and batch state machine.
// Implementations bind the original run and staged state at construction time.
type GenerateHost interface {
	PrepareGenerate(context.Context, canvascommand.Context, canvascommand.Call, *canvascommand.Call) (canvascommand.GeneratePreview, error)
	SubmitGenerate(context.Context, canvascommand.Context, canvascommand.Call, *canvascommand.Call) (any, error)
}

type Mutation struct {
	RunID            string
	UserID           string
	CanvasID         string
	StepID           string
	Operation        string
	BeforeRevision   int64
	AfterRevision    int64
	BeforeJSON       string
	HasSubmittedTask bool
	Preview          *agentadapter.MutationPreview
}

type MutationRecorder func(*repository.Repository, Mutation) error

func (recorder MutationRecorder) RecordStoryboard(repo *repository.Repository, input storyboardagent.MutationInput) error {
	if recorder == nil {
		return nil
	}
	return recorder(repo, Mutation{
		UserID: input.UserID, CanvasID: input.CanvasID, StepID: input.StepID, Operation: input.Operation,
		BeforeRevision: input.BeforeRevision, AfterRevision: input.AfterRevision,
		BeforeJSON: input.BeforeJSON, Preview: input.Preview,
	})
}

// DocumentWriter commits through the existing quota, CAS and history boundary.
// The supplied repository is the active transaction, never a root connection.
type DocumentWriter interface {
	SaveDocument(*repository.Repository, *model.CanvasProject, json.RawMessage) error
}

// CLIHost exposes the registered tool catalog and canonical transcript only.
type CLIHost interface {
	Tools() json.RawMessage
	Runnable(name string) bool
	WriteTool(name string) bool
	NextCallID() string
}

// ReadHost resolves app-owned character/media projections as one read boundary.
// Canvas selection, pagination and delivered-field accounting stay in this package.
type ReadHost interface {
	CharacterView(*repository.Repository, string, string, json.RawMessage, json.RawMessage, bool, string) (json.RawMessage, error)
	GenerationIssue(*repository.Repository, string, string, json.RawMessage, string, string) (string, string)
	OutputReference(*repository.Repository, string, json.RawMessage) (json.RawMessage, error)
	ReferenceView(*repository.Repository, string, string, json.RawMessage, json.RawMessage) json.RawMessage
	UsageView(json.RawMessage) json.RawMessage
}

// RunBatchArgs is a command translation DTO, independent of durable media state.
type RunBatchArgs struct {
	Mode                       string `json:"mode"`
	SelectionID                string `json:"selectionId,omitempty"`
	ChannelModelID             string `json:"channelModelId,omitempty"`
	LogicalModelID             string `json:"logicalModelId"`
	ChannelID                  string `json:"channelId"`
	ChannelModelKey            string `json:"channelModelKey"`
	Size                       string `json:"size"`
	Quality                    string `json:"quality"`
	ImageResolution            string `json:"imageResolution"`
	Duration                   int    `json:"durationSeconds"`
	VideoGenerateAudio         *bool  `json:"videoGenerateAudio,omitempty"`
	ImageParameters            string `json:"imageParameters,omitempty"`
	VideoWatermark             *bool  `json:"videoWatermark,omitempty"`
	VideoArkPrivateAssetUpload *bool  `json:"videoArkPrivateAssetUpload,omitempty"`
	Concurrency                int    `json:"concurrency,omitempty"`
	Canary                     bool   `json:"canary"`
	MaxRetries                 *int   `json:"maxRetriesPerItem,omitempty"`
	Items                      []struct {
		NodeID   string `json:"nodeId"`
		Prompt   string `json:"prompt"`
		Duration int    `json:"durationSeconds"`
	} `json:"items"`
}

// CanonicalToolContent reads the existing transcript without copying run state.
func CanonicalToolContent(messages []map[string]any, callID string) string {
	if callID == "" {
		return ""
	}
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if stringValue(message["role"]) == "tool" && stringValue(message["tool_call_id"]) == callID {
			return stringValue(message["content"])
		}
	}
	return ""
}

const RunBatchMaxItems = 40
const RunBatchMaxRetries = 2
const MaxCloudAgentBatchReferences = 10

const maxCloudAgentBatchReferences = MaxCloudAgentBatchReferences
