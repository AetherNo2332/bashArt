package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/sessionskill"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/skills/defaults"
)

type PiSkillFileRequest struct {
	NativeName string
	Path       string
	Offset     int
	Limit      int
}

func (s *Service) PiSkillFile(userID, runID, owner string, request PiSkillFileRequest) (*PiSkillReadPage, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	if state.SkillRuntimeMode != cloudAgentSkillRuntimeNative {
		return nil, kernel.Forbidden("该运行使用旧版 Skill 工具")
	}
	if state.Capabilities != nil && !state.Capabilities.SkillRead {
		return nil, kernel.Forbidden("本轮未启用 Skill 读取")
	}
	if err := s.authorizeRegisteredAgentRun(run, &state); err != nil {
		return nil, err
	}
	path, err := normalizeNativeSkillReadPath(request.Path)
	if err != nil {
		return nil, err
	}
	if request.Offset < 0 || request.Limit < 0 || request.Limit > piNativeSkillReadMaxRunes {
		return nil, kernel.BadAuthRequest("Skill read range is invalid")
	}
	skill, listed, err := piSkillFileTarget(&state, request.NativeName, path)
	if err != nil {
		return nil, err
	}
	if err := s.piChargeSkillReadBudget(userID, runID, run, &state, skill, path, request); err != nil {
		return nil, err
	}
	file, err := s.cloudAgentFrozenSkillFile(userID, *skill, path)
	if err != nil {
		return nil, err
	}
	if file.Binary {
		return nil, kernel.BadAuthRequest("Only text Skill files can be read")
	}
	if file.File.SHA256 != listed.SHA256 || file.File.Size != listed.Size {
		return nil, kernel.Forbidden("Skill file differs from the frozen snapshot")
	}
	return piSkillFilePage(&state, skill, path, file, request)
}
func piSkillFileTarget(state *cloudAgentRuntime, nativeName, path string) (*cloudAgentSkill, *PiSkillFile, error) {
	var skill *cloudAgentSkill
	for index := range state.Skills {
		candidate := &state.Skills[index]
		if candidate.NativeName == nativeName {
			skill = candidate
			break
		}
	}
	if skill == nil {
		return nil, nil, kernel.Forbidden("Skill is not enabled for this run")
	}
	if path != cloudAgentSkillEntryPath && !isNativeSkillTextPath(path) {
		return nil, nil, kernel.BadAuthRequest("Only text Skill files can be read")
	}
	var listed *PiSkillFile
	for index := range skill.NativeFiles {
		if skill.NativeFiles[index].Path == path && skill.NativeFiles[index].Text {
			listed = &skill.NativeFiles[index]
			break
		}
	}
	if listed == nil {
		return nil, nil, kernel.Forbidden("Skill file is not listed for this run")
	}
	return skill, listed, nil
}
func (s *Service) piChargeSkillReadBudget(userID, runID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, skill *cloudAgentSkill, path string, request PiSkillFileRequest) error {
	limits, err := s.cloudAgentStepLimits()
	if err != nil {
		return err
	}
	state.CallLimits = limits.CallLimits
	budgetKey := fmt.Sprintf("%s:%s:%s:%d:%d", state.LastStepTaskID, skill.NativeName, path, request.Offset, request.Limit)
	if state.NativeReadBudgetKeys[budgetKey] {
		return nil
	}
	if state.ReadToolCalls >= state.callLimits().ReadCallsPerRun {
		budgetErr := &cloudAgentReadLoopError{ToolName: "read", Count: state.ReadToolCalls + 1, Budget: true}
		if err := s.failCloudAgent(run, state, budgetErr.Error()); err != nil {
			return err
		}
		return kernel.Forbidden(budgetErr.Error())
	}
	state.ReadToolCalls++
	if state.NativeReadBudgetKeys == nil {
		state.NativeReadBudgetKeys = map[string]bool{}
	}
	state.NativeReadBudgetKeys[budgetKey] = true
	if err := s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, state)
	}); err != nil {
		return err
	}
	return nil
}
func piSkillFilePage(state *cloudAgentRuntime, skill *cloudAgentSkill, path string, file *skills.SkillPackageFileContent, request PiSkillFileRequest) (*PiSkillReadPage, error) {
	content := file.Content
	var err error
	if path == cloudAgentSkillEntryPath {
		entrySkill := *skill
		entrySkill.Instruction = content
		content, err = normalizePiSkillEntry(entrySkill)
		if err != nil {
			return nil, err
		}
	}
	page, err := nativeSkillReadPage(content, request.Offset, request.Limit)
	if err != nil {
		return nil, err
	}
	page.Path = path
	page.cloudAgentReadBudget = state.readBudget()
	page.NativeName, page.SkillID, page.VersionID, page.ContentHash = skill.NativeName, skill.ID, kernel.FirstNonEmpty(skill.VersionID, skill.Version), skill.Hash
	page.IsEntry = path == cloudAgentSkillEntryPath
	if page.IsEntry {
		page.SHA256, _, err = nativeSkillEntryDigest(cloudAgentSkill{ID: skill.ID, Name: skill.Name, NativeName: skill.NativeName, Description: skill.Description, Instruction: file.Content})
		if err != nil {
			return nil, err
		}
	} else {
		page.SHA256 = file.File.SHA256
	}
	return &page, nil
}
func (s *Service) piNativeSkillSnapshots(userID string, skills []cloudAgentSkill) ([]PiSkillSnapshot, error) {
	snapshots, err := piSkillSnapshots(skills)
	if err != nil {
		return nil, kernel.BadAuthRequest("Invalid frozen Skill metadata")
	}
	for index, skill := range skills {
		entry, err := s.cloudAgentFrozenSkillFile(userID, skill, cloudAgentSkillEntryPath)
		if err != nil {
			return nil, err
		}
		if entry.Binary {
			return nil, kernel.BadAuthRequest("Skill entry file is not text")
		}
		snapshot := &snapshots[index]
		skill.Instruction = entry.Content
		snapshot.EntryContent, err = normalizePiSkillEntry(skill)
		if err != nil {
			return nil, kernel.BadAuthRequest("Invalid frozen Skill entry")
		}
		for index := range snapshot.Files {
			if snapshot.Files[index].Path != cloudAgentSkillEntryPath {
				continue
			}
			snapshot.Files[index].SHA256, snapshot.Files[index].Size, err = nativeSkillEntryDigest(skill)
			if err != nil {
				return nil, err
			}
		}
	}
	return snapshots, nil
}

