package app

import "yingce/backend/internal/canvas/contract"

// 本文件保留 Agent 媒体参数的内部形状。模型目录查询与投影在
// cloud_agent_model_intent.go、cloud_agent_model_query.go 与
// cloud_agent_model_catalog_view.go：查询结果只暴露选择句柄、公开线路和有效规格。

type cloudAgentMediaArgs struct {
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
	Prepared                   *cloudAgentPreparedMedia    `json:"-"`
	DraftRunID                 string                      `json:"-"`
	CharacterVersions          map[string]string           `json:"-"`
	CharacterLabels            []string                    `json:"-"`
	Mode                       string                      `json:"mode"`
	Prompt                     string                      `json:"prompt"`
	SelectionID                string                      `json:"selectionId"`
	ServerResolved             bool                        `json:"_selectionResolved,omitempty"`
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
