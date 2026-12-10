package pi

import (
	"bytes"
	"encoding/json"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
)

type ToolDisclosure struct {
	Policy        string
	Canonical     json.RawMessage
	NextNames     []string
	Advertised    []string
	Frozen        bool
	RoundComplete bool
}
type ToolDisclosurePort interface {
	Allows(string) bool
	SchemaDrift(json.RawMessage, json.RawMessage) error
}

func ValidateToolDisclosure(port ToolDisclosurePort, facts ToolDisclosure, prompt string, requested json.RawMessage) error {
	if missingPort(port) {
		return ErrRuntimeUnavailable
	}
	if policy := strings.TrimSpace(facts.Policy); policy != "" && !strings.Contains(prompt, policy) {
		return kernel.Forbidden("Pi 模型请求缺少服务端策略")
	}
	var canonical, tools []json.RawMessage
	if err := json.Unmarshal(facts.Canonical, &canonical); err != nil {
		return err
	}
	if err := json.Unmarshal(requested, &tools); err != nil {
		return err
	}
	if facts.Frozen {
		return matchFrozenTools(port, canonical, tools, facts.NextNames)
	}
	next := facts.Advertised
	if len(next) == 0 {
		for _, raw := range canonical {
			next = append(next, agenttool.SchemaName(raw))
		}
	}
	if err := validateDisclosedTools(port, canonical, tools, next); err != nil {
		return err
	}
	requestedNames := map[string]bool{}
	for _, raw := range tools {
		requestedNames[agenttool.SchemaName(raw)] = true
	}
	for _, name := range facts.Advertised {
		if facts.RoundComplete && !port.Allows(name) {
			continue
		}
		if !requestedNames[name] {
			return kernel.Forbidden("Pi 模型请求不能移除已披露工具")
		}
	}
	if err := port.SchemaDrift(facts.Canonical, requested); err != nil {
		return kernel.Forbidden(err.Error())
	}
	return nil
}
func selectedSchemas(canonical []json.RawMessage, names []string) map[string]json.RawMessage {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	out := map[string]json.RawMessage{}
	for _, raw := range canonical {
		name := agenttool.SchemaName(raw)
		if allowed[name] {
			out[name] = raw
		}
	}
	return out
}
func matchFrozenTools(port ToolDisclosurePort, canonical, requested []json.RawMessage, names []string) error {
	expected := selectedSchemas(canonical, names)
	if len(requested) != len(expected) {
		return kernel.Forbidden("Pi 模型工具数量与本轮冻结目录不一致")
	}
	for _, raw := range requested {
		name := agenttool.SchemaName(raw)
		want, ok := expected[name]
		if !ok || !sameSchema(want, raw) || !port.Allows(name) {
			return kernel.Forbidden("Pi 模型工具与本轮冻结目录不一致")
		}
		delete(expected, name)
	}
	return nil
}
func sameSchema(a, b json.RawMessage) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	x, err := json.Marshal(left)
	if err != nil {
		return false
	}
	y, err := json.Marshal(right)
	return err == nil && bytes.Equal(x, y)
}
func validateDisclosedTools(port ToolDisclosurePort, canonical, requested []json.RawMessage, names []string) error {
	allowed := selectedSchemas(canonical, names)
	for _, raw := range requested {
		name := agenttool.SchemaName(raw)
		if allowed[name] == nil || !port.Allows(name) {
			return kernel.Forbidden("Pi 模型请求包含未披露工具")
		}
	}
	return nil
}

type ModelResume struct {
	ActiveTaskID string
	LastTaskID   string
	Fingerprint  string
	Compacting   bool
}
type ModelResumeDecision struct {
	TaskID     string
	Compacting bool
	Resumed    bool
}

func ResumeModelStep(state ModelResume, fingerprint string) (ModelResumeDecision, error) {
	if state.ActiveTaskID != "" {
		if state.Compacting {
			return ModelResumeDecision{Compacting: true, Resumed: true}, nil
		}
		if state.Fingerprint != "" && state.Fingerprint != fingerprint {
			return ModelResumeDecision{Resumed: true}, kernel.Forbidden("Pi 模型步骤请求与当前在途任务不一致")
		}
		return ModelResumeDecision{TaskID: state.ActiveTaskID, Resumed: true}, nil
	}
	if state.Fingerprint != "" && state.Fingerprint == fingerprint && state.LastTaskID != "" {
		return ModelResumeDecision{TaskID: state.LastTaskID, Resumed: true}, nil
	}
	return ModelResumeDecision{}, nil
}
