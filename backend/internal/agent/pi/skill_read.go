package pi

import (
	"fmt"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
)

type SkillFileRequest struct {
	NativeName string
	Path       string
	Offset     int
	Limit      int
}
type SkillReadPage struct {
	agentruntime.ReadBudget
	NativeName  string `json:"nativeName"`
	SkillID     string `json:"skillId"`
	VersionID   string `json:"versionId"`
	ContentHash string `json:"contentHash"`
	SHA256      string `json:"sha256"`
	IsEntry     bool   `json:"isEntry"`
	Path        string `json:"path"`
	Offset      int    `json:"offset"`
	Limit       int    `json:"limit"`
	Content     string `json:"content"`
	HasMore     bool   `json:"hasMore"`
	TotalRunes  int    `json:"totalRunes"`
}
type FrozenSkillFile struct {
	Content string
	SHA256  string
	Size    int64
	Binary  bool
}
type SkillReadPort interface {
	Authorize() error
	Selections() []agentskill.NativeSelection
	Charge(agentskill.NativeSelection, string, SkillFileRequest) error
	Read(agentskill.NativeSelection, string) (FrozenSkillFile, error)
	Budget() agentruntime.ReadBudget
}

func SkillFile(port SkillReadPort, native bool, enabled bool, request SkillFileRequest) (*SkillReadPage, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	if !native {
		return nil, kernel.Forbidden("该运行使用旧版 Skill 工具")
	}
	if !enabled {
		return nil, kernel.Forbidden("本轮未启用 Skill 读取")
	}
	if err := port.Authorize(); err != nil {
		return nil, err
	}
	path, err := agentskill.NormalizeReadPath(request.Path)
	if err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	if request.Offset < 0 || request.Limit < 0 || request.Limit > agentskill.ReadMaxRunes {
		return nil, kernel.BadAuthRequest("Skill read range is invalid")
	}
	selection, listed, err := SkillFileTarget(port.Selections(), request.NativeName, path)
	if err != nil {
		return nil, err
	}
	if err := port.Charge(selection, path, request); err != nil {
		return nil, err
	}
	file, err := port.Read(selection, path)
	if err != nil {
		return nil, err
	}
	if file.Binary {
		return nil, kernel.BadAuthRequest("Only text Skill files can be read")
	}
	if file.SHA256 != listed.SHA256 || file.Size != listed.Size {
		return nil, kernel.Forbidden("Skill file differs from the frozen snapshot")
	}
	return MakeSkillReadPage(selection, path, file, request, port.Budget())
}
func SkillFileTarget(skills []agentskill.NativeSelection, nativeName, path string) (agentskill.NativeSelection, agentskill.NativeFile, error) {
	for _, skill := range skills {
		if skill.NativeName != nativeName {
			continue
		}
		if path != agentskill.EntryPath && !agentskill.IsTextPath(path) {
			return skill, agentskill.NativeFile{}, kernel.BadAuthRequest("Only text Skill files can be read")
		}
		for _, file := range skill.NativeFiles {
			if file.Path == path && file.Text {
				return skill, file, nil
			}
		}
		return skill, agentskill.NativeFile{}, kernel.Forbidden("Skill file is not listed for this run")
	}
	return agentskill.NativeSelection{}, agentskill.NativeFile{}, kernel.Forbidden("Skill is not enabled for this run")
}
func MakeSkillReadPage(skill agentskill.NativeSelection, path string, file FrozenSkillFile, request SkillFileRequest, budget agentruntime.ReadBudget) (*SkillReadPage, error) {
	content := file.Content
	var err error
	name := kernel.FirstNonEmpty(skill.NativeName, agentskill.NativeName(skill.ID))
	entry := path == agentskill.EntryPath
	if entry {
		content, err = agentskill.NormalizeEntry(name, skill.Name, skill.Description, content)
		if err != nil {
			return nil, err
		}
	}
	page, err := agentskill.ReadPage(content, request.Offset, request.Limit)
	if err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	digest := file.SHA256
	if entry {
		digest, _, err = agentskill.EntryDigest(name, skill.Name, skill.Description, file.Content)
		if err != nil {
			return nil, err
		}
	}
	return &SkillReadPage{ReadBudget: budget, NativeName: skill.NativeName, SkillID: skill.ID, VersionID: kernel.FirstNonEmpty(skill.VersionID, skill.Version), ContentHash: skill.Hash, SHA256: digest, IsEntry: entry, Path: path, Offset: page.Offset, Limit: page.Limit, Content: page.Content, HasMore: page.HasMore, TotalRunes: page.TotalRunes}, nil
}
func SkillReadBudgetKey(taskID, nativeName, path string, request SkillFileRequest) string {
	return fmt.Sprintf("%s:%s:%s:%d:%d", taskID, nativeName, path, request.Offset, request.Limit)
}

// ChargeSkillRead runs persistence exactly once after updating the owned budget.
type SkillBudgetPort interface {
	Limits() error
	Seen(string) bool
	Exhausted() error
	Charge(string)
	Save() error
}

func ChargeSkillRead(port SkillBudgetPort, key string) error {
	if missingPort(port) {
		return ErrRuntimeUnavailable
	}
	if err := port.Limits(); err != nil {
		return err
	}
	if port.Seen(key) {
		return nil
	}
	if err := port.Exhausted(); err != nil {
		return err
	}
	port.Charge(key)
	return port.Save()
}
