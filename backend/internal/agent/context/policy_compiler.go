package context

import (
	"fmt"
	"strings"
	providertext "yingce/backend/internal/provider/text"
)

const PolicyCompilerVersion = "cloud-agent-policy-compiler/v9"
const DefaultReasoning = "off"

type PolicyPart struct {
	Key   string
	Label string
	Text  string
}
type PolicySnapshot struct {
	SystemPolicyID       string `json:"systemPolicyId"`
	SystemPolicyVersion  int    `json:"systemPolicyVersion"`
	SystemPolicyHash     string `json:"systemPolicyHash"`
	MediaPolicyID        string `json:"mediaPolicyId"`
	MediaPolicyVersion   int    `json:"mediaPolicyVersion"`
	MediaPolicyHash      string `json:"mediaPolicyHash"`
	CapabilitySetVersion string `json:"capabilitySetVersion"`
	CapabilitySetHash    string `json:"capabilitySetHash"`
	ReasoningMode        string `json:"reasoningMode"`
	CompilerVersion      string `json:"compilerVersion"`
	// SystemSegments 记录编译出来的系统提示由哪些块组成。压力读数把它摊开上报，
	// 排查时不必再从提示词正文反推"系统提示里谁是画布摘要、谁是个人记忆"。
	SystemSegments []PolicySegment `json:"systemSegments,omitempty"`
}

type PolicySegment struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Bytes  int    `json:"bytes"`
	Tokens int    `json:"tokens"`
	// ScaledTokens 是按上游实测锚点比例校准后的读数；没有锚点时与 Tokens 相同
	// （编译期只记 Tokens，换算在压力读数里做，所以录制阶段它保持 0）。
	ScaledTokens int `json:"scaledTokens,omitempty"`
}

func RecordSystemSegment(policy *PolicySnapshot, key, label, text string, estimate func([]byte) int) {
	if policy == nil || strings.TrimSpace(text) == "" {
		return
	}
	segment := PolicySegment{Key: key, Label: label, Bytes: len(text), Tokens: estimate([]byte(text))}
	for index := range policy.SystemSegments {
		if policy.SystemSegments[index].Key == key {
			policy.SystemSegments[index] = segment
			return
		}
	}
	policy.SystemSegments = append(policy.SystemSegments, segment)
}

func ValidReasoningMode(mode string) bool {
	return providertext.IsLevel(mode) || mode == providertext.IntentAuto || mode == providertext.IntentDeep
}

func ReasoningEnabled(mode string) bool {
	return ValidReasoningMode(mode) && mode != providertext.LevelOff
}

func ThinkingLevel(mode string, forceOff bool) string {
	if forceOff {
		return providertext.LevelOff
	}
	if ValidReasoningMode(mode) {
		return mode
	}
	return providertext.LevelOff
}

func ReasoningMode(value string) string {
	mode := strings.ToLower(strings.TrimSpace(value))
	if ValidReasoningMode(mode) {
		return mode
	}
	return DefaultReasoning
}
func CompilePolicy(parts []PolicyPart, snapshot PolicySnapshot, estimate func([]byte) int) (string, PolicySnapshot, error) {
	var builder strings.Builder
	for _, part := range parts {
		if part.Text == "" {
			continue
		}
		builder.WriteString(part.Text)
		snapshot.SystemSegments = append(snapshot.SystemSegments, PolicySegment{Key: part.Key, Label: part.Label, Bytes: len(part.Text), Tokens: estimate([]byte(part.Text))})
	}
	text := strings.TrimSpace(builder.String())
	if text == "" {
		return "", PolicySnapshot{}, fmt.Errorf("compiled Agent policy is empty")
	}
	return text, snapshot, nil
}
