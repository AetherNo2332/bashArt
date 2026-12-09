package canvasruntime

import (
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/repository"
)

// ToolRequest freezes only the request facts consumed by tool policy and schema.
// Host owns conversion from the durable request and its business scope.
type ToolRequest struct {
	Environment       *ToolEnvironment
	ContextScope      []string
	MemoryMode        string
	VisionEnabled     bool
	WebSearchEnabled  bool
	ReadOnlyProfile   bool
	PermissionMode    string
	BusinessScopeType string
}

// ToolCanonical preserves the exact existing canonical request contract.
type ToolCanonical = generation.CanonicalAgentRequest
type canonicalAgentRequest = generation.CanonicalAgentRequest

type ToolCapabilities struct {
	DirectoryVersion int
	Tools            map[string]int
}

// ToolState is a synchronous operation view. The caller must copy replaced maps,
// slice headers, counters and cleared approval back on every return path.
// Runtime-owned operations remain bound to the original runtime through Host.
type ToolState struct {
	Request                 ToolRequest
	Canonical               ToolCanonical
	Capabilities            *ToolCapabilities
	ActivatedToolCategories []string
	ActiveTaskID            string
	AdvertisedToolNames     []string
	CallAdmissions          []CloudAgentCallAdmission
	CallIndex               int
	Calls                   []Call
	DisclosureVersion       int
	EnvironmentConflicts    map[string]CloudAgentEnvironmentConflict
	PiToolBatchTaskID       string
	SelectedToolCategory    string
	ServerSnapshotHashes    map[string]string
	ToolReadResults         map[string]CachedToolResult
	ToolReadReplays         map[string]int
	ToolRepairs             map[string]CloudAgentToolRepair
	ToolScope               []string
	VisionRequestTail       bool
	ClearApproval           bool
	Host                    ToolHost
}

// ToolHost groups runtime effects and frozen authorization policy. It never
// calls migrated canvas/tool rules back through app.
type ToolHost interface {
	Event(runID, kind string, payload json.RawMessage)
	WithReadBudget() ToolReadBudget
	FlushPendingImages()
	StageImageInspection(inspection ToolImageInspection)
	DescribeImageBatch(updateStagedReceipt bool) ToolImageBatch
	DropInterjections(runID, reason string) bool
	RecordDirectorRead(fields ToolDirectorRead)
	RunAllowsTool(name string) bool
	RunReadOnly() bool
}

type ToolReadBudget struct {
	ReadCallsUsed      int
	ReadCallsLimit     int
	ReadCallsRemaining int
}

type ToolImageInspection struct {
	Receipt     json.RawMessage
	ImageURL    string
	ResourceSHA string
	Summary     json.RawMessage
	CacheKey    string
}

type ToolBatchImage struct {
	NodeID string `json:"nodeId"`
	Title  string `json:"title"`
}

type ToolImageBatch struct {
	Images []ToolBatchImage
	Note   string
}

// ToolDirectorRead carries only the scene-scoped facts consumed by the host.
type ToolDirectorRead struct {
	SceneID   string
	SceneHash string
	NodeID    string
}

// SchemaHost supplies business schemas which remain outside the migrated file
// families. Tool order, parameters and policy stay in the compiler itself.
type SchemaHost interface {
	DirectorToolSchema(readOnly bool) json.RawMessage
	DirectorContracts(schema json.RawMessage) json.RawMessage
	ModelListDescription() string
	ModelListSchema() json.RawMessage
	ShortplayAssetSchema() json.RawMessage
	CharacterCreateSchema() json.RawMessage
	BatchTablePatchSchema() json.RawMessage
	PatchSchema() json.RawMessage
	BatchProductionTools() json.RawMessage
}

// ToolPolicy is a frozen per-operation policy contract. Host retains ownership
// of the registered platform catalog and permission source of truth.
type ToolPolicy interface {
	Allowed(request ToolRequest, name string) bool
	SupportedToolNames() []string
	WriteCall(call Call) bool
	ReadCall(call Call) bool
	ReadOnlyTool(name string) bool
	CanvasWriteTool(name string) bool
}

type ToolEnvironment struct {
	Schemas SchemaHost
	Policy  ToolPolicy
}

// NodeModelHost retains authenticated selection issuance and resolution.
type NodeModelHost interface {
	Resolve(token, mode string) (*NodeModelRecord, error)
	IssueSelectionID(channelModelID string) (string, error)
	ChannelModelByKey(channelID, modelKey string) (*NodeModelRecord, error)
	IsMissing(err error) bool
}

