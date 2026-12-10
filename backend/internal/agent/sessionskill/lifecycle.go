package sessionskill

import (
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

type MountOrigin struct {
	Run    *model.CloudAgentExecution
	Skills []Snapshot
}
type MountPorts struct {
	Read func(userID, runID string) (MountOrigin, error)
}

func ValidateDraftMount(ports MountPorts, userID, originID string, parent *model.CloudAgentExecution, current []Snapshot, request runtime.CloudAgentRequest) error {
	if request.SkillMountChange == nil {
		return nil
	}
	if parent == nil {
		return ErrUnavailable
	}
	if originID != "" && originID != parent.ID {
		if ports.Read == nil {
			return ErrUnavailable
		}
		origin, err := ports.Read(userID, originID)
		if err != nil {
			return err
		}
		if origin.Run == nil {
			return ErrUnavailable
		}
		if kernel.FirstNonEmpty(origin.Run.ConversationID, origin.Run.ID) != kernel.FirstNonEmpty(parent.ConversationID, parent.ID) {
			return kernel.BadAuthRequest("技能挂载变更不属于当前会话")
		}
		current = origin.Skills
	}
	return ValidateMount(current, request.SkillIDs, request.SkillMountChange)
}
func (s *Service) Isolated(userID, conversationID, parentID string, definition Definition, request runtime.CloudAgentRequest) ([]skills.SkillSelectionItem, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	if parentID == "" {
		selected, err := s.Defaults(definition)
		if err != nil {
			return nil, err
		}
		return s.LayerUser(userID, request.SkillIDs, selected)
	}
	selected, err := s.Existing(userID, conversationID, request.SkillIDs)
	if err != nil {
		return nil, err
	}
	return FilterIsolated(selected, definition, request.SkillMountChange)
}
func (s *Service) Resolve(userID, conversationID string, ids []string, newConversation bool) ([]Snapshot, error) {
	var selected []skills.SkillSelectionItem
	var err error
	if s == nil {
		return nil, ErrUnavailable
	}
	if newConversation {
		selected, err = s.NewSelection(userID, ids)
	} else {
		selected, err = s.Existing(userID, conversationID, ids)
	}
	if err != nil {
		return nil, err
	}
	return s.Freeze(userID, selected)
}
func (s *Service) NewSelection(userID string, ids []string) ([]skills.SkillSelectionItem, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	selected, err := s.Defaults(Definition{BusinessType: "canvas", DefaultSkillScopes: []string{"global", "canvas"}})
	if err != nil {
		return nil, err
	}
	return s.LayerUser(userID, ids, selected)
}
func SnapshotFromRows(id string, version *model.SkillVersion, files []model.SkillFile) (Snapshot, error) {
	items := make([]skills.SkillPackageFileItem, 0, len(files))
	for _, row := range files {
		items = append(items, skills.SkillPackageFileItem{Path: row.Path, SHA256: row.SHA256, Size: row.Size, MimeType: row.MimeType})
	}
	return snapshotFromFiles(id, version, items)
}
