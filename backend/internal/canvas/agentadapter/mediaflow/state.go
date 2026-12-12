package mediaflow

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"yingce/backend/internal/agent/checkpointpatch"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/logicalmodel"
)

type Args struct {
	Mode                       string                      `json:"mode"`
	Prompt                     string                      `json:"prompt"`
	NodeID                     string                      `json:"nodeId"`
	Title                      string                      `json:"title"`
	Intent                     string                      `json:"intent,omitempty"`
	SelectionID                string                      `json:"selectionId"`
	ChannelModelID             string                      `json:"channelModelId,omitempty"`
	LogicalModelID             string                      `json:"logicalModelId"`
	ChannelID                  string                      `json:"channelId"`
	ChannelModelKey            string                      `json:"channelModelKey"`
	Size                       string                      `json:"size"`
	Quality                    string                      `json:"quality"`
	ImageResolution            string                      `json:"imageResolution,omitempty"`
	ImageParameters            string                      `json:"imageParameters,omitempty"`
	Duration                   int                         `json:"durationSeconds"`
	VideoGenerateAudio         *bool                       `json:"videoGenerateAudio,omitempty"`
	VideoWatermark             *bool                       `json:"videoWatermark,omitempty"`
	VideoArkPrivateAssetUpload *bool                       `json:"videoArkPrivateAssetUpload,omitempty"`
	VideoStartFrameNodeID      string                      `json:"videoStartFrameNodeId,omitempty"`
	VideoEndFrameNodeID        string                      `json:"videoEndFrameNodeId,omitempty"`
	SnapshotHash               string                      `json:"snapshotHash"`
	SourceNodeID               string                      `json:"sourceNodeId"`
	ReferenceNodeIDs           []string                    `json:"referenceNodeIds"`
	ReferenceTransientIDs      []string                    `json:"referenceTransientIds,omitempty"`
	StoryboardNodeID           string                      `json:"storyboardNodeId,omitempty"`
	StoryboardRowID            string                      `json:"storyboardRowId,omitempty"`
	ResolvedBindings           []contract.ReferenceBinding `json:"-"`
	DraftRunID                 string                      `json:"-"`
	Prepared                   *Prepared                   `json:"-"`
	Characters                 []Character                 `json:"-"`
}
type Selection struct {
	ChannelModelID  string `json:"m,omitempty"`
	LogicalModelID  string `json:"-"`
	ChannelID       string `json:"-"`
	ChannelModelKey string `json:"-"`
}
type Prepared struct {
	Version            int                       `json:"version"`
	Hash               string                    `json:"hash"`
	GenerationID       string                    `json:"generationId"`
	DependencyHash     string                    `json:"dependencyHash"`
	ResolvedHash       string                    `json:"resolvedHash"`
	QuoteHash          string                    `json:"quoteHash"`
	Quote              quote                     `json:"quote"`
	PinnedRoute        *logicalmodel.PinnedRoute `json:"pinnedRoute,omitempty"`
	Selection          json.RawMessage           `json:"selection,omitempty"`
	Input              json.RawMessage           `json:"input,omitempty"`
	ResourceSignatures json.RawMessage           `json:"resourceSignatures,omitempty"`
	CharacterVersions  json.RawMessage           `json:"characterVersions,omitempty"`
}
type quote struct {
	ID                 string    `json:"id"`
	AmountMicrocredits int64     `json:"amountMicrocredits"`
	BillingMode        string    `json:"billingMode"`
	PriceVersion       int64     `json:"priceVersion"`
	PriceTierID        string    `json:"priceTierId,omitempty"`
	PriceTierVersion   int64     `json:"priceTierVersion"`
	ExpiresAt          time.Time `json:"expiresAt"`
}
type Plan struct {
	Args                Args
	CallID              string
	TransientReferences json.RawMessage
	CurrentTitle        string    `json:"currentTitle,omitempty"`
	CurrentVersion      string    `json:"currentVersion,omitempty"`
	Consumers           []string  `json:"consumers,omitempty"`
	Prepared            *Prepared `json:"-"`
}
type approval struct {
	Prepared  *Prepared       `json:"prepared,omitempty"`
	ModelName string          `json:"modelName,omitempty"`
	ID        string          `json:"approvalId"`
	Call      Call            `json:"call"`
	CallHash  string          `json:"callHash,omitempty"`
	Preview   json.RawMessage `json:"preview"`
	Decision  string          `json:"decision,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	QuoteHash string          `json:"quoteHash,omitempty"`
}
type budget struct {
	MaxGenerationTasks int     `json:"maxGenerationTasks"`
	MaxVideoSeconds    int     `json:"maxVideoSeconds"`
	MaxCredits         float64 `json:"maxCredits"`
}

// mediaState is an operation-local projection. It deliberately excludes the
// canonical request, read ledger/cache, workspace, plan and general runtime.
// Only changed media keys are serialized back through checkpointpatch.
type mediaState struct {
	MediaBatch                 *batch                      `json:"mediaBatch,omitempty"`
	PendingGenerations         []pendingGeneration         `json:"pendingGenerations,omitempty"`
	TaskIDs                    []string                    `json:"taskIds"`
	Generations                int                         `json:"generations"`
	VideoSeconds               int                         `json:"videoSeconds"`
	Approval                   *approval                   `json:"approval,omitempty"`
	AutoPreparedMedia          *Prepared                   `json:"autoPreparedMedia,omitempty"`
	AutoPreparedCallHash       string                      `json:"autoPreparedCallHash,omitempty"`
	MediaTaskID                string                      `json:"mediaTaskId,omitempty"`
	TransientReferences        json.RawMessage             `json:"transientReferences,omitempty"`
	ImageInspectCounts         map[string]int              `json:"imageInspectCounts,omitempty"`
	ImageObservations          map[string]imageObservation `json:"imageObservations,omitempty"`
	ImageObservationSignatures map[string]string           `json:"imageObservationSignatures,omitempty"`
	PendingImageObservations   []string                    `json:"pendingImageObservations,omitempty"`
	ImageInspectionReads       map[string]int              `json:"imageInspectionReads,omitempty"`
	DeliveredImageSHAs         map[string]string           `json:"deliveredImageSHAs,omitempty"`
	DeliveredImageComparisons  map[string]string           `json:"deliveredImageComparisons,omitempty"`
	ImageInspectCalls          int                         `json:"imageInspectCalls,omitempty"`
	PendingImageInspections    []imageInspection           `json:"pendingImageInspections,omitempty"`
	VisionBatchBudget          visionBudget                `json:"visionBatchBudget,omitempty"`
	// Read-only facts are not part of ownedFields and cannot overwrite request.
	VisionRequestTail    bool                           `json:"visionRequestTail,omitempty"`
	Request              agentruntime.CloudAgentRequest `json:"request"`
	ActiveTaskID         string                         `json:"activeTaskId"`
	Calls                []Call                         `json:"calls"`
	CallIndex            int                            `json:"callIndex"`
	PiToolBatchTaskID    string                         `json:"piToolBatchTaskId,omitempty"`
	LastStepTaskID       string                         `json:"lastStepTaskId,omitempty"`
	Step                 int                            `json:"step"`
	AgentImagesInContext int                            `json:"agentImagesInContext,omitempty"`
	base                 json.RawMessage
	initial              json.RawMessage
	events               []Event
	receipts             []Receipt
	resume               bool
	invalidate           bool
	encodingError        error
	dispatchChanges      []checkpointpatch.Change
}

var ownedFields = []string{
	"mediaBatch", "pendingGenerations", "taskIds", "generations", "videoSeconds",
	"approval", "autoPreparedMedia", "autoPreparedCallHash", "mediaTaskId", "transientReferences",
	"imageInspectCounts", "imageObservations", "imageObservationSignatures", "pendingImageObservations",
	"imageInspectionReads", "deliveredImageSHAs", "deliveredImageComparisons", "imageInspectCalls",
	"pendingImageInspections", "visionBatchBudget", "agentImagesInContext",
}

func decodeState(raw json.RawMessage) (*mediaState, error) {
	var s mediaState
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	s.base = append(json.RawMessage(nil), raw...)
	initial, err := json.Marshal(&s)
	if err != nil {
		return nil, err
	}
	s.initial = initial
	return &s, nil
}
func (s *mediaState) commit() (Commit, error) {
	if s.encodingError != nil {
		return Commit{}, s.encodingError
	}
	after, err := json.Marshal(s)
	if err != nil {
		return Commit{}, err
	}
	var source, beforeView, afterView map[string]json.RawMessage
	if err := json.Unmarshal(s.base, &source); err != nil {
		return Commit{}, err
	}
	if err := json.Unmarshal(s.initial, &beforeView); err != nil {
		return Commit{}, err
	}
	if err := json.Unmarshal(after, &afterView); err != nil {
		return Commit{}, err
	}
	c := Commit{Events: s.events, Receipts: s.receipts, Resume: s.resume, InvalidateCanvasRead: s.invalidate}
	c.Changes = append(c.Changes, s.dispatchChanges...)
	for _, key := range ownedFields {
		if reflect.DeepEqual(beforeView[key], afterView[key]) {
			continue
		}
		c.Changes = append(c.Changes, checkpointpatch.Change{Path: []string{key}, Before: source[key], After: afterView[key]})
	}
	return c, nil
}
func (s *mediaState) event(_ string, kind string, payload map[string]any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		s.encodingError = err
		return
	}
	s.events = append(s.events, Event{Kind: kind, Payload: raw})
}
func (s *mediaState) receipt(call Call, result any, err error) {
	raw, encodeErr := json.Marshal(result)
	if encodeErr != nil {
		s.encodingError = encodeErr
		return
	}
	s.receipts = append(s.receipts, Receipt{Call: call, Result: raw, Cause: err})
}
func save(tx Transaction, state *mediaState) error {
	c, err := state.commit()
	if err != nil {
		return err
	}
	return tx.Commit(c)
}
func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func rawJSON(value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	return raw, err
}
func object(raw json.RawMessage) (map[string]any, error) {
	var value map[string]any
	err := json.Unmarshal(raw, &value)
	return value, err
}
func text(value any) string {
	v := strings.TrimSpace(fmt.Sprint(value))
	if v == "<nil>" {
		return ""
	}
	return v
}
func objects(value any) []map[string]any {
	if v, ok := value.([]map[string]any); ok {
		return v
	}
	var result []map[string]any
	if values, ok := value.([]any); ok {
		for _, value := range values {
			if v, ok := value.(map[string]any); ok {
				result = append(result, v)
			}
		}
	}
	return result
}
func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
