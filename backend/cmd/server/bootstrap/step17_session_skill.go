package bootstrap

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"strings"
	"yingce/backend/internal/agent/pi"
	agentpreset "yingce/backend/internal/agent/preset"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionpreset"
	"yingce/backend/internal/agent/sessionskill"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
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

type PiSkillFileRequest = pi.SkillFileRequest

type piSkillReadHost struct {
	authorize  func() error
	selections func() []agentskill.NativeSelection
	charge     func(agentskill.NativeSelection, string, PiSkillFileRequest) error
	read       func(agentskill.NativeSelection, string) (pi.FrozenSkillFile, error)
	budget     func() agentruntime.ReadBudget
}

func (h piSkillReadHost) Authorize() error { return h.authorize() }
func (h piSkillReadHost) Selections() []agentskill.NativeSelection {
	return h.selections()
}
func (h piSkillReadHost) Charge(selection agentskill.NativeSelection, path string, request PiSkillFileRequest) error {
	return h.charge(selection, path, request)
}
func (h piSkillReadHost) Read(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
	return h.read(selection, path)
}
func (h piSkillReadHost) Budget() agentruntime.ReadBudget { return h.budget() }

func (s *Host) PiSkillFile(userID, runID, owner string, request PiSkillFileRequest) (*PiSkillReadPage, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	skillOf := func(selection agentskill.NativeSelection) cloudAgentSkill {
		for _, skill := range state.Skills {
			if skill.ID == selection.ID && skill.NativeName == selection.NativeName {
				return skill
			}
		}
		return cloudAgentSkill{}
	}
	return pi.SkillFile(piSkillReadHost{
		authorize: func() error { return s.authorizeRegisteredAgentRun(run, &state) },
		selections: func() []agentskill.NativeSelection {
			out := make([]agentskill.NativeSelection, 0, len(state.Skills))
			for _, skill := range state.Skills {
				out = append(out, nativeSkillSelection(skill))
			}
			return out
		},
		charge: func(selection agentskill.NativeSelection, path string, request PiSkillFileRequest) error {
			skill := skillOf(selection)
			return s.piChargeSkillReadBudget(run.UserID, run.ID, run, &state, &skill, path, request)
		},
		read: func(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
			file, err := s.cloudAgentFrozenSkillFile(run.UserID, skillOf(selection), path)
			if err != nil {
				return pi.FrozenSkillFile{}, err
			}
			return pi.FrozenSkillFile{Content: file.Content, SHA256: file.File.SHA256, Size: file.File.Size, Binary: file.Binary}, nil
		},
		budget: func() agentruntime.ReadBudget { return state.readBudget() },
	}, state.SkillRuntimeMode == cloudAgentSkillRuntimeNative, state.Capabilities == nil || state.Capabilities.SkillRead, request)
}

func (s *Host) piChargeSkillReadBudget(userID, runID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, skill *cloudAgentSkill, path string, request PiSkillFileRequest) error {
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return err
	}
	state.CallLimits = limits.CallLimits
	checkpoint, err := piStateCheckpoint(state)
	if err != nil {
		return err
	}
	key := pi.SkillReadBudgetKey(state.LastStepTaskID, skill.NativeName, path, request)
	next, charged, err := pi.ChargeSkillCheckpoint(checkpoint, key, state.callLimits().ReadCallsPerRun)
	if err != nil {
		if _, exhausted := err.(*pi.SkillReadBudgetExhausted); !exhausted {
			return err
		}
		budgetErr := &cloudAgentReadLoopError{ToolName: "read", Count: state.ReadToolCalls + 1, Budget: true}
		if err := s.failCloudAgent(run, state, budgetErr.Error()); err != nil {
			return err
		}
		return kernel.Forbidden(budgetErr.Error())
	}
	if !charged {
		return nil
	}
	if err := piAdoptCheckpoint(next, piCheckpointTarget("readToolCalls", &state.ReadToolCalls), piCheckpointTarget("nativeReadBudgetKeys", &state.NativeReadBudgetKeys)); err != nil {
		return err
	}
	return s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, state)
	})
}

type piSkillSnapshotHost struct {
	read func(agentskill.NativeSelection, string) (pi.FrozenSkillFile, error)
}

func (h piSkillSnapshotHost) Read(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
	return h.read(selection, path)
}

func (s *Host) piNativeSkillSnapshots(userID string, skills []cloudAgentSkill) ([]PiSkillSnapshot, error) {
	selections := make([]agentskill.NativeSelection, 0, len(skills))
	for _, skill := range skills {
		selections = append(selections, nativeSkillSelection(skill))
	}
	return pi.NativeSkillSnapshots(selections, piSkillSnapshotHost{read: func(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
		for _, skill := range skills {
			if skill.ID != selection.ID || skill.NativeName != selection.NativeName {
				continue
			}
			file, err := s.cloudAgentFrozenSkillFile(userID, skill, path)
			if err != nil {
				return pi.FrozenSkillFile{}, err
			}
			if file == nil {
				return pi.FrozenSkillFile{}, pi.ErrRuntimeUnavailable
			}
			return pi.FrozenSkillFile{Content: file.Content, SHA256: file.File.SHA256, Size: file.File.Size, Binary: file.Binary}, nil
		}
		return pi.FrozenSkillFile{}, pi.ErrRuntimeUnavailable
	}})
}

type cloudAgentSkill = sessionskill.FrozenSkill

const cloudAgentSkillEntryPath = agentskill.EntryPath

