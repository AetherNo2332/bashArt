package runops

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// NodePorts contains authenticated, transaction-bound reads. These interfaces
// never retain the owning Service or a replacement checkpoint.
type NodeIdentityPort interface {
	NodeSelectionReader
	VideoProfileReader
	VisionBudget(channelID, modelKey string) (VisionBudget, error)
	IssueNodeSelection(channelModelID string) (string, error)
	NodeRecordByKey(channelID, key string) (canvasruntime.NodeModelRecord, error)
	NodeMissing(error) bool
}
type NodeProjectionPort interface {
	ProjectionReader
	NodeDisplayName(token string) (string, error)
}
type NodeIdentityHost struct{ Port NodeIdentityPort }

func (h *NodeIdentityHost) LogicalVideoProfile(id string) (VideoProfile, error) {
	if h == nil || missing(h.Port) {
		return VideoProfile{}, ErrUnavailable
	}
	return h.Port.LogicalVideoProfile(id)
}
func (h *NodeIdentityHost) ChannelVideoProfile(channel, key string) (VideoProfile, error) {
	if h == nil || missing(h.Port) {
		return VideoProfile{}, ErrUnavailable
	}
	return h.Port.ChannelVideoProfile(channel, key)
}
func (h *NodeIdentityHost) VisionBudget(channel, key string) (VisionBudget, error) {
	if h == nil || missing(h.Port) {
		return VisionBudget{}, ErrUnavailable
	}
	return h.Port.VisionBudget(channel, key)
}

func (h *NodeIdentityHost) Resolve(token, mode string) (*canvasruntime.NodeModelRecord, error) {
	if h == nil || missing(h.Port) {
		return nil, canvasruntime.CloudAgentFieldError("model", "model_query_required", "节点选模缺少服务上下文，请重新查询模型")
	}
	return ResolveNodeModel(h.Port, token, mode)
}
func (h *NodeIdentityHost) IssueSelectionID(id string) (string, error) {
	if h == nil || missing(h.Port) {
		return "", ErrUnavailable
	}
	return h.Port.IssueNodeSelection(id)
}
func (h *NodeIdentityHost) ChannelModelByKey(channel, key string) (*canvasruntime.NodeModelRecord, error) {
	if h == nil || missing(h.Port) {
		return nil, canvasruntime.CloudAgentFieldError("model", "model_query_required", "节点选模缺少服务上下文，请重新查询模型")
	}
	record, err := h.Port.NodeRecordByKey(channel, key)
	if err != nil {
		return nil, err
	}
	return &record, nil
}
func (h *NodeIdentityHost) IsMissing(err error) bool {
	return h != nil && !missing(h.Port) && h.Port.NodeMissing(err)
}

type NodeProjectionHost struct {
	Port  NodeProjectionPort
	Cause error
}

func (h *NodeProjectionHost) ResolveCapability(selection canvasruntime.NodeModelSelection, mode string) (canvasruntime.NodeGenerationCapability, error) {
	if selection.Kind == "" {
		return json.Marshal(ProjectionCapability{})
	}
	if h == nil || missing(h.Port) {
		return nil, fmt.Errorf("模型能力解析服务不可用")
	}
	if h.Cause != nil {
		return nil, h.Cause
	}
	value, err := ResolveProjection(h.Port, selection, mode)
	if err != nil {
		return nil, err
	}
	// Keep the previous serialized capability spelling for the node consumer.
	return json.Marshal(value)
}
func (h *NodeProjectionHost) ModelDisplayName(token string) string {
	if h == nil || missing(h.Port) || h.Cause != nil || strings.TrimSpace(token) == "" {
		return ""
	}
	name, err := h.Port.NodeDisplayName(token)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}
func (h *NodeProjectionHost) ResolveImageParameterValues(parameters, values json.RawMessage) (json.RawMessage, error) {
	return ResolveImageParameterValues(parameters, values)
}
func (h *NodeProjectionHost) videoCapability(node json.RawMessage) (canvasruntime.VideoNodeCapability, error) {
	selection, err := ProjectionSelection(node)
	if err != nil {
		return canvasruntime.VideoNodeCapability{}, err
	}
	if selection.Kind == "" {
		return canvasruntime.VideoNodeCapability{}, nil
	}
	if h == nil || missing(h.Port) {
		return canvasruntime.VideoNodeCapability{}, fmt.Errorf("模型能力解析服务不可用")
	}
	if h.Cause != nil {
		return canvasruntime.VideoNodeCapability{}, h.Cause
	}
	var decoded map[string]any
	if err = json.Unmarshal(node, &decoded); err != nil {
		return canvasruntime.VideoNodeCapability{}, err
	}
	value, err := ResolveProjection(h.Port, selection, canvasruntime.CanvasNodeGenerationMode(decoded))
	if err != nil {
		return canvasruntime.VideoNodeCapability{}, err
	}
	if !value.Known || value.Mode != "video" {
		return canvasruntime.VideoNodeCapability{}, nil
	}
	return VideoCapabilityFromSpec(value.Spec, value.Defaults, value.Video)
}
func (h *NodeProjectionHost) VideoAspectRatioRead(node json.RawMessage, value string) (string, bool, error) {
	// Decode failures remain observable while unavailable capability on a valid
	// node retains the existing read-display degradation.
	if _, err := decodeNodeObject(node); err != nil {
		return "", false, err
	}
	capability, err := h.videoCapability(node)
	if err != nil {
		return "", false, nil
	}
	ratio, ok := VideoAspectRatioRead(capability, value)
	return ratio, ok, nil
}
func (h *NodeProjectionHost) VideoAspectRatioWrite(node json.RawMessage, width, height float64) (string, error) {
	if _, err := decodeNodeObject(node); err != nil {
		return "", err
	}
	capability, err := h.videoCapability(node)
	if err != nil {
		return "", err
	}
	return VideoAspectRatioWrite(capability, width, height)
}

var _ canvasruntime.NodeModelHost = (*NodeIdentityHost)(nil)
var _ canvasruntime.NodeProjectionHost = (*NodeProjectionHost)(nil)
