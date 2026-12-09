package pi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"unicode/utf8"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/generation"
)

type cloudAgentPiCompactionSource struct {
	Messages           []map[string]any
	MessageEntryIDs    []string
	FirstKeptEntryID   string
	FirstKeptIndex     int
	ActiveLeafID       string
	SourceDigest       string
	SourceBytes        int
	CompactedTurnCount int
}

type CompactionEntry struct {
	Type             string          `json:"type"`
	ID               string          `json:"id"`
	ParentID         *string         `json:"parentId"`
	Message          json.RawMessage `json:"message"`
	Summary          string          `json:"summary"`
	FirstKeptEntryID string          `json:"firstKeptEntryId"`
	TargetID         string          `json:"targetId"`
	EditReplacement  json.RawMessage `json:"replacement"`
}

type cloudAgentPiContextMessage struct {
	EntryID string
	Value   map[string]any
}

// cloudAgentPiActiveBranch resolves the persisted Pi tree to one root-to-leaf path.
// It rejects missing parents and cycles instead of summarizing an ambiguous transcript.
func cloudAgentPiActiveBranch(entries []EntryRow, activeLeafID string) ([]CompactionEntry, error) {
	if activeLeafID == "" {
		if len(entries) == 0 {
			return nil, nil
		}
		return nil, fmt.Errorf("Pi compaction active leaf is missing")
	}
	byID := make(map[string]EntryRow, len(entries))
	for _, entry := range entries {
		if entry.EntryID == "" || entry.EntryID != strings.TrimSpace(entry.EntryID) {
			return nil, fmt.Errorf("Pi compaction entry identity is invalid")
		}
		if _, exists := byID[entry.EntryID]; exists {
			return nil, fmt.Errorf("Pi compaction entry ID is duplicated")
		}
		byID[entry.EntryID] = entry
	}
	if _, exists := byID[activeLeafID]; !exists {
		return nil, fmt.Errorf("Pi compaction active leaf does not exist")
	}
	seen := make(map[string]bool, len(entries))
	reversed := make([]CompactionEntry, 0, len(entries))
	for entryID := activeLeafID; entryID != ""; {
		if seen[entryID] {
			return nil, fmt.Errorf("Pi compaction entry tree contains a cycle")
		}
		seen[entryID] = true
		stored, exists := byID[entryID]
		if !exists {
			return nil, fmt.Errorf("Pi compaction entry parent does not exist")
		}
		var entry CompactionEntry
		if err := json.Unmarshal([]byte(stored.EntryJSON), &entry); err != nil || entry.ID != stored.EntryID {
			return nil, fmt.Errorf("Pi compaction entry JSON is invalid")
		}
		parentID := ""
		if entry.ParentID != nil {
			parentID = *entry.ParentID
		}
		if parentID != stored.ParentID {
			return nil, fmt.Errorf("Pi compaction entry parent identity does not match")
		}
		reversed = append(reversed, entry)
		entryID = parentID
	}
	branch := make([]CompactionEntry, len(reversed))
	for index := range reversed {
		branch[len(reversed)-1-index] = reversed[index]
	}
	return branch, nil
}

// cloudAgentPiCompactionSourceForBranch projects the active Pi branch into the same
// canonical message shape used by the existing Go compactor. A previous Pi compaction
// contributes its structured checkpoint plus only the messages Pi still exposes after
// its firstKeptEntryId; abandoned branches and already-compacted history are excluded.
// keepRecentTokens bounds the raw suffix the server compactor retains (see
// cloudAgentPiRetentionIndex); a native preparation replaces this boundary.
func cloudAgentPiCompactionSourceForBranch(branch []CompactionEntry, activeLeafID string, keepRecentTokens int, rules CompactionRules) (cloudAgentPiCompactionSource, error) {
	var source cloudAgentPiCompactionSource
	source.ActiveLeafID = activeLeafID
	if len(branch) == 0 || branch[len(branch)-1].ID != activeLeafID {
		return source, fmt.Errorf("Pi compaction source does not end at its active leaf")
	}
	visible, latestCompaction, err := cloudAgentPiBranchVisibleMessages(branch)
	if err != nil {
		return source, err
	}
	// Recovery context edits are append-only. Apply their latest content before
	// hashing or retaining history so abandoned attempts cannot reappear in Go.
	visible, err = cloudAgentPiApplyContextEdits(branch, visible)
	if err != nil {
		return source, err
	}
	if len(visible) == 0 {
		return source, fmt.Errorf("Pi compaction active branch has no context messages")
	}
	source.Messages = make([]map[string]any, 0, len(visible))
	for _, item := range visible {
		source.Messages = append(source.Messages, item.Value)
		source.MessageEntryIDs = append(source.MessageEntryIDs, item.EntryID)
	}
	if err := cloudAgentPiRetentionBoundary(&source, branch, visible, latestCompaction, keepRecentTokens, rules); err != nil {
		return source, err
	}
	source.CompactedTurnCount = compactionTurnCount(source.Messages, rules)
	encoded, err := json.Marshal(source.Messages)
	if err != nil {
		return source, err
	}
	source.SourceBytes = len(encoded)
	digest := sha256.Sum256(encoded)
	source.SourceDigest = hex.EncodeToString(digest[:])
	return source, nil
}