func (s *Host) cloudAgentSkills(userID string, ids []string) ([]cloudAgentSkill, error) {
	snapshots := []cloudAgentSkill{}
	for _, id := range ids {
		snapshot, err := s.cloudAgentUserSkillSnapshot(userID, id)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot.skill)
	}
	return snapshots, nil
}
func (s *Host) cloudAgentUserSkillSnapshot(userID, id string) (cloudAgentSkillSnapshot, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return cloudAgentSkillSnapshot{}, sessionskill.ErrUnavailable
	}
	frozen, err := s.AgentSessionSkills.UserSnapshot(userID, id)
	if err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	raw, err := json.Marshal(frozen.Skill)
	if err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	var snapshot cloudAgentSkill
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	return cloudAgentSkillSnapshot{skill: snapshot, fileCount: frozen.FileCount, totalBytes: frozen.TotalBytes}, nil
}

type cloudAgentSkillSnapshot struct {
	skill      cloudAgentSkill
	fileCount  int
	totalBytes int64
}

const (
	cloudAgentSkillRuntimeLegacy = agentskill.RuntimeLegacy
	cloudAgentSkillRuntimeNative = agentskill.RuntimeNative
	piNativeSkillNameMaxLength   = agentskill.NativeNameMaxLength
	piNativeSkillReadMaxRunes    = agentskill.ReadMaxRunes
)

type PiSkillFile = agentskill.NativeFile
type PiSkillSnapshot = agentskill.NativeSnapshot
type PiSkillReadPage = pi.SkillReadPage

func cloudAgentAssembledPromptIdentity(state *cloudAgentRuntime, prompt string) string {
	if state.SkillRuntimeMode == cloudAgentSkillRuntimeNative {
		prompt = nativeSkillPromptIdentity(prompt, state.Skills)
	}
	return strings.TrimSpace(prompt)
}
func nativeSkillPromptIdentity(prompt string, skills []cloudAgentSkill) string {
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		names = append(names, skill.NativeName)
	}
	return agentskill.PromptIdentity(prompt, names)
}
func nativeSkillName(displayName, skillID string) string { return agentskill.NativeName(skillID) }
func nativeSkillResolvedName(skill cloudAgentSkill) string {
	return kernel.FirstNonEmpty(strings.TrimSpace(skill.NativeName), agentskill.NativeName(skill.ID))
}
func nativeSkillEntryDigest(skill cloudAgentSkill) (string, int64, error) {
	return agentskill.EntryDigest(nativeSkillResolvedName(skill), skill.Name, skill.Description, skill.Instruction)
}
func normalizePiSkillEntry(skill cloudAgentSkill) (string, error) {
	return agentskill.NormalizeEntry(nativeSkillResolvedName(skill), skill.Name, skill.Description, skill.Instruction)
}
func nativeSkillIndexContextBytes(skill cloudAgentSkill) int64 {
	return agentskill.IndexContextBytes(kernel.FirstNonEmpty(skill.NativeName, agentskill.NativeName(skill.ID)), skill.Name, skill.Description)
}
func nativeSkillSelection(skill cloudAgentSkill) agentskill.NativeSelection {
	value := agentskill.NativeSelection{ID: skill.ID, NativeName: skill.NativeName, Name: skill.Name, Description: skill.Description,
		VersionID: skill.VersionID, Version: skill.Version, VersionLabel: skill.VersionLabel, Hash: skill.Hash, Instruction: skill.Instruction, NativeFiles: skill.NativeFiles}
	for path, hash := range skill.Files {
		value.Files = append(value.Files, PiSkillFile{Path: path, SHA256: hash})
	}
	return value
}
func makePiSkillSnapshot(skill cloudAgentSkill) (PiSkillSnapshot, error) {
	return agentskill.MakeNativeSnapshot(nativeSkillSelection(skill))
}
func normalizeNativeSkillReadPath(value string) (string, error) {
	result, err := agentskill.NormalizeReadPath(value)
	if err != nil {
		return "", kernel.BadAuthRequest(err.Error())
	}
	return result, nil
}
func nativeSkillReadPage(content string, offset, limit int) (PiSkillReadPage, error) {
	page, err := agentskill.ReadPage(content, offset, limit)
	if err != nil {
		return PiSkillReadPage{}, kernel.BadAuthRequest(err.Error())
	}
	return PiSkillReadPage{Offset: page.Offset, Limit: page.Limit, Content: page.Content, HasMore: page.HasMore, TotalRunes: page.TotalRunes}, nil
}

func (s *Host) freezeRunSkillSnapshots(userID string, resolved []skills.SkillSelectionItem) ([]cloudAgentSkill, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	frozen, err := s.AgentSessionSkills.Freeze(userID, resolved)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return nil, err
	}
	var result []cloudAgentSkill
	err = json.Unmarshal(raw, &result)
	return result, err
}
func (s *Host) cloudAgentFrozenSkillFile(userID string, skill cloudAgentSkill, path string) (*skills.SkillPackageFileContent, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.FrozenFile(userID, sessionskill.Snapshot{Source: skill.Source, ID: skill.ID, VersionID: skill.VersionID, Version: skill.Version, Hash: skill.Hash}, path)
}
func cloudAgentConversationSkillRows(conversationID string, snapshots []cloudAgentSkill) []model.AgentConversationSkill {
	rows := make([]model.AgentConversationSkill, 0, len(snapshots))
	for position, snapshot := range snapshots {
		rows = append(rows, agentSkillConversationRow(conversationID, skills.SkillSelectionItem{SkillID: snapshot.ID, VersionID: snapshot.VersionID, ContentHash: snapshot.Hash, Source: snapshot.Source}, position))
	}
	return rows
}
