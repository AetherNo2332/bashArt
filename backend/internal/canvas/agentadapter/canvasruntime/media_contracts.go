package canvasruntime

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
)

type MediaArgs[P any] struct {
	ImageResolution            string                      `json:"imageResolution,omitempty"`
	ImageParameters            string                      `json:"imageParameters,omitempty"`
	VideoWatermark             *bool                       `json:"videoWatermark,omitempty"`
	VideoArkPrivateAssetUpload *bool                       `json:"videoArkPrivateAssetUpload,omitempty"`
	VideoStartFrameNodeID      string                      `json:"videoStartFrameNodeId,omitempty"`
	VideoEndFrameNodeID        string                      `json:"videoEndFrameNodeId,omitempty"`
	Intent                     string                      `json:"intent,omitempty"`
	StoryboardNodeID           string                      `json:"storyboardNodeId,omitempty"`
	StoryboardRowID            string                      `json:"storyboardRowId,omitempty"`
	ResolvedBindings           []contract.ReferenceBinding `json:"-"`
	Prepared                   *P                          `json:"-"`
	DraftRunID                 string                      `json:"-"`
	CharacterVersions          map[string]string           `json:"-"`
	CharacterLabels            []string                    `json:"-"`
	Mode                       string                      `json:"mode"`
	Prompt                     string                      `json:"prompt"`
	SelectionID                string                      `json:"selectionId"`
	ChannelModelID             string                      `json:"channelModelId,omitempty"`
	LogicalModelID             string                      `json:"logicalModelId"`
	ChannelID                  string                      `json:"channelId"`
	ChannelModelKey            string                      `json:"channelModelKey"`
	Duration                   int                         `json:"durationSeconds"`
	Size                       string                      `json:"size"`
	Quality                    string                      `json:"quality"`
	VideoGenerateAudio         *bool                       `json:"videoGenerateAudio,omitempty"`
	SnapshotHash               string                      `json:"snapshotHash"`
	NodeID                     string                      `json:"nodeId"`
	Title                      string                      `json:"title"`
	SourceNodeID               string                      `json:"sourceNodeId"`
	ReferenceNodeIDs           []string                    `json:"referenceNodeIds"`
	ReferenceTransientIDs      []string                    `json:"referenceTransientIds,omitempty"`
}

const MediaQuoteLifetime = 30 * time.Minute

type MediaQuote struct {
	ID                 string    `json:"id"`
	AmountMicrocredits int64     `json:"amountMicrocredits"`
	BillingMode        string    `json:"billingMode"`
	PriceVersion       int64     `json:"priceVersion"`
	PriceTierID        string    `json:"priceTierId,omitempty"`
	PriceTierVersion   int64     `json:"priceTierVersion"`
	ExpiresAt          time.Time `json:"expiresAt"`
}

// Prepared inputs contain public resource selectors, never resolved credentials.
// Re-admission must reproduce the same execution and quote before committing.
type PreparedMedia[R any, S any, I any] struct {
	Version            int               `json:"version"`
	Hash               string            `json:"hash"`
	GenerationID       string            `json:"generationId"`
	DependencyHash     string            `json:"dependencyHash"`
	ResolvedHash       string            `json:"resolvedHash"`
	QuoteHash          string            `json:"quoteHash"`
	Quote              MediaQuote        `json:"quote"`
	PinnedRoute        *R                `json:"pinnedRoute,omitempty"`
	Selection          *S                `json:"selection,omitempty"`
	Input              I                 `json:"input,omitempty"`
	ResourceSignatures map[string]string `json:"resourceSignatures,omitempty"`
	CharacterVersions  map[string]string `json:"characterVersions,omitempty"`
}

type MediaDependencyInput = MediaArgs[struct{}]
type MediaCharacterHost = projectagent.Host
type mediaAssetPlan struct {
	Canvas             *model.CanvasProject
	Document           map[string]any
	BeforeJSON         string
	BeforeSnapshotHash string
	Preview            agentadapter.MutationPreview
}
type MediaAssetPlan struct {
	Canvas             json.RawMessage
	Document           json.RawMessage
	BeforeJSON         string
	BeforeSnapshotHash string
	Preview            agentadapter.MutationPreview
}

type MediaAssetScope struct {
	CanvasID string
	Isolated bool
}
type MediaPreviewInput struct {
	Intent string
	NodeID string
}
type MediaPreview struct {
	CurrentTitle   string
	CurrentVersion string
	Consumers      []string
}

func (p *PreparedMedia[R, S, I]) PublicView() *PreparedMedia[R, S, I] {
	if p == nil {
		return nil
	}
	copy := *p
	var zero I
	copy.Input = zero
	copy.ResourceSignatures = nil
	copy.PinnedRoute = nil
	copy.Selection = nil
	return &copy
}
