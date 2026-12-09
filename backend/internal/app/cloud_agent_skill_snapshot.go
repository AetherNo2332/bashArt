package app

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	cpapp "yingce/backend/internal/creationplatform/application"

	"strings"

	"fmt"

	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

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

// cloudAgentUserSkillSnapshot 冻结单个"用户技能库来源"的技能快照：要求已安装且启用，
// 版本与内容 hash 在这里定格，正文按需读取。
func (s *Service) cloudAgentUserSkillSnapshot(userID, id string) (cloudAgentSkillSnapshot, error) {
	skill, err := skills.New(s.repo, s.dataDir, s.runWorkerLoop).SkillDetail(userID, id)
	if err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	if !skill.IsAdded || skill.Status != 1 {
		return cloudAgentSkillSnapshot{}, kernel.BadAuthRequest("只能使用用户技能库中已安装且启用的技能")
	}
	files, err := skills.New(s.repo, s.dataDir, s.runWorkerLoop).SkillPackageFilesAtVersion(userID, id, skill.VersionID, skill.ContentHash)
	if err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	// Detect an update during package reads instead of mixing two versions.
	latest, err := skills.New(s.repo, s.dataDir, s.runWorkerLoop).SkillDetail(userID, id)
	if err != nil {
		return cloudAgentSkillSnapshot{}, err
	}
	if err := agentskill.RequireVersion(skill.VersionID, skill.ContentHash, latest.VersionID, latest.ContentHash); err != nil {
		return cloudAgentSkillSnapshot{}, cpapp.CreationConflict("技能在读取时已更新，请重试")
	}
	snapshot := cloudAgentSkill{ID: id, Name: skill.SkillName, Description: skill.Description,
		Source:  skills.SkillSourceUser,
		Version: skill.VersionID, VersionID: skill.VersionID, VersionLabel: skill.Version,
		NativeName: agentskill.NativeName(id), Hash: skill.ContentHash,
		Files: map[string]string{cloudAgentSkillEntryPath: ""}}
	for _, file := range files {
		// The entry is listed separately; file bodies are fetched on demand.
		if file.Path == cloudAgentSkillEntryPath {
			continue
		}
		// Executable/binary packages are never executed; text references are data only.
		if !agentskill.IsTextPath(file.Path) {
			continue
		}
		snapshot.Files[file.Path] = ""
	}
	for _, file := range files {
		if file.Path == cloudAgentSkillEntryPath || agentskill.IsTextPath(file.Path) {
			snapshot.NativeFiles = append(snapshot.NativeFiles, PiSkillFile{Path: file.Path, SHA256: file.SHA256,
				Size: file.Size, MimeType: file.MimeType, Text: true})
		}
	}
	return cloudAgentSkillSnapshot{skill: snapshot, fileCount: len(files), totalBytes: skill.TotalBytes}, nil
}

// cloudAgentSkillSnapshot 携带技能快照与容量准入所需的体积事实。
type cloudAgentSkillSnapshot struct {
	skill      cloudAgentSkill
	fileCount  int
	totalBytes int64
}

// cloudAgentSkillSnapshotFromFiles 从仓库版本行直接冻结"全局默认来源"的技能快照：
// 不要求用户安装该技能；文件清单来自 SkillFiles，正文同样按需读取。
func cloudAgentSkillSnapshotFromFiles(skillID string, version *model.SkillVersion, files []model.SkillFile) (*cloudAgentSkill, error) {
	packageFiles := make([]agentskill.PackageFile, 0, len(files))
	for _, file := range files {
		packageFiles = append(packageFiles, agentskill.PackageFile{
			Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType,
		})
	}
	frozen, err := agentskill.BuildSnapshot(agentskill.Version{
		SkillID: skillID, VersionID: version.ID, Version: version.VersionLabel, ContentHash: version.ContentHash,
	}, skillID, "", packageFiles)
	if err != nil {
		return nil, kernel.AgentSkillDefaultsInvalid(fmt.Sprintf("默认技能 %s 的版本缺少 SKILL.md 入口", skillID), map[string]any{"skillId": skillID})
	}
	snapshot := &cloudAgentSkill{
		ID: skillID, Name: frozen.Name, Description: frozen.Description,
		Version: frozen.Version, VersionID: frozen.VersionID, VersionLabel: frozen.VersionLabel,
		NativeName: frozen.NativeName, Hash: frozen.Hash, Files: frozen.Files,
	}
	for _, file := range frozen.NativeFiles {
		snapshot.NativeFiles = append(snapshot.NativeFiles, PiSkillFile{
			Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType, Text: file.Text,
		})
	}
	return snapshot, nil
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
