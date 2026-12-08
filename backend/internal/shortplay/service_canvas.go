package shortplay

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 集画布：每集建档时分配 canvasId，第一次进入时按需建出画布行。
// 画布写入合同（commands / revision / principal）由 CanvasCommitter 实现，
// 本包只负责归属判定与初始文档形状。

const (
	StoryInputWidth  = 420
	StoryInputHeight = 260
	StoryInputX      = 80
	StoryInputY      = 120
)

// EnsureEpisodeCanvas 建出（或读取已有的）某集画布；created=false 表示早就存在。
func (s *Service) EnsureEpisodeCanvas(userID, idOrProject, episodeID string) (EnsureCanvasResult, error) {
	if err := s.runtimeAvailable(); err != nil {
		return EnsureCanvasResult{}, err
	}
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return EnsureCanvasResult{}, err
	}
	episode, err := s.store.ShortplayEpisodeByID(owner.ID, strings.TrimSpace(episodeID))
	if errors.Is(err, ErrNotFound) {
		return EnsureCanvasResult{}, notFound("集不存在")
	}
	if err != nil {
		return EnsureCanvasResult{}, err
	}
	if strings.TrimSpace(episode.CanvasID) == "" {
		return EnsureCanvasResult{}, &ConflictError{Message: "这一集没有分配画布地址，请重新建档"}
	}
	if _, err := s.store.CanvasProjectForUser(userID, episode.CanvasID); err == nil {
		return EnsureCanvasResult{CanvasID: episode.CanvasID, Created: false}, nil
	} else if !errors.Is(err, ErrNotFound) {
		return EnsureCanvasResult{}, err
	}
	created, err := s.runtime.Canvas().CreateEpisodeCanvas(userID, owner, episode)
	if err != nil {
		return EnsureCanvasResult{}, err
	}
	return EnsureCanvasResult{CanvasID: episode.CanvasID, Created: created}, nil
}

// ByCanvas 按画布反查集归属；found=false 表示自由画布。
func (s *Service) ByCanvas(userID, canvasID string) (CanvasBinding, bool, error) {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return CanvasBinding{}, false, nil
	}
	canvas, err := s.store.CanvasProjectForUser(userID, canvasID)
	if errors.Is(err, ErrNotFound) {
		return CanvasBinding{}, false, nil
	}
	if err != nil {
		return CanvasBinding{}, false, err
	}
	if strings.TrimSpace(canvas.ProjectID) == "" {
		return CanvasBinding{}, false, nil
	}
	owner, err := s.store.ShortplayByProject(canvas.ProjectID)
	if errors.Is(err, ErrNotFound) {
		return CanvasBinding{}, false, nil
	}
	if err != nil {
		return CanvasBinding{}, false, err
	}
	if owner.UserID != userID {
		return CanvasBinding{}, false, nil
	}
	episode, err := s.store.ShortplayEpisodeByCanvas(canvasID)
	if errors.Is(err, ErrNotFound) {
		return CanvasBinding{}, false, nil
	}
	if err != nil {
		return CanvasBinding{}, false, err
	}
	if episode.ShortplayID != owner.ID {
		return CanvasBinding{}, false, nil
	}
	return CanvasBinding{
		ShortplayID: owner.ID, ProjectID: owner.ProjectID,
		EpisodeID: episode.ID, EpisodeNumber: episode.Number, EpisodeTitle: episode.Title,
	}, true, nil
}

// EpisodeCanvasPayloadJSON 是集画布的初始文档：一个「故事输入」文本节点。
// 键集合对齐前端 CanvasProject 的必填字段；connections 不持久化。
func EpisodeCanvasPayloadJSON(nodeID, title, scriptText string, now time.Time) string {
	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	node := canvasNode{
		ID: nodeID, Type: "text", Title: title, CreatedAt: stamp, UpdatedAt: stamp,
		Position: canvasPosition{X: StoryInputX, Y: StoryInputY},
		Width:    StoryInputWidth, Height: StoryInputHeight,
		Metadata: storyInputMetadata{
			Content: scriptText, Status: "idle", FontSize: 14,
			WorkflowKind: "story_input", WorkflowTitle: "故事输入", WorkflowDescription: "题材、角色、冲突和结局方向",
		},
	}
	payload := canvasPayload{
		Nodes:                  []canvasNode{node},
		Connections:            []any{},
		ChatSessions:           []any{},
		Appearance:             defaultAppearance(),
		BackgroundMode:         "dots",
		ShowImageInfo:          false,
		PrevisScenes:           []any{},
		ReferenceFieldsVersion: 1,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return `{"nodes":[],"connections":[],"chatSessions":[],"backgroundMode":"dots","showImageInfo":false,"previsScenes":[],"referenceFieldsVersion":1}`
	}
	return string(raw)
}

type canvasPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type storyInputMetadata struct {
	Content             string `json:"content"`
	Status              string `json:"status"`
	FontSize            int    `json:"fontSize"`
	WorkflowKind        string `json:"workflowKind"`
	WorkflowTitle       string `json:"workflowTitle"`
	WorkflowDescription string `json:"workflowDescription"`
}

type canvasNode struct {
	ID        string             `json:"id"`
	Type      string             `json:"type"`
	Title     string             `json:"title"`
	CreatedAt string             `json:"createdAt"`
	UpdatedAt string             `json:"updatedAt"`
	Position  canvasPosition     `json:"position"`
	Width     int                `json:"width"`
	Height    int                `json:"height"`
	Metadata  storyInputMetadata `json:"metadata"`
}

type canvasPayload struct {
	Nodes                  []canvasNode   `json:"nodes"`
	Connections            []any          `json:"connections"`
	ChatSessions           []any          `json:"chatSessions"`
	ActiveChatID           *string        `json:"activeChatId"`
	Appearance             map[string]any `json:"appearance"`
	BackgroundMode         string         `json:"backgroundMode"`
	ShowImageInfo          bool           `json:"showImageInfo"`
	PrevisScenes           []any          `json:"previsScenes"`
	ReferenceFieldsVersion int            `json:"referenceFieldsVersion"`
}

func defaultAppearance() map[string]any {
	preset := map[string]any{
		"id": "light",
		"values": map[string]any{
			"baseTheme": "light", "backgroundColor": "#F0F0F0", "backgroundBrightness": 0,
			"gridColor": "#000000", "gridOpacity": 23,
		},
	}
	return map[string]any{
		"mode":        "preset",
		"preset":      preset,
		"themeMemory": map[string]any{"light": map[string]any{"mode": "preset", "preset": preset}},
	}
}

// CanvasProjectForUser 供 app 画布提交实现做归属校验。
func (s *Service) CanvasProjectForUser(userID, canvasID string) (*model.CanvasProject, error) {
	return s.store.CanvasProjectForUser(userID, canvasID)
}
