package sessionskill

import (
	"encoding/json"
	"fmt"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

func snapshotFromFiles(id string, version *model.SkillVersion, files []skills.SkillPackageFileItem) (Snapshot, error) {
	if version == nil {
		return Snapshot{}, invalidDefault(id, "技能版本不可用")
	}
	metadata := make([]agentskill.PackageFile, 0, len(files))
	for _, file := range files {
		metadata = append(metadata, agentskill.PackageFile{Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType})
	}
	frozen, err := agentskill.BuildSnapshot(agentskill.Version{SkillID: id, VersionID: version.ID, Version: version.VersionLabel, ContentHash: version.ContentHash}, id, "", metadata)
	if err != nil {
		return Snapshot{}, invalidDefault(id, fmt.Sprintf("默认技能 %s 的版本缺少 SKILL.md 入口", id))
	}
	raw, err := json.Marshal(frozen.Files)
	if err != nil {
		return Snapshot{}, err
	}
	native := make([]agentskill.NativeFile, 0, len(frozen.NativeFiles))
	for _, file := range frozen.NativeFiles {
		native = append(native, agentskill.NativeFile{Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType, Text: file.Text})
	}
	return Snapshot{ID: id, Name: frozen.Name, Version: frozen.Version, VersionID: frozen.VersionID, VersionLabel: frozen.VersionLabel, NativeName: frozen.NativeName, Hash: frozen.Hash, Files: raw, NativeFiles: native}, nil
}

func selectionConflict() error {
	return &kernel.AppError{Status: 409, Code: 409, Message: "技能在读取时已更新，请重试"}
}

func (s *Service) UserSnapshot(userID, id string) (Frozen, error) {
	if err := s.available(); err != nil {
		return Frozen{}, err
	}
	detail, err := s.Library.SkillDetail(userID, id)
	if err != nil {
		return Frozen{}, err
	}
	if detail == nil || !detail.IsAdded || detail.Status != 1 {
		return Frozen{}, kernel.BadAuthRequest("只能使用用户技能库中已安装且启用的技能")
	}
	files, err := s.Library.SkillPackageFilesAtVersion(userID, id, detail.VersionID, detail.ContentHash)
	if err != nil {
		return Frozen{}, err
	}
	latest, err := s.Library.SkillDetail(userID, id)
	if err != nil {
		return Frozen{}, err
	}
	if latest == nil || agentskill.RequireVersion(detail.VersionID, detail.ContentHash, latest.VersionID, latest.ContentHash) != nil {
		return Frozen{}, selectionConflict()
	}
	// The installed display version remains the legacy Version field for user
	// snapshots; VersionID carries the immutable authorization identity.
	snapshot := installedSnapshot(id, detail, files)
	return Frozen{Skill: snapshot, FileCount: len(files), TotalBytes: detail.TotalBytes}, nil
}

func (s *Service) UserAtSelection(userID string, item skills.SkillSelectionItem) (Frozen, error) {
	if err := s.available(); err != nil {
		return Frozen{}, err
	}
	detail, err := s.Library.SkillDetail(userID, item.SkillID)
	if err != nil {
		return Frozen{}, err
	}
	if detail == nil {
		return Frozen{}, ErrUnavailable
	}
	if detail.VersionID == item.VersionID && detail.ContentHash == item.ContentHash {
		current, err := s.UserSnapshot(userID, item.SkillID)
		if err != nil {
			return Frozen{}, err
		}
		if agentskill.RequireVersion(item.VersionID, item.ContentHash, current.Skill.VersionID, current.Skill.Hash) != nil {
			return Frozen{}, selectionConflict()
		}
		return current, nil
	}
	files, err := s.Library.SkillPackageFilesAtVersion(userID, item.SkillID, item.VersionID, item.ContentHash)
	if err != nil {
		return Frozen{}, err
	}
	version, err := s.Store.SkillVersion(item.VersionID)
	if err != nil {
		return Frozen{}, err
	}
	snapshot, err := snapshotFromFiles(item.SkillID, version, files)
	if err != nil {
		return Frozen{}, err
	}
	entry, err := s.Library.SkillPackageFileAtVersion(userID, item.SkillID, item.VersionID, item.ContentHash, agentskill.EntryPath)
	if err != nil {
		return Frozen{}, err
	}
	if entry == nil {
		return Frozen{}, ErrUnavailable
	}
	snapshot.Source = skills.SkillSourceUser
	snapshot.Name, snapshot.Description = skills.SkillEntryMetadata(entry.Content)
	snapshot.Name = kernel.FirstNonEmpty(snapshot.Name, detail.SkillName, item.SkillID)
	snapshot.Description = kernel.FirstNonEmpty(snapshot.Description, detail.Description)
	return Frozen{Skill: snapshot, FileCount: len(files), TotalBytes: version.TotalBytes}, nil
}

func (s *Service) globalSnapshot(item skills.SkillSelectionItem) (Frozen, error) {
	version, err := s.Store.SkillVersion(item.VersionID)
	if err != nil {
		if s.Store.Missing(err) {
			return Frozen{}, invalidDefault(item.SkillID, fmt.Sprintf("默认技能 %s 的版本已失效，请联系管理员重新配置", item.SkillID))
		}
		return Frozen{}, err
	}
	if version == nil {
		return Frozen{}, ErrUnavailable
	}
	if agentskill.RequireVersion(item.VersionID, item.ContentHash, version.ID, version.ContentHash) != nil {
		return Frozen{}, invalidDefault(item.SkillID, fmt.Sprintf("默认技能 %s 的内容已更新，请联系管理员重新配置", item.SkillID))
	}
	if _, err := s.Library.GlobalSkillPackageFilesAtVersion(item.SkillID, item.VersionID, item.ContentHash); err != nil {
		return Frozen{}, err
	}
	rows, err := s.Store.SkillFiles(version.ID)
	if err != nil {
		return Frozen{}, err
	}
	files := make([]skills.SkillPackageFileItem, 0, len(rows))
	for _, row := range rows {
		files = append(files, skills.SkillPackageFileItem{Path: row.Path, SHA256: row.SHA256, Size: row.Size, MimeType: row.MimeType})
	}
	snapshot, err := snapshotFromFiles(item.SkillID, version, files)
	if err != nil {
		return Frozen{}, err
	}
	entry, err := s.Library.GlobalSkillPackageFileAtVersion(item.SkillID, item.VersionID, item.ContentHash, agentskill.EntryPath)
	if err != nil {
		return Frozen{}, err
	}
	catalog, err := s.Store.Skill(item.SkillID)
	if err != nil {
		return Frozen{}, err
	}
	if entry == nil || catalog == nil {
		return Frozen{}, ErrUnavailable
	}
	_, description := skills.SkillEntryMetadata(entry.Content)
	snapshot.Source = item.Source
	snapshot.Name = kernel.FirstNonEmpty(catalog.Name, item.SkillID)
	snapshot.Description = kernel.FirstNonEmpty(description, catalog.Description)
	return Frozen{Skill: snapshot, FileCount: len(files), TotalBytes: version.TotalBytes}, nil
}

func (s *Service) Freeze(userID string, resolved []skills.SkillSelectionItem) ([]Snapshot, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	snapshots := make([]Snapshot, 0, len(resolved))
	facts := make([]skills.SkillCapacityFacts, 0, len(resolved))
	for _, item := range resolved {
		var frozen Frozen
		var err error
		switch item.Source {
		case skills.SkillSourceUser:
			frozen, err = s.UserAtSelection(userID, item)
		case skills.SkillSourceGlobal:
			frozen, err = s.globalSnapshot(item)
		default:
			return nil, kernel.BadAuthRequest("技能来源已停用，请通过默认技能或本轮 Skills 重新选择")
		}
		if err != nil {
			return nil, err
		}
		snapshot := frozen.Skill
		snapshots = append(snapshots, snapshot)
		facts = append(facts, skills.SkillCapacityFacts{SkillID: item.SkillID, FileCount: frozen.FileCount, TotalBytes: frozen.TotalBytes, ContextBytes: agentskill.IndexContextBytes(kernel.FirstNonEmpty(snapshot.NativeName, agentskill.NativeName(snapshot.ID)), snapshot.Name, snapshot.Description)})
	}
	if err := skills.AdmitSkillCapacity(facts, skills.SkillCapacityBudgets{MaxFiles: skills.SkillRunMaxFiles, MaxTotalBytes: skills.SkillRunMaxTotalBytes, MaxContextBytes: skills.SkillRunMaxContextBytes}); err != nil {
		return nil, err
	}
	return snapshots, nil
}

func (s *Service) FrozenFile(userID string, snapshot Snapshot, path string) (*skills.SkillPackageFileContent, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	version := kernel.FirstNonEmpty(snapshot.VersionID, snapshot.Version)
	if snapshot.Source == skills.SkillSourceGlobal || snapshot.Source == "workspace" {
		return s.Library.GlobalSkillPackageFileAtVersion(snapshot.ID, version, snapshot.Hash, path)
	}
	return s.Library.SkillPackageFileAtVersion(userID, snapshot.ID, version, snapshot.Hash, path)
}

func ConversationRows(conversationID string, snapshots []Snapshot) []model.AgentConversationSkill {
	rows := make([]model.AgentConversationSkill, 0, len(snapshots))
	for position, snapshot := range snapshots {
		rows = append(rows, model.AgentConversationSkill{ConversationID: conversationID, SkillID: snapshot.ID, SkillVersionID: snapshot.VersionID, ContentHash: snapshot.Hash, Source: snapshot.Source, Position: position})
	}
	return rows
}

// Installed snapshots retain package order and the historical synthetic entry;
// global defaults use BuildSnapshot's stricter entry and ordering contract.
func installedSnapshot(id string, detail *skills.SkillItem, files []skills.SkillPackageFileItem) Snapshot {
	names := map[string]string{agentskill.EntryPath: ""}
	snapshot := Snapshot{ID: id, Source: skills.SkillSourceUser, Name: detail.SkillName, Description: detail.Description,
		Version: detail.VersionID, VersionID: detail.VersionID, VersionLabel: detail.Version,
		NativeName: agentskill.NativeName(id), Hash: detail.ContentHash}
	for _, file := range files {
		if file.Path != agentskill.EntryPath && agentskill.IsTextPath(file.Path) {
			names[file.Path] = ""
		}
		if file.Path == agentskill.EntryPath || agentskill.IsTextPath(file.Path) {
			snapshot.NativeFiles = append(snapshot.NativeFiles, agentskill.NativeFile{Path: file.Path, SHA256: file.SHA256, Size: file.Size, MimeType: file.MimeType, Text: true})
		}
	}
	snapshot.Files, _ = json.Marshal(names)
	return snapshot
}