// NodeModelRecord contains only the identity and display facts consumed by nodes.
// Permission checks remain in the host before Resolve returns this record.
type NodeModelRecord struct {
	ID           string
	ChannelID    string
	ModelKey     string
	DisplayName  string
	ChannelLabel string
}

type NodeModelSelection struct {
	Kind      string
	LogicalID string
	ChannelID string
	ModelKey  string
}

// NodeGenerationCapability is the serialized, host-authorized capability view.
type NodeGenerationCapability = json.RawMessage

// NodeProjectionHost performs the existing access check and capability lookup.
// It returns the original error, including its complete unwrap chain.
type NodeProjectionHost interface {
	ResolveCapability(selection NodeModelSelection, mode string) (NodeGenerationCapability, error)
	ModelDisplayName(selectionID string) string
	ResolveImageParameterValues(parameters, values json.RawMessage) (json.RawMessage, error)
	VideoAspectRatioRead(node json.RawMessage, value string) (string, bool, error)
	VideoAspectRatioWrite(node json.RawMessage, width, height float64) (string, error)
}

type NodeModels struct {
	host       NodeModelHost
	projection *NodeFieldProjection
	views      map[string]map[string]any
}

func NewNodeModels(host NodeModelHost, projectionHost NodeProjectionHost) *NodeModels {
	models := &NodeModels{host: host}
	models.projection = NewNodeFieldProjection(models, projectionHost)
	return models
}

type NodeFieldProjection struct {
	models *NodeModels
	host   NodeProjectionHost
}

func NewNodeFieldProjection(models *NodeModels, host NodeProjectionHost) *NodeFieldProjection {
	return &NodeFieldProjection{models: models, host: host}
}

// Private aliases keep canvas/tool/read operations in the same package while
// exposing narrow constructors to the composition root.
type cloudAgentNodeModels = NodeModels
type canvasNodeFieldProjection = NodeFieldProjection
type CloudAgentRequest = ToolRequest
type cloudAgentCall = Call
type cloudAgentRuntime = ToolState

type DeliveredNode struct {
	Node  map[string]any
	Keys  []string
	Whole bool
}
type cloudAgentDeliveredNode = DeliveredNode

type ImageInspection struct {
	Receipt     map[string]any
	ImageURL    string
	ResourceSHA string
	Summary     map[string]any
	CacheKey    string `json:"-"`
}
type cloudAgentImageInspection = ImageInspection

type MediaVersionError struct {
	error
	Reason string
}

func (e *MediaVersionError) Unwrap() error {
	return e.error
}

func NewMediaVersionError(reason string, cause error) *MediaVersionError {
	return &MediaVersionError{error: cause, Reason: reason}
}

type cloudAgentMediaVersionError = MediaVersionError

type MediaAdmissionError struct {
	error
	Reason string
	NodeID string
	TaskID string
}

func (e *MediaAdmissionError) Unwrap() error {
	return e.error
}

func NewMediaAdmissionError(reason, nodeID, taskID string, cause error) *MediaAdmissionError {
	return &MediaAdmissionError{error: cause, Reason: reason, NodeID: nodeID, TaskID: taskID}
}

type cloudAgentMediaAdmissionError = MediaAdmissionError

// Only these media input fields are used by failure guidance. Durable prepared
// media, authorization and submission state remain owned by the host.
type mediaFailureArgs struct {
	Mode             string `json:"mode"`
	StoryboardNodeID string `json:"storyboardNodeId"`
	StoryboardRowID  string `json:"storyboardRowId"`
}

type ReadLoopError struct {
	ToolName   string
	Count      int
	Budget     bool
	ReasonCode string
}
type cloudAgentReadLoopError = ReadLoopError

// A projection factory is bound to the active repository and authenticated user.
type ProjectionFactory func(*repository.Repository, string) *NodeFieldProjection

type CachedToolResult struct {
	Result          json.RawMessage `json:"result,omitempty"`
	Error           string          `json:"error,omitempty"`
	ArgumentError   bool            `json:"argumentError,omitempty"`
	Field           string          `json:"field,omitempty"`
	Issue           string          `json:"issue,omitempty"`
	InvalidRowIDs   []string        `json:"invalidRowIds,omitempty"`
	DuplicateRowIDs []string        `json:"duplicateRowIds,omitempty"`
	ReplayCount     int             `json:"replayCount,omitempty"`
}
