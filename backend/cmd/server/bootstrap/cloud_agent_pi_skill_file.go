package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/pi"
	agentruntime "yingce/backend/internal/agent/runtime"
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

type PiSkillFileRequest = pi.SkillFileRequest
type piSkillReadHost struct {
	service *Host
	run     *model.CloudAgentExecution
	state   *cloudAgentRuntime
}

func (h piSkillReadHost) Authorize() error {
	return h.service.authorizeRegisteredAgentRun(h.run, h.state)
}
func (h piSkillReadHost) Selections() []agentskill.NativeSelection {
	out := make([]agentskill.NativeSelection, 0, len(h.state.Skills))
	for _, skill := range h.state.Skills {
		out = append(out, nativeSkillSelection(skill))
	}
	return out
}
func (h piSkillReadHost) skill(selection agentskill.NativeSelection) cloudAgentSkill {
	for _, skill := range h.state.Skills {
		if skill.ID == selection.ID && skill.NativeName == selection.NativeName {
			return skill
		}
	}
	return cloudAgentSkill{}
}
func (h piSkillReadHost) Charge(selection agentskill.NativeSelection, path string, request PiSkillFileRequest) error {
	skill := h.skill(selection)
	return h.service.piChargeSkillReadBudget(h.run.UserID, h.run.ID, h.run, h.state, &skill, path, request)
}
func (h piSkillReadHost) Read(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
	file, err := h.service.cloudAgentFrozenSkillFile(h.run.UserID, h.skill(selection), path)
	if err != nil {
		return pi.FrozenSkillFile{}, err
	}
	return pi.FrozenSkillFile{Content: file.Content, SHA256: file.File.SHA256, Size: file.File.Size, Binary: file.Binary}, nil
}
func (h piSkillReadHost) Budget() agentruntime.ReadBudget { return h.state.readBudget() }
func (s *Host) PiSkillFile(userID, runID, owner string, request PiSkillFileRequest) (*PiSkillReadPage, error) {
	run, err := s.piAgentLeasedRun(userID, runID, owner)
	if err != nil {
		return nil, err
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		return nil, err
	}
	return pi.SkillFile(piSkillReadHost{s, run, &state}, state.SkillRuntimeMode == cloudAgentSkillRuntimeNative, state.Capabilities == nil || state.Capabilities.SkillRead, request)
}
func piSkillFileTarget(state *cloudAgentRuntime, nativeName, path string) (*cloudAgentSkill, *PiSkillFile, error) {
	selections := make([]agentskill.NativeSelection, 0, len(state.Skills))
	for _, skill := range state.Skills {
		selections = append(selections, nativeSkillSelection(skill))
	}
	selection, file, err := pi.SkillFileTarget(selections, nativeName, path)
	if err != nil {
		return nil, nil, err
	}
	for i := range state.Skills {
		if state.Skills[i].ID == selection.ID && state.Skills[i].NativeName == nativeName {
			return &state.Skills[i], &file, nil
		}
	}
	return nil, nil, pi.ErrRuntimeUnavailable
}

type piSkillBudgetHost struct {
	service *Host
	run     *model.CloudAgentExecution
	state   *cloudAgentRuntime
}

func (h piSkillBudgetHost) Limits() error {
	limits, err := h.service.cloudAgentStepLimits()
	if err != nil {
		return err
	}
	h.state.CallLimits = limits.CallLimits
	return nil
}
func (h piSkillBudgetHost) Seen(key string) bool { return h.state.NativeReadBudgetKeys[key] }
func (h piSkillBudgetHost) Exhausted() error {
	if h.state.ReadToolCalls < h.state.callLimits().ReadCallsPerRun {
		return nil
	}
	budgetErr := &cloudAgentReadLoopError{ToolName: "read", Count: h.state.ReadToolCalls + 1, Budget: true}
	if err := h.service.failCloudAgent(h.run, h.state, budgetErr.Error()); err != nil {
		return err
	}
	return kernel.Forbidden(budgetErr.Error())
}
func (h piSkillBudgetHost) Charge(key string) {
	h.state.ReadToolCalls++
	if h.state.NativeReadBudgetKeys == nil {
		h.state.NativeReadBudgetKeys = map[string]bool{}
	}
	h.state.NativeReadBudgetKeys[key] = true
}
func (h piSkillBudgetHost) Save() error {
	return h.service.repo.MutateCloudAgent(h.run.UserID, h.run.ID, h.run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return cloudAgentSave(current, h.state)
	})
}
func (s *Host) piChargeSkillReadBudget(userID, runID string, run *model.CloudAgentExecution, state *cloudAgentRuntime, skill *cloudAgentSkill, path string, request PiSkillFileRequest) error {
	return pi.ChargeSkillRead(piSkillBudgetHost{s, run, state}, pi.SkillReadBudgetKey(state.LastStepTaskID, skill.NativeName, path, request))
}
func piSkillFilePage(state *cloudAgentRuntime, skill *cloudAgentSkill, path string, file *skills.SkillPackageFileContent, request PiSkillFileRequest) (*PiSkillReadPage, error) {
	return pi.MakeSkillReadPage(nativeSkillSelection(*skill), path, pi.FrozenSkillFile{Content: file.Content, SHA256: file.File.SHA256, Size: file.File.Size, Binary: file.Binary}, request, state.readBudget())
}

