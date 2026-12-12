package workspace

import (
	"errors"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent workspace runtime unavailable")
var ErrNotFound = errors.New("Agent workspace object not found")

// Store owns account-filtered access and optimistic persistence. The adapter
// translates storage errors; this port exposes no database or business service.
type Store interface {
	RequireWorkspaceOwner(string, string) error
	AgentWorkspaceSnapshot(string, string) (*model.AgentWorkspaceSnapshot, error)
	UpdateWorkspace(string, string, int64, string, string) error
	AgentSharedPreferences(string) (model.AgentSharedPreferences, error)
	SaveAgentSharedPreferences(string, model.AgentSharedPreferences) (model.AgentSharedPreferences, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }
func (s *Service) Ready() error {
	if s == nil || nilWorkspacePort(s.store) {
		return ErrUnavailable
	}
	return nil
}

type View struct {
	WorkspaceID  string `json:"workspaceId"`
	CanvasID     string `json:"canvasId"`
	Revision     int64  `json:"revision"`
	AgentsMD     string `json:"agentsMd"`
	AgentsMDHash string `json:"agentsMdHash"`
}
type Snapshot = View

func (s *Service) SnapshotForUser(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(canvasID) == "" {
		return nil, kernel.BadAuthRequest("用户和画布 ID 不能为空")
	}
	if err := s.store.RequireWorkspaceOwner(userID, canvasID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NewAppError(404, "画布不存在")
		}
		return nil, err
	}
	row, err := s.store.AgentWorkspaceSnapshot(userID, canvasID)
	if err == nil && row == nil {
		return nil, ErrUnavailable
	}
	return row, err
}
func ViewOf(row *model.AgentWorkspaceSnapshot) *View {
	if row == nil {
		return nil
	}
	return &View{WorkspaceID: row.ID, CanvasID: row.CanvasID, Revision: row.Revision, AgentsMD: row.AgentsMD, AgentsMDHash: row.AgentsMDHash}
}
func (s *Service) GetAgentWorkspace(userID, canvasID string) (*View, error) {
	row, err := s.SnapshotForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	return ViewOf(row), nil
}
func (s *Service) UpdateAgentWorkspace(userID, canvasID string, revision int64, text string) (*View, error) {
	if err := ValidateDocument(revision, text); err != nil {
		return nil, kernel.BadAuthRequest("Workspace 文档须为 UTF-8，最大 64KB，revision 不得为负")
	}
	if _, err := s.SnapshotForUser(userID, canvasID); err != nil {
		return nil, err
	}
	if err := s.store.UpdateWorkspace(userID, canvasID, revision, text, DocumentHash(text)); err != nil {
		return nil, err
	}
	return s.GetAgentWorkspace(userID, canvasID)
}
func (s *Service) FreezeWorkspaceSnapshot(userID, canvasID string) (Snapshot, error) {
	row, err := s.SnapshotForUser(userID, canvasID)
	if err != nil {
		return Snapshot{}, err
	}
	return *ViewOf(row), nil
}
func SnapshotPrompt(snapshot *Snapshot) string {
	if snapshot == nil {
		return ""
	}
	return Prompt(snapshot.AgentsMD)
}
func (s *Service) AgentSharedPreferences(userID string) (model.AgentSharedPreferences, error) {
	if err := s.Ready(); err != nil {
		return model.AgentSharedPreferences{}, err
	}
	if err := ValidateOwner(userID); err != nil {
		return model.AgentSharedPreferences{}, kernel.Unauthorized("请先登录")
	}
	prefs, err := s.store.AgentSharedPreferences(userID)
	if errors.Is(err, ErrNotFound) {
		return model.AgentSharedPreferences{}, nil
	}
	return prefs, err
}
func (s *Service) UpdateAgentSharedPreferences(userID string, prefs model.AgentSharedPreferences) (model.AgentSharedPreferences, error) {
	if err := s.Ready(); err != nil {
		return model.AgentSharedPreferences{}, err
	}
	if err := ValidateOwner(userID); err != nil {
		return model.AgentSharedPreferences{}, kernel.Unauthorized("请先登录")
	}
	normalized, err := NormalizePreferences(Preferences{Language: prefs.Language, Tone: prefs.Tone, Verbosity: prefs.Verbosity, Format: prefs.Format, Revision: prefs.Revision})
	if err != nil {
		return model.AgentSharedPreferences{}, kernel.BadAuthRequest("共享偏好的语言、语气、详略、格式或 revision 无效")
	}
	prefs.Language, prefs.Tone, prefs.Verbosity, prefs.Format = normalized.Language, normalized.Tone, normalized.Verbosity, normalized.Format
	saved, err := s.store.SaveAgentSharedPreferences(userID, prefs)
	if errors.Is(err, ErrPreferencesConflict) {
		conflict := kernel.NewAppError(409, "共享偏好已在其他页面修改，请重新加载后保存")
		conflict.Reason = "agent_preferences_conflict"
		return model.AgentSharedPreferences{}, conflict
	}
	return saved, err
}