const cloudAgentSkillUsageRunWindow = sessionskill.UsageRunWindow
const cloudAgentSkillUsageTopCards = sessionskill.UsageTopCards

type CloudAgentSkillUsage = sessionskill.Usage
type CloudAgentSkillUsageEntry = sessionskill.UsageEntry
type CloudAgentSkillCardUsage = sessionskill.CardUsage

func (s *Service) CloudAgentSkillUsage(userID string) (*CloudAgentSkillUsage, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return sessionskill.ReadUsage(s.AgentSessionSkills.Usage, userID)
}
func cloudAgentSkillUsageFromEvents(events []CloudAgentEvent) *CloudAgentSkillUsage {
	projected := make([]sessionskill.UsageEvent, 0, len(events))
	for _, event := range events {
		raw, _ := json.Marshal(event.Payload)
		projected = append(projected, sessionskill.UsageEvent{RunID: event.RunID, Type: event.Type, Payload: raw})
	}
	return sessionskill.UsageFromEvents(projected)
}
func cloudAgentEventString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
func cloudAgentEventStringSlice(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, text)
		}
	}
	return out
}

type cloudAgentSkill struct {
	Source       string            `json:"source,omitempty"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description,omitempty"`
	Version      string            `json:"version"`
	Hash         string            `json:"hash"`
	Instruction  string            `json:"instruction,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
	NativeName   string            `json:"nativeName,omitempty"`
	VersionID    string            `json:"versionId,omitempty"`
	VersionLabel string            `json:"versionLabel,omitempty"`
	NativeFiles  []PiSkillFile     `json:"nativeFiles,omitempty"`
}

const cloudAgentSkillEntryPath = agentskill.EntryPath

func (s *Service) cloudAgentSkills(userID string, ids []string) ([]cloudAgentSkill, error) {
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
func (s *Service) cloudAgentUserSkillSnapshot(userID, id string) (cloudAgentSkillSnapshot, error) {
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

func cloudAgentSkillSnapshotFromFiles(id string, version *model.SkillVersion, files []model.SkillFile) (*cloudAgentSkill, error) {
	snapshot, err := sessionskill.SnapshotFromRows(id, version, files)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	var result cloudAgentSkill
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

const (
	cloudAgentSkillRuntimeLegacy  = agentskill.RuntimeLegacy
	cloudAgentSkillRuntimeNative  = agentskill.RuntimeNative
	piNativeSkillNameMaxLength    = agentskill.NativeNameMaxLength
	piNativeSkillDescriptionMax   = agentskill.DescriptionMaxRunes
	piNativeSkillReadMaxRunes     = agentskill.ReadMaxRunes
	piNativeSkillReadDefaultLimit = agentskill.ReadDefaultLimit
)

type PiSkillFile = agentskill.NativeFile
type PiSkillSnapshot = agentskill.NativeSnapshot
type PiSkillReadPage struct {
	cloudAgentReadBudget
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
func normalizePiSkillDescription(description, fallback string) string {
	return agentskill.NormalizeDescription(description, fallback)
}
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
func piSkillSnapshots(skills []cloudAgentSkill) ([]PiSkillSnapshot, error) {
	values := make([]agentskill.NativeSelection, 0, len(skills))
	for _, skill := range skills {
		values = append(values, nativeSkillSelection(skill))
	}
	return agentskill.NativeSnapshots(values)
}
func isNativeSkillTextPath(path string) bool { return agentskill.IsTextPath(path) }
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
func cloudAgentReferenceContractNotes() []string { return canvasruntime.ReferenceContractNotes() }
func cloudAgentNodeTypesFiltered(nodeType string) (map[string]any, error) {
	raw, err := json.Marshal(cloudAgentNodeTypes())
	if err != nil {
		return nil, err
	}
	raw, err = canvasruntime.NodeTypesFiltered(raw, nodeType)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func (s *Service) AdminDefaultSkillIndexBytes(id, name, description string) int64 {
	return nativeSkillIndexContextBytes(cloudAgentSkill{ID: id, Name: name, Description: description})
}

const (
	cloudAgentPrewarmResultBudgetSize = 256 << 10
)

func (s *Service) layerAgentUserSkills(userID string, userSkillIDs []string, globalLayer []skills.SkillSelectionItem) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.LayerUser(userID, userSkillIDs, globalLayer)
}
func (s *Service) cloudAgentSkillDefaultItem(row model.AgentSkillDefault) (skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return skills.SkillSelectionItem{}, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.DefaultItem(row.SkillID, row.SkillVersionID)
}
func (s *Service) cloudAgentUserSkillItem(userID, id string) (skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return skills.SkillSelectionItem{}, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.UserItem(userID, id)
}
func (s *Service) existingConversationSkillSelection(userID, conversationID string, userSkillIDs []string) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Existing(userID, conversationID, userSkillIDs)
}
func (s *Service) freezeRunSkillSnapshots(userID string, resolved []skills.SkillSelectionItem) ([]cloudAgentSkill, error) {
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
func (s *Service) cloudAgentFrozenSkillFile(userID string, skill cloudAgentSkill, path string) (*skills.SkillPackageFileContent, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.FrozenFile(userID, sessionskill.Snapshot{Source: skill.Source, ID: skill.ID, VersionID: skill.VersionID, Version: skill.Version, Hash: skill.Hash}, path)
}
func (s *Service) cloudAgentUserSkillSnapshotAtSelection(userID string, item skills.SkillSelectionItem) (cloudAgentSkillSnapshot, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return cloudAgentSkillSnapshot{}, sessionskill.ErrUnavailable
	}
	frozen, err := s.AgentSessionSkills.UserAtSelection(userID, item)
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
func cloudAgentConversationSkillRows(conversationID string, snapshots []cloudAgentSkill) []model.AgentConversationSkill {
	rows := make([]model.AgentConversationSkill, 0, len(snapshots))
	for position, snapshot := range snapshots {
		rows = append(rows, agentSkillConversationRow(conversationID, skills.SkillSelectionItem{SkillID: snapshot.ID, VersionID: snapshot.VersionID, ContentHash: snapshot.Hash, Source: snapshot.Source}, position))
	}
	return rows
}
func (s *Service) AdminSelectedDefaultSkills(business, definitionID string) ([]defaults.SelectedSkill, error) {
	definition, err := s.ResolveAgentDefinition(kernel.FirstNonEmpty(business, "canvas"), definitionID)
	if err != nil {
		return nil, err
	}
	selected, err := s.agentDefinitionDefaultSkills(definition)
	if err != nil {
		return nil, err
	}
	result := make([]defaults.SelectedSkill, 0, len(selected))
	for _, item := range selected {
		result = append(result, defaults.SelectedSkill{SkillID: item.SkillID})
	}
	return result, nil
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
func cloudAgentBatchTablePatchSchema() map[string]any {
	return canvasReadPortObject(canvasruntime.BatchTablePatchSchema())
}
func cloudAgentNodeTypes() map[string]any { return canvasReadPortObject(canvasruntime.NodeTypes()) }
func cloudAgentShortplayAssetSchema() map[string]any {
	return shortplay.AssetToolSchema()
}
