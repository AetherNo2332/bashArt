package runtime

import (
	"errors"
	"sort"
	"strings"
)

// FirstStepView contains only admission and immutable prompt facts.
type FirstStepView struct {
	ContractVersion                         int
	Phase                                   string
	ActiveTaskID, MediaTaskID, NoToolTaskID string
	Step, CallIndex, CallCount              int
	SystemPrompt, PlaceholderTaskID         string
	Snapshot                                *ContractSnapshot
}

func AwaitingFirstStep(view FirstStepView) bool {
	return view.ContractVersion >= ContractVersionFirstStep && view.Phase == PhaseAwaitingFirstStep
}
func FirstStepWaitError(view FirstStepView) error {
	if !AwaitingFirstStep(view) {
		return errors.New("Agent runtime task history is invalid")
	}
	if view.ActiveTaskID != "" || view.MediaTaskID != "" || view.NoToolTaskID != "" || view.Step != 0 || view.CallIndex != 0 || view.CallCount != 0 {
		return errors.New("Agent runtime first-step wait has advanced work")
	}
	if view.Snapshot == nil || strings.TrimSpace(view.Snapshot.ServerPolicyHash) == "" || strings.TrimSpace(view.Snapshot.ToolsDigest) == "" {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if err := VerifyFrozenContract(view); err != nil {
		return err
	}
	if strings.TrimSpace(view.PlaceholderTaskID) == "" {
		return errors.New("Agent runtime first-step holding task is missing")
	}
	return nil
}
func NewContractSnapshot(systemPrompt, schemaVersion string, names []string, tools []ToolSchema) *ContractSnapshot {
	ordered := append([]string(nil), names...)
	sort.Strings(ordered)
	return &ContractSnapshot{Version: 1, ServerPolicyHash: TextDigest(systemPrompt), ToolSchemaVersion: schemaVersion, ToolNames: ordered, ToolsDigest: ToolsDigest(tools)}
}
func VerifyFrozenContract(view FirstStepView) error {
	if view.ContractVersion < ContractVersionFirstStep {
		return nil
	}
	if view.Snapshot == nil {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if TextDigest(view.SystemPrompt) != view.Snapshot.ServerPolicyHash {
		return errors.New("Agent runtime server policy does not match the first-step snapshot")
	}
	return nil
}

// Only the owned snapshot is changed. The host persists the returned identity
// after successful freeze, using its existing compared checkpoint transaction.
func FreezeFirstStepContract(view FirstStepView, harnessHash string, parts *HarnessSnapshot, promptIdentity string) (string, error) {
	if err := VerifyFrozenContract(view); err != nil {
		return "", err
	}
	snapshot := view.Snapshot
	if snapshot == nil {
		return "", errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if strings.TrimSpace(snapshot.HarnessHash) != "" {
		if err := HarnessMatchesSnapshot(snapshot, harnessHash, parts); err != nil {
			return "", err
		}
		return "", VerifyAssembledPrompt(snapshot, promptIdentity)
	}
	hash := strings.TrimSpace(harnessHash)
	if hash == "" {
		return "", errors.New("Agent runtime prompt contract is missing")
	}
	if parts == nil {
		return "", errors.New("Agent runtime first-step prompt body is missing")
	}
	if HarnessBodyDigest(parts) != hash {
		return "", errors.New("Agent runtime prompt body does not match its hash")
	}
	snapshot.HarnessHash, snapshot.Harness = hash, parts
	snapshot.AssembledPromptHash = TextDigest(promptIdentity)
	return hash, nil
}
func VerifyAssembledPrompt(snapshot *ContractSnapshot, promptIdentity string) error {
	if snapshot == nil || strings.TrimSpace(snapshot.AssembledPromptHash) == "" {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if TextDigest(promptIdentity) != snapshot.AssembledPromptHash {
		return errors.New("Agent runtime system prompt changed after the first model step")
	}
	return nil
}
