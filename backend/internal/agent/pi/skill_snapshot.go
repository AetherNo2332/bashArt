package pi

import (
	"strings"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
)

type SkillSnapshotPort interface {
	Read(agentskill.NativeSelection, string) (FrozenSkillFile, error)
}

func NativeSkillSnapshots(selections []agentskill.NativeSelection, port SkillSnapshotPort) ([]agentskill.NativeSnapshot, error) {
	if missingPort(port) {
		return nil, ErrRuntimeUnavailable
	}
	snapshots, err := agentskill.NativeSnapshots(selections)
	if err != nil {
		return nil, kernel.BadAuthRequest("Invalid frozen Skill metadata")
	}
	for index, selection := range selections {
		entry, err := port.Read(selection, agentskill.EntryPath)
		if err != nil {
			return nil, err
		}
		if err := hydrateSkillSnapshot(&snapshots[index], selection, entry); err != nil {
			return nil, err
		}
	}
	return snapshots, nil
}

func hydrateSkillSnapshot(snapshot *agentskill.NativeSnapshot, selection agentskill.NativeSelection, entry FrozenSkillFile) error {
	if entry.Binary {
		return kernel.BadAuthRequest("Skill entry file is not text")
	}
	name := kernel.FirstNonEmpty(strings.TrimSpace(selection.NativeName), agentskill.NativeName(selection.ID))
	content, err := agentskill.NormalizeEntry(name, selection.Name, selection.Description, entry.Content)
	if err != nil {
		return kernel.BadAuthRequest("Invalid frozen Skill entry")
	}
	snapshot.EntryContent = content
	for index := range snapshot.Files {
		if snapshot.Files[index].Path != agentskill.EntryPath {
			continue
		}
		digest, size, err := agentskill.EntryDigest(name, selection.Name, selection.Description, entry.Content)
		if err != nil {
			return err
		}
		snapshot.Files[index].SHA256, snapshot.Files[index].Size = digest, size
	}
	return nil
}
