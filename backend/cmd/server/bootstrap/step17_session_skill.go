package bootstrap

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	agentpreset "yingce/backend/internal/agent/preset"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionpreset"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type step17SessionSkillStore struct{ repo *repository.Repository }

var _ sessionskill.Store = (*step17SessionSkillStore)(nil)
var _ sessionskill.Library = (*skills.Service)(nil)

func newStep17SessionSkill(repo *repository.Repository, library *skills.Service) (*sessionskill.Service, error) {
	if repo == nil || library == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return &sessionskill.Service{Store: &step17SessionSkillStore{repo: repo}, Library: library, Usage: &step17SessionUsageStore{repo: repo}}, nil
}

func (s *step17SessionSkillStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
func (s *step17SessionSkillStore) EnabledAgentSkillDefaults() ([]model.AgentSkillDefault, error) {
	return s.repo.EnabledAgentSkillDefaults()
}
func (s *step17SessionSkillStore) SkillVersion(id string) (*model.SkillVersion, error) {
	return s.repo.SkillVersion(id)
}
func (s *step17SessionSkillStore) Skill(id string) (*model.Skill, error) { return s.repo.Skill(id) }
func (s *step17SessionSkillStore) SkillFiles(id string) ([]model.SkillFile, error) {
	return s.repo.SkillFiles(id)
}
func (s *step17SessionSkillStore) AgentConversationSkills(id string) ([]model.AgentConversationSkill, error) {
	return s.repo.AgentConversationSkills(id)
}

func cloudAgentToolNameSet(req CloudAgentRequest) map[string]bool {
	names := make(map[string]bool)
	for _, tool := range compileCloudAgentToolsForRuntime(req, cloudAgentSkillRuntimeNative) {
		function, _ := tool["function"].(map[string]any)
		if name, _ := function["name"].(string); name != "" {
			names[name] = true
		}
	}
	return names
}

type cloudAgentPresetCompiler struct {
	visionEnabled func(agentruntime.CloudAgentRequest) bool
}

func (cloudAgentPresetCompiler) SupportedTools() []string { return CloudAgentSupportedToolNames() }
func (cloudAgentPresetCompiler) CompiledTools(req agentruntime.CloudAgentRequest) []string {
	names := cloudAgentToolNameSet(req)
	result := make([]string, 0, len(names))
	for _, name := range CloudAgentSupportedToolNames() {
		if names[name] {
			result = append(result, name)
		}
	}
	return result
}
func (p cloudAgentPresetCompiler) VisionEnabled(req agentruntime.CloudAgentRequest) bool {
	return p.visionEnabled != nil && p.visionEnabled(req)
}

type cloudAgentPresetPrograms struct{}

func (cloudAgentPresetPrograms) AppendCommand(source, command string) (string, error) {
	return cloudAgentPrewarmProgramAppendCommand(source, command)
}
func (s *Host) sessionPresetEngine() *sessionpreset.Engine {
	var files sessionpreset.Files
	if s != nil && s.AgentSessionSkills != nil {
		files = s.AgentSessionSkills
	}
	return &sessionpreset.Engine{Files: files, Tools: cloudAgentPresetCompiler{visionEnabled: s.cloudAgentVisionEnabled}, Programs: cloudAgentPresetPrograms{}}
}
func sessionPresetSnapshots(snapshots []cloudAgentSkill) ([]sessionskill.Snapshot, error) {
	raw, err := json.Marshal(snapshots)
	if err != nil {
		return nil, err
	}
	var result []sessionskill.Snapshot
	err = json.Unmarshal(raw, &result)
	return result, err
}

type sessionPresetNoFiles struct{}

func (sessionPresetNoFiles) FrozenFile(string, sessionskill.Snapshot, string) (*skills.SkillPackageFileContent, error) {
	return nil, sessionpreset.ErrUnavailable
}

func (s *Host) cloudAgentApplyPreset(userID string, req *CloudAgentRequest, lookupSkills []cloudAgentSkill, firstRun bool) error {
	projected, err := sessionPresetSnapshots(lookupSkills)
	if err != nil {
		return err
	}
	return s.sessionPresetEngine().ApplyPreset(userID, req, projected, firstRun)
}
func (s *Host) cloudAgentNarrowMainSessionTools(req *CloudAgentRequest) error {
	return s.sessionPresetEngine().NarrowMainSessionTools(req)
}

type cloudAgentPresetFreezeFacts struct {
	userID, parentID string
	request          CloudAgentRequest
	skillSnapshots   []cloudAgentSkill
	scopeSnapshots   []cloudAgentSkill
	businessTools    []string
}

func (s *Host) cloudAgentPresetFreeze(facts cloudAgentPresetFreezeFacts) ([]cloudAgentSkill, []string, error) {
	current, err := sessionPresetSnapshots(facts.skillSnapshots)
	if err != nil {
		return nil, nil, err
	}
	var extra []sessionskill.Snapshot
	if len(facts.scopeSnapshots) > 0 {
		extra, err = sessionPresetSnapshots(facts.scopeSnapshots)
		if err != nil {
			return nil, nil, err
		}
	}
	frozen, err := s.sessionPresetEngine().Freeze(s.AgentSessionSkills, facts.userID, facts.parentID, &facts.request, current, extra)
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return nil, nil, err
	}
	var snapshots []cloudAgentSkill
	if err := json.Unmarshal(raw, &snapshots); err != nil {
		return nil, nil, err
	}
	return snapshots, cloudAgentPresetTrimBusinessTools(facts.businessTools, facts.request), nil
}

func validateCloudAgentDeclaredTools(req *CloudAgentRequest) (map[string]bool, error) {
	engine := &sessionpreset.Engine{Files: sessionPresetNoFiles{}, Tools: cloudAgentPresetCompiler{}, Programs: cloudAgentPresetPrograms{}}
	names, err := engine.ValidateDeclared(req)
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(names))
	for _, name := range names {
		result[name] = true
	}
	return result, nil
}
func cloudAgentPresetContains(names []string, want string) bool {
	return agentpreset.Contains(names, want)
}
func cloudAgentRetiredToolName(name string) bool {
	switch name {
	case "spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent", "skill_read_file", "skill_search", "generate_media_batch":
		return true
	}
	return false
}
func cloudAgentPresetDropRetiredTools(declared []string) (active, dropped []string) {
	return agentpreset.DropRetired(declared, cloudAgentRetiredToolName)
}
func cloudAgentPresetTrimBusinessTools(tools []string, req CloudAgentRequest) []string {
	if len(req.PresetTools) == 0 && req.TaskProfile == "" && req.PresetNote == "" {
		return tools
	}
	return agentpreset.FilterTools(tools, req.PresetTools, []string{cloudAgentCanvasToolName, "canvas_get_state", "canvas_list_node_types"})
}