// cloudAgentPiBranchVisibleMessages returns the messages Pi still exposes on the
// branch and the index of the latest compaction entry (-1 when there is none).
func cloudAgentPiBranchVisibleMessages(branch []CompactionEntry) ([]cloudAgentPiContextMessage, int, error) {
	latestCompaction := -1
	for index := range branch {
		if branch[index].Type == "compaction" {
			latestCompaction = index
		}
	}
	visible := make([]cloudAgentPiContextMessage, 0, len(branch)+2)
	if latestCompaction >= 0 {
		compacted, err := cloudAgentPiCompactedVisibleMessages(branch, latestCompaction, visible)
		return compacted, latestCompaction, err
	}
	for _, entry := range branch {
		message, ok, err := cloudAgentPiEntryMessage(entry)
		if err != nil {
			return visible, latestCompaction, err
		}
		if ok {
			visible = append(visible, message)
		}
	}
	return visible, latestCompaction, nil
}

// cloudAgentPiCompactedVisibleMessages emits the previous compaction checkpoint and
// its acknowledgement, then the kept entries before it and every entry after it.
func cloudAgentPiCompactedVisibleMessages(branch []CompactionEntry, latestCompaction int, visible []cloudAgentPiContextMessage) ([]cloudAgentPiContextMessage, error) {
	compaction := branch[latestCompaction]
	if strings.TrimSpace(compaction.Summary) == "" || compaction.FirstKeptEntryID == "" {
		return visible, fmt.Errorf("Pi compaction boundary is incomplete")
	}
	checkpointMessage := map[string]any{"role": "user", "content": compaction.Summary}
	if _, err := agentcontext.ParseFrame(compaction.Summary); err == nil {
		checkpointMessage[agentcontext.ContextSourceKey] = "checkpoint"
	}
	visible = append(visible, cloudAgentPiContextMessage{EntryID: compaction.ID, Value: checkpointMessage})
	visible = append(visible, cloudAgentPiContextMessage{EntryID: compaction.ID, Value: map[string]any{
		"role": "assistant", "content": agentcontext.Acknowledgement,
	}})
	keepFrom := latestCompaction
	if compaction.FirstKeptEntryID != compaction.ID {
		keepFrom = -1
		for index := 0; index < latestCompaction; index++ {
			if branch[index].ID == compaction.FirstKeptEntryID {
				keepFrom = index
				break
			}
		}
		if keepFrom < 0 {
			return visible, fmt.Errorf("Pi compaction kept entry is not on the active branch")
		}
	}
	for index := keepFrom; index < latestCompaction; index++ {
		message, ok, err := cloudAgentPiEntryMessage(branch[index])
		if err != nil {
			return visible, err
		}
		if ok {
			visible = append(visible, message)
		}
	}
	for index := latestCompaction + 1; index < len(branch); index++ {
		message, ok, err := cloudAgentPiEntryMessage(branch[index])
		if err != nil {
			return visible, err
		}
		if ok {
			visible = append(visible, message)
		}
	}
	return visible, nil
}

// cloudAgentPiApplyContextEdits replaces each visible message with the content of
// its latest context edit; a null replacement removes the message.
func cloudAgentPiApplyContextEdits(branch []CompactionEntry, visible []cloudAgentPiContextMessage) ([]cloudAgentPiContextMessage, error) {
	edits := map[string]json.RawMessage{}
	originals := map[string]CompactionEntry{}
	for _, entry := range branch {
		originals[entry.ID] = entry
		if entry.Type == "context_edit" {
			edits[entry.TargetID] = entry.EditReplacement
		}
	}
	projected := make([]cloudAgentPiContextMessage, 0, len(visible))
	for _, item := range visible {
		if replacement, ok := edits[item.EntryID]; ok {
			if string(replacement) == "null" {
				continue
			}
			var edit struct {
				Content json.RawMessage `json:"content"`
			}
			original := originals[item.EntryID]
			var message map[string]json.RawMessage
			if json.Unmarshal(replacement, &edit) != nil || len(edit.Content) == 0 || original.Type != "message" || json.Unmarshal(original.Message, &message) != nil {
				return nil, fmt.Errorf("Pi compaction context replacement is invalid")
			}
			message["content"] = edit.Content
			original.Message, _ = json.Marshal(message)
			updated, visible, err := cloudAgentPiEntryMessage(original)
			if err != nil || !visible {
				return nil, fmt.Errorf("Pi compaction replacement message is invalid")
			}
			item = updated
		}
		projected = append(projected, item)
	}
	return projected, nil
}

