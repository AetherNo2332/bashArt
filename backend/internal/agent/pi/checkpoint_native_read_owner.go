package pi

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
)

// NativeSkillReadView is borrowed from the frozen skill snapshot; Index refers
// to that exact snapshot and is never used as a persistent skill identity.
type NativeSkillReadView struct {
	ID, Name, NativeName string
	TextPaths            []string
}
type NativeReadSelection struct {
	Index int
	Path  string
}

type NativeReadResult struct {
	ToolCallID string `json:"toolCallId"`
	ToolName   string `json:"toolName"`
	IsError    bool   `json:"isError"`
}
type NativeReadEvent struct {
	Kind      string
	Selection NativeReadSelection
}
type NativeReadResultPorts struct {
	Validate func(NativeReadResult) error
	Resolve  func(string, bool) (NativeReadSelection, error)
	Publish  func(NativeReadEvent) error
}

func CheckpointNativeRead(raw json.RawMessage, p NativeReadResultPorts) error {
	if p.Validate == nil || p.Resolve == nil || p.Publish == nil {
		return ErrOwnerUnavailable
	}
	var result NativeReadResult
	if json.Unmarshal(raw, &result) != nil {
		return kernel.BadAuthRequest("Pi Skill read result is invalid")
	}
	if result.ToolName != "read" {
		return nil
	}
	if err := p.Validate(result); err != nil {
		return err
	}
	selection, err := p.Resolve(result.ToolCallID, !result.IsError)
	if err != nil {
		return err
	}
	kind := "native_skill_read"
	if result.IsError {
		kind = "native_skill_read_failed"
	}
	return p.Publish(NativeReadEvent{Kind: kind, Selection: selection})
}

type CheckpointSessionEntry struct {
	ID, ParentID string
	Raw          json.RawMessage
}

func DecodeCheckpointSessionEntries(entries []json.RawMessage) ([]CheckpointSessionEntry, error) {
	var result []CheckpointSessionEntry
	for _, raw := range entries {
		var identity struct {
			ID       string  `json:"id"`
			ParentID *string `json:"parentId"`
		}
		if json.Unmarshal(raw, &identity) != nil || strings.TrimSpace(identity.ID) == "" {
			return nil, kernel.BadAuthRequest("Pi 会话条目缺少 ID")
		}
		item := CheckpointSessionEntry{ID: identity.ID, Raw: raw}
		if identity.ParentID != nil {
			item.ParentID = *identity.ParentID
		}
		result = append(result, item)
	}
	return result, nil
}

func NativeReadAlias(skills []NativeSkillReadView, requested string) int {
	for index, skill := range skills {
		if skill.NativeName == requested {
			return index
		}
	}
	match := -1
	for index, skill := range skills {
		if skill.ID != requested && skill.Name != requested {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = index
	}
	return match
}
func NativeReadFile(skills []NativeSkillReadView, raw json.RawMessage, requireFile bool, normalize func(string) (string, error)) (NativeReadSelection, error) {
	if normalize == nil {
		return NativeReadSelection{}, ErrOwnerUnavailable
	}
	var arguments struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(raw, &arguments)
	path := "/" + strings.TrimLeft(strings.ReplaceAll(arguments.Path, "\\", "/"), "/")
	const marker = "/skills/"
	position := strings.LastIndex(path, marker)
	if position >= 0 {
		rest := path[position+len(marker):]
		if slash := strings.Index(rest, "/"); slash > 0 {
			index := NativeReadAlias(skills, rest[:slash])
			relative, err := normalize(rest[slash+1:])
			if err == nil && index >= 0 {
				for _, file := range skills[index].TextPaths {
					if file == relative {
						return NativeReadSelection{Index: index, Path: relative}, nil
					}
				}
			}
			if err != nil && requireFile {
				return NativeReadSelection{}, err
			}
		}
	}
	if !requireFile {
		return NativeReadSelection{Index: -1}, nil
	}
	return NativeReadSelection{}, kernel.Forbidden("native Skill read call is not paired with an enabled file")
}
func NativeReadCheckpointCall(messages []json.RawMessage, callID string, resolve func(json.RawMessage) (NativeReadSelection, error)) (NativeReadSelection, error) {
	if callID == "" {
		return NativeReadSelection{}, kernel.Forbidden("native Skill read call is missing")
	}
	if resolve == nil {
		return NativeReadSelection{}, ErrOwnerUnavailable
	}
	for index := len(messages) - 1; index >= 0; index-- {
		var message struct {
			Role       string            `json:"role"`
			ToolCallID string            `json:"toolCallId"`
			Content    []NativeReadBlock `json:"content"`
		}
		if json.Unmarshal(messages[index], &message) != nil {
			continue
		}
		if message.Role == "toolResult" && message.ToolCallID == callID {
			return NativeReadSelection{}, kernel.Forbidden("native Skill read result was already checkpointed")
		}
		if message.Role != "assistant" {
			continue
		}
		for _, block := range message.Content {
			if block.Type == "toolCall" && block.ID == callID && block.Name == "read" {
				return resolve(block.Arguments)
			}
		}
		return NativeReadSelection{}, kernel.Forbidden("native Skill read call is not paired with an enabled file")
	}
	return NativeReadSelection{}, kernel.Forbidden("native Skill read result has no assistant call")
}

type LocalRejectionFacts struct {
	BatchTaskID             string
	CallIndex, CallCount    int
	CallID, CallName        string
	AdmissionFound, Allowed bool
	AdmissionCallID         string
}

func SettleLocalRejection(raw json.RawMessage, f LocalRejectionFacts, record func()) {
	var result struct {
		ToolCallID string `json:"toolCallId"`
		ToolName   string `json:"toolName"`
		IsError    bool   `json:"isError"`
	}
	if json.Unmarshal(raw, &result) != nil || !result.IsError || f.BatchTaskID == "" || f.CallIndex < 0 || f.CallIndex >= f.CallCount {
		return
	}
	if f.CallID != result.ToolCallID || f.CallName != result.ToolName {
		return
	}
	if !f.AdmissionFound || f.Allowed || f.AdmissionCallID != f.CallID || record == nil {
		return
	}
	record()
}

type CheckpointApplyPorts struct {
	RecoverOverflow func() error
	SettleRejected  func()
	NativeSkillRead func() error
	ModelTaskOutput func() error
}

func ApplyCheckpoint(input MessageCheckpoint, message CheckpointMessage, nativeSkills bool, p CheckpointApplyPorts) error {
	if p.RecoverOverflow == nil || p.SettleRejected == nil || p.NativeSkillRead == nil || p.ModelTaskOutput == nil {
		return ErrOwnerUnavailable
	}
	if input.TaskID == "" && message.Role == "assistant" && message.StopReason == "error" && message.ErrorMessage == "context_length_exceeded" {
		if err := p.RecoverOverflow(); err != nil {
			return err
		}
	}
	if message.Role == "toolResult" {
		p.SettleRejected()
		if nativeSkills {
			if err := p.NativeSkillRead(); err != nil {
				return err
			}
		}
	}
	if input.TaskID != "" {
		return p.ModelTaskOutput()
	}
	return nil
}
