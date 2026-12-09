package sessionpreset

import (
	"strings"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/skills"
)

func mergeLookup(current, extra []sessionskill.Snapshot) []sessionskill.Snapshot {
	result := append([]sessionskill.Snapshot(nil), current...)
	for _, snapshot := range extra {
		found := false
		for _, item := range result {
			if item.ID == snapshot.ID {
				found = true
				break
			}
		}
		if !found {
			result = append(result, snapshot)
		}
	}
	return result
}
func mountSources(current, lookup []sessionskill.Snapshot, ids []string) ([]sessionskill.Snapshot, bool, error) {
	result := append([]sessionskill.Snapshot(nil), current...)
	appended := false
	for _, id := range ids {
		found := false
		for _, item := range result {
			if item.ID == id {
				found = true
				break
			}
		}
		if found {
			continue
		}
		for _, item := range lookup {
			if item.ID == id {
				result = append(result, item)
				found = true
				appended = true
				break
			}
		}
		if !found {
			return nil, false, kernel.BadAuthRequest("配方来源技能不在本轮授权快照中：" + id)
		}
	}
	return result, appended, nil
}
func selections(snapshots []sessionskill.Snapshot) []skills.SkillSelectionItem {
	result := make([]skills.SkillSelectionItem, 0, len(snapshots))
	for _, item := range snapshots {
		result = append(result, skills.SkillSelectionItem{SkillID: item.ID, VersionID: item.VersionID, ContentHash: item.Hash, Source: item.Source})
	}
	return result
}

// Freeze runs recipe resolution then validates newly mounted source versions
// through the same immutable package and aggregate capacity authority.
func (e *Engine) Freeze(skillsPort *sessionskill.Service, userID, parentID string, req *runtime.CloudAgentRequest, current, extra []sessionskill.Snapshot) ([]sessionskill.Snapshot, error) {
	if err := e.available(); err != nil {
		return nil, err
	}
	if req == nil || skillsPort == nil {
		return nil, ErrUnavailable
	}
	lookup := mergeLookup(current, extra)
	if strings.TrimSpace(req.TaskProfile) == "" {
		if err := e.ApplyMainSessionPreset(userID, req, parentID, current); err != nil {
			return nil, err
		}
	} else if len(req.PresetTools) == 0 && req.PresetNote == "" {
		if err := e.ApplyPreset(userID, req, lookup, parentID == ""); err != nil {
			return nil, err
		}
	}
	result, appended, err := mountSources(current, lookup, req.PresetSkills)
	if err != nil {
		return nil, err
	}
	if appended {
		result, err = skillsPort.Freeze(userID, selections(result))
		if err != nil {
			return nil, err
		}
	}
	if _, err := e.ValidateDeclared(req); err != nil {
		return nil, err
	}
	return result, nil
}

func (e *Engine) MountSources(skillsPort *sessionskill.Service, userID string, current, lookup []sessionskill.Snapshot, ids []string) ([]sessionskill.Snapshot, error) {
	if skillsPort == nil {
		return nil, ErrUnavailable
	}
	result, appended, err := mountSources(current, lookup, ids)
	if err != nil || !appended {
		return result, err
	}
	return skillsPort.Freeze(userID, selections(result))
}