// cloudAgentPiRetentionBoundary sets the first kept entry: the complete-turn
// boundary, moved later when keepRecentTokens retains a shorter raw suffix.
func cloudAgentPiRetentionBoundary(source *cloudAgentPiCompactionSource, branch []CompactionEntry, visible []cloudAgentPiContextMessage, latestCompaction, keepRecentTokens int, rules CompactionRules) error {
	source.FirstKeptEntryID = cloudAgentPiFirstKeptEntryID(visible, rules)
	if source.FirstKeptEntryID == "" {
		return fmt.Errorf("Pi compaction could not find a complete-turn retention boundary")
	}
	source.FirstKeptIndex = -1
	if latestCompaction >= 0 && source.FirstKeptEntryID == branch[latestCompaction].ID {
		// Pi treats the previous compaction entry as a retain-none boundary: the
		// new summary replaces its summary and only later branch messages survive.
		source.FirstKeptIndex = 2
	} else {
		for index, item := range visible {
			if item.EntryID == source.FirstKeptEntryID {
				source.FirstKeptIndex = index
				break
			}
		}
	}
	if source.FirstKeptIndex < 0 || source.FirstKeptIndex > len(visible) {
		return fmt.Errorf("Pi compaction retention boundary is not in the projected context")
	}
	start := 0
	if latestCompaction >= 0 {
		start = 2
	}
	if index := cloudAgentPiRetentionIndex(visible, start, keepRecentTokens, rules); index > source.FirstKeptIndex {
		source.FirstKeptEntryID, source.FirstKeptIndex = visible[index].EntryID, index
	}
	return nil
}

func cloudAgentPiFirstKeptEntryID(messages []cloudAgentPiContextMessage, rules CompactionRules) string {
	completed := make([]string, 0, len(messages))
	pending := ""
	for _, item := range messages {
		message := item.Value
		role := stringField(message, "role")
		if role == "user" {
			if stringField(message, agentcontext.ContextSourceKey) == "checkpoint" {
				continue
			}
			pending = item.EntryID
			continue
		}
		if role != "assistant" || pending == "" {
			continue
		}
		if cloudAgentPiHasToolCalls(message["tool_calls"]) {
			continue
		}
		completed = append(completed, pending)
		pending = ""
	}
	start := max(0, len(completed)-rules.KeepPairs)
	if start < len(completed) {
		return completed[start]
	}
	if pending != "" {
		return pending
	}
	for _, message := range messages {
		if stringField(message.Value, "role") == "user" {
			return message.EntryID
		}
	}
	if len(messages) > 0 {
		return messages[0].EntryID
	}
	return ""
}

// cloudAgentPiRetentionIndex mirrors Pi's findCutPoint for the server compactor: walk
// back from the newest message until the suffix holds keepTokens, then keep from the
// nearest user or assistant message at or after that point. Tool results are never a
// boundary, so every retained call keeps its results.
//
// Complete turns alone are not a bound: one user request can drive dozens of tool
// rounds, and "the latest two complete turns" then retains the whole branch. Pi keeps
// exactly this suffix after its summary, so an unbounded boundary leaves the next model
// request as large as the one that triggered compaction. Returns -1 when keepTokens is
// not positive or no boundary exists.
func cloudAgentPiRetentionIndex(messages []cloudAgentPiContextMessage, start, keepTokens int, rules CompactionRules) int {
	if keepTokens <= 0 {
		return -1
	}
	boundary := func(index int) bool {
		message := messages[index].Value
		role := stringField(message, "role")
		source := stringField(message, agentcontext.ContextSourceKey)
		return role == "assistant" || (role == "user" && source != "checkpoint" && !rules.IsTransient(source))
	}
	first, last := -1, -1
	for index := start; index < len(messages); index++ {
		if boundary(index) {
			if first < 0 {
				first = index
			}
			last = index
		}
	}
	if first < 0 {
		return -1
	}
	accumulated := 0
	for index := len(messages) - 1; index >= start; index-- {
		raw, _ := json.Marshal(messages[index].Value)
		accumulated += compactionEstimatedTokens(raw)
		if accumulated < keepTokens {
			continue
		}
		for candidate := index; candidate < len(messages); candidate++ {
			if boundary(candidate) {
				return candidate
			}
		}
		// Trailing tool results alone exceed the budget: keep their assistant call.
		return last
	}
	return first
}

