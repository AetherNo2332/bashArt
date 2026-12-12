package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type HarnessSnapshot struct {
	System       *string       `json:"system,omitempty"`
	AppendSystem *string       `json:"appendSystem,omitempty"`
	Context      []HarnessPart `json:"context"`
}

type ContractSnapshot struct {
	Version             int              `json:"version"`
	ServerPolicyHash    string           `json:"serverPolicyHash"`
	HarnessHash         string           `json:"harnessHash,omitempty"`
	Harness             *HarnessSnapshot `json:"harness,omitempty"`
	AssembledPromptHash string           `json:"assembledPromptHash,omitempty"`
	ToolSchemaVersion   string           `json:"toolSchemaVersion,omitempty"`
	ToolNames           []string         `json:"toolNames,omitempty"`
	ToolsDigest         string           `json:"toolsDigest,omitempty"`
}

func TextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

type ToolSchema struct {
	Name       string
	Parameters json.RawMessage
	Invalid    bool
}

func ToolsDigest(tools []ToolSchema) string {
	entries := make([]string, 0, len(tools))
	for _, tool := range tools {
		payload, err := json.Marshal(struct {
			Name       string          `json:"name"`
			Parameters json.RawMessage `json:"parameters"`
		}{tool.Name, tool.Parameters})
		if err != nil || tool.Invalid {
			payload = []byte("invalid:" + tool.Name)
		}
		entries = append(entries, string(payload))
	}
	sort.Strings(entries)
	hash := sha256.New()
	for _, entry := range entries {
		hash.Write([]byte(strconv.Itoa(len(entry))))
		hash.Write([]byte{':'})
		hash.Write([]byte(entry))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func HarnessMatchesSnapshot(snapshot *ContractSnapshot, hash string, parts *HarnessSnapshot) error {
	if snapshot == nil {
		return errors.New("Agent runtime first-step contract snapshot is missing")
	}
	if strings.TrimSpace(snapshot.HarnessHash) == "" {
		return nil
	}
	frozen := strings.TrimSpace(snapshot.HarnessHash)
	if strings.TrimSpace(hash) == "" {
		return errors.New("Agent runtime prompt contract is missing")
	}
	if hash != frozen {
		return errors.New("Agent runtime prompt contract changed")
	}
	if parts != nil && !HarnessEqual(snapshot.Harness, parts) {
		return errors.New("Agent runtime prompt body changed")
	}
	return nil
}

func HarnessEqual(left, right *HarnessSnapshot) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if !OptionalTextEqual(left.System, right.System) || !OptionalTextEqual(left.AppendSystem, right.AppendSystem) {
		return false
	}
	if len(left.Context) != len(right.Context) {
		return false
	}
	for index := range left.Context {
		if left.Context[index].Name != right.Context[index].Name || left.Context[index].Text != right.Context[index].Text {
			return false
		}
	}
	return true
}

func OptionalTextEqual(left, right *string) bool {
	leftText, rightText := "", ""
	if left != nil {
		leftText = *left
	}
	if right != nil {
		rightText = *right
	}
	return leftText == rightText
}

func HarnessBodyDigest(parts *HarnessSnapshot) string {
	system, appendSystem := "", ""
	var context []HarnessPart
	if parts != nil {
		if parts.System != nil {
			system = *parts.System
		}
		if parts.AppendSystem != nil {
			appendSystem = *parts.AppendSystem
		}
		context = parts.Context
	}
	hash := sha256.New()
	feed := func(label, text string) {
		hash.Write([]byte(label + ":" + strconv.Itoa(len(text)) + ":"))
		hash.Write([]byte(text))
	}
	feed("system", system)
	for _, entry := range context {
		feed("context:"+entry.Name, entry.Text)
	}
	feed("appendSystem", appendSystem)
	return hex.EncodeToString(hash.Sum(nil))
}

func ToolSchemaDrift(canonical, request []ToolSchema) error {
	authority := make(map[string]string, len(canonical))
	for _, tool := range canonical {
		name, payload := ToolSchemaIdentity(tool)
		if name != "" {
			authority[name] = payload
		}
	}
	for _, tool := range request {
		name, payload := ToolSchemaIdentity(tool)
		if expected, ok := authority[name]; name != "" && ok && expected != payload {
			return fmt.Errorf("Agent 工具 %s 的参数结构与 Go 权威定义不一致，请重新发起对话", name)
		}
	}
	return nil
}
func ToolSchemaIdentity(tool ToolSchema) (string, string) {
	if strings.TrimSpace(tool.Name) == "" {
		return "", ""
	}
	if tool.Invalid {
		return tool.Name, "invalid"
	}
	return tool.Name, string(tool.Parameters)
}
