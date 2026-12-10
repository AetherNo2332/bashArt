package runops

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type PendingDirectorPreview struct {
	RunID          string    `json:"runId"`
	ConversationID string    `json:"conversationId"`
	CanvasID       string    `json:"canvasId"`
	Title          string    `json:"title,omitempty"`
	NodeID         string    `json:"nodeId,omitempty"`
	SceneID        string    `json:"sceneId"`
	ShotID         string    `json:"shotId,omitempty"`
	RequestID      string    `json:"requestId"`
	Duration       float64   `json:"duration"`
	FPS            int       `json:"fps"`
	Deadline       time.Time `json:"deadline"`
}
type PendingDirectorPage struct {
	Items []PendingDirectorPreview `json:"items"`
}
type PendingDirectorRun struct {
	ID, ConversationID, CanvasID, Title, ScopeType, AgentDefinitionID, Status, WaitKind, WaitID string
	Checkpoint                                                                                  json.RawMessage
}
type PendingDirectorReader interface {
	PendingDirectorRuns(userID string, limit int) ([]PendingDirectorRun, error)
}
type DirectorBindingAuthorizer interface {
	AuthorizeDirectorBinding(userID, canvasID, definitionID string) error
}

func PendingDirectorPreviews(reader PendingDirectorReader, authorizer DirectorBindingAuthorizer, userID string, now time.Time) (*PendingDirectorPage, error) {
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if missing(reader) || missing(authorizer) {
		return nil, ErrUnavailable
	}
	runs, err := reader.PendingDirectorRuns(userID, 50)
	if err != nil {
		return nil, err
	}
	page := &PendingDirectorPage{Items: []PendingDirectorPreview{}}
	for _, run := range runs {
		if run.ScopeType != "canvas" || run.CanvasID == "" {
			continue
		}
		var view DirectorView
		if json.Unmarshal(run.Checkpoint, &view) != nil {
			continue
		}
		p := view.Preview
		if p == nil || run.WaitKind != canvasruntime.DirectorPreviewWaitKind || run.WaitID != p.RequestID || RunFinished(run.Status) || !now.UTC().Before(p.Deadline) {
			continue
		}
		if authorizer.AuthorizeDirectorBinding(userID, run.CanvasID, run.AgentDefinitionID) != nil {
			continue
		}
		conversationID := run.ConversationID
		if conversationID == "" {
			conversationID = run.ID
		}
		page.Items = append(page.Items, PendingDirectorPreview{RunID: run.ID, ConversationID: conversationID, CanvasID: p.CanvasID, Title: run.Title, NodeID: p.NodeID, SceneID: p.SceneID, ShotID: p.ShotID, RequestID: p.RequestID, Duration: p.Duration, FPS: p.FPS, Deadline: p.Deadline})
	}
	return page, nil
}