type piSkillSnapshotHost struct {
	service *Host
	userID  string
	skills  []cloudAgentSkill
}

func (h piSkillSnapshotHost) Read(selection agentskill.NativeSelection, path string) (pi.FrozenSkillFile, error) {
	for _, skill := range h.skills {
		if skill.ID != selection.ID || skill.NativeName != selection.NativeName {
			continue
		}
		file, err := h.service.cloudAgentFrozenSkillFile(h.userID, skill, path)
		if err != nil {
			return pi.FrozenSkillFile{}, err
		}
		if file == nil {
			return pi.FrozenSkillFile{}, pi.ErrRuntimeUnavailable
		}
		return pi.FrozenSkillFile{Content: file.Content, SHA256: file.File.SHA256, Size: file.File.Size, Binary: file.Binary}, nil
	}
	return pi.FrozenSkillFile{}, pi.ErrRuntimeUnavailable
}
func (s *Host) piNativeSkillSnapshots(userID string, skills []cloudAgentSkill) ([]PiSkillSnapshot, error) {
	selections := make([]agentskill.NativeSelection, 0, len(skills))
	for _, skill := range skills {
		selections = append(selections, nativeSkillSelection(skill))
	}
	return pi.NativeSkillSnapshots(selections, piSkillSnapshotHost{s, userID, skills})
}

const cloudAgentSkillUsageRunWindow = sessionskill.UsageRunWindow
const cloudAgentSkillUsageTopCards = sessionskill.UsageTopCards

type CloudAgentSkillUsage = sessionskill.Usage
type CloudAgentSkillUsageEntry = sessionskill.UsageEntry
type CloudAgentSkillCardUsage = sessionskill.CardUsage

func (s *Host) CloudAgentSkillUsage(userID string) (*CloudAgentSkillUsage, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return sessionskill.ReadUsage(s.AgentSessionSkills.Usage, userID)
}
func cloudAgentSkillUsageFromEvents(events []cloudAgentEvent) *CloudAgentSkillUsage {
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
func (s *Host) AdminDefaultSkillIndexBytes(id, name, description string) int64 {
	return nativeSkillIndexContextBytes(cloudAgentSkill{ID: id, Name: name, Description: description})
}

const (
	cloudAgentPrewarmResultBudgetSize = 256 << 10
)

func (s *Host) layerAgentUserSkills(userID string, userSkillIDs []string, globalLayer []skills.SkillSelectionItem) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.LayerUser(userID, userSkillIDs, globalLayer)
}
func (s *Host) cloudAgentSkillDefaultItem(row model.AgentSkillDefault) (skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return skills.SkillSelectionItem{}, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.DefaultItem(row.SkillID, row.SkillVersionID)
}
func (s *Host) cloudAgentUserSkillItem(userID, id string) (skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return skills.SkillSelectionItem{}, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.UserItem(userID, id)
}
func (s *Host) existingConversationSkillSelection(userID, conversationID string, userSkillIDs []string) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Existing(userID, conversationID, userSkillIDs)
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
func (s *Host) cloudAgentUserSkillSnapshotAtSelection(userID string, item skills.SkillSelectionItem) (cloudAgentSkillSnapshot, error) {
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
func (s *Host) AdminSelectedDefaultSkills(business, definitionID string) ([]defaults.SelectedSkill, error) {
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