func cloudAgentPiHasToolCalls(value any) bool {
	switch calls := value.(type) {
	case []any:
		return len(calls) > 0
	case []map[string]any:
		return len(calls) > 0
	default:
		return false
	}
}

func cloudAgentPiEntryMessage(entry CompactionEntry) (cloudAgentPiContextMessage, bool, error) {
	if entry.Type != "message" {
		return cloudAgentPiContextMessage{}, false, nil
	}
	var message struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		ToolName   string          `json:"toolName"`
		IsError    bool            `json:"isError"`
	}
	if err := json.Unmarshal(entry.Message, &message); err != nil {
		return cloudAgentPiContextMessage{}, false, fmt.Errorf("Pi compaction message is invalid")
	}
	content, err := cloudAgentPiText(message.Content)
	if err != nil {
		return cloudAgentPiContextMessage{}, false, err
	}
	role := message.Role
	value := map[string]any{"content": content}
	switch role {
	case "user":
		value["role"] = "user"
	case "assistant":
		value["role"] = "assistant"
		var blocks []map[string]any
		if err := json.Unmarshal(message.Content, &blocks); err == nil {
			calls := make([]map[string]any, 0)
			for _, block := range blocks {
				if block["type"] != "toolCall" {
					continue
				}
				args, err := json.Marshal(block["arguments"])
				if err != nil {
					return cloudAgentPiContextMessage{}, false, err
				}
				calls = append(calls, map[string]any{
					"id": stringValue(block["id"]), "type": "function",
					"function": map[string]any{"name": stringValue(block["name"]), "arguments": string(args)},
				})
			}
			if len(calls) > 0 {
				value["tool_calls"] = calls
			}
		}
	case "toolResult":
		value["role"] = "tool"
		value["tool_call_id"] = message.ToolCallID
		value["name"] = message.ToolName
		value["is_error"] = message.IsError
	default:
		return cloudAgentPiContextMessage{}, false, nil
	}
	return cloudAgentPiContextMessage{EntryID: entry.ID, Value: value}, true, nil
}

func cloudAgentPiText(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	var blocks []map[string]any
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", fmt.Errorf("Pi compaction content is invalid")
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block["type"] == "text" {
			if value := stringValue(block["text"]); value != "" {
				parts = append(parts, value)
			}
		}
	}
	return strings.Join(parts, "\n"), nil
}

type EntryRow struct {
	EntryID   string
	ParentID  string
	EntryJSON string
}
type CompactionRules struct {
	KeepPairs   int
	IsTransient func(string) bool
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}
func stringField(value map[string]any, key string) string { return generation.StringField(value, key) }
func creationMaps(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if fields, ok := item.(map[string]any); ok {
				result = append(result, fields)
			}
		}
	case []map[string]any:
		result = items
	}
	return result
}
func compactionTurnCount(messages []map[string]any, rules CompactionRules) int {
	count := 0
	for _, message := range messages {
		source := stringField(message, agentcontext.ContextSourceKey)
		if stringField(message, "role") != "user" || rules.IsTransient(source) {
			continue
		}
		if source == "checkpoint" {
			if checkpoint, err := agentcontext.ParseFrame(stringField(message, "content")); err == nil {
				if checkpoint.CompactedTurnCount > count {
					count = checkpoint.CompactedTurnCount
				}
				continue
			}
		}
		count++
	}
	return count
}
func ActiveCompactionBranch(rows []EntryRow, leaf string) ([]CompactionEntry, error) {
	return cloudAgentPiActiveBranch(rows, leaf)
}
func CompactionSourceForBranch(branch []CompactionEntry, leaf string, keepTokens int, rules CompactionRules) (json.RawMessage, error) {
	source, err := cloudAgentPiCompactionSourceForBranch(branch, leaf, keepTokens, rules)
	if err != nil {
		return nil, err
	}
	return json.Marshal(source)
}

func compactionEstimatedTokens(value []byte) int {
	ascii, nonASCII := 0, 0
	for len(value) > 0 {
		r, size := utf8.DecodeRune(value)
		if r == utf8.RuneError && size == 1 {
			ascii++
			value = value[1:]
			continue
		}
		value = value[size:]
		if r <= 127 {
			ascii++
		} else {
			nonASCII++
		}
	}
	return (ascii+3)/4 + nonASCII
}
