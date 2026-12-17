// Package snapshot builds the server-owned initial run snapshot. It is a pure
// projection of an already-resolved definition, the claimed message and the
// run identity: it never reads a store, a provider or a client-supplied
// owner/scope. Every snapshot it returns has already passed the shared
// agentprotocol validator, so a malformed frozen definition can never become
// claimable work.
package snapshot

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"bashart/backend/capability/agent/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/foundation/toolapi"
)

// Input is everything the snapshot projection may read. Owner, scope,
// definition and message are supplied by the trusted scheduler from durable
// state. BudgetMicrocredits is an optional per-message ceiling that may only
// lower the definition ceiling, never raise it.
type Input struct {
	RunID              string
	SessionID          string
	OwnerUserID        string
	MessageID          string
	ScopeType          string
	ScopeID            string
	Text               string
	SelectionsJSON     string
	BudgetMicrocredits int64
	Definition         api.RunDefinition
	// Recovery carries the server-confirmed prior branch of a continuation.
	// Nil means this is the session's first run and starts a one-entry ledger.
	Recovery *RecoveryInput
}

// RecoveryPart is one ordered content part of a recovery ledger entry in the
// canonical agent-recovery/v1 shape. A text part carries Text; an asset part
// carries a pinned reference (Ref + Version + Kind image|video|audio|file) and
// optional MimeType/Alt. It never carries a URL, credentials or bytes: the
// reference is minted and authorized when the snapshot is produced.
type RecoveryPart struct {
	Type     string // "text" or "asset"
	Text     string
	Ref      string
	Version  string
	Kind     string
	MimeType string
	Alt      string
}

// RecoveryEntry is one already-confirmed ledger entry rebuilt from durable
// prior runs (messages, tool batch states, terminal text, checkpoints).
type RecoveryEntry struct {
	ID         string
	ParentID   *string
	RunID      string
	Role       string // user, injected, assistant, tool
	MessageID  string
	Content    []RecoveryPart
	ToolCalls  []RecoveryToolCall
	ToolCallID string
	Name       string
	IsError    bool
	ReceiptID  string
}

// RecoveryToolCall is one frozen assistant tool call.
type RecoveryToolCall struct {
	CallID    string
	Name      string
	Args      json.RawMessage
	ReceiptID string
}

// RecoveryCheckpoint is the confirmed compaction checkpoint to carry forward.
type RecoveryCheckpoint struct {
	ID             string
	Summary        string
	ThroughEntryID string
	ConfirmedSeq   int64
}

// RecoveryInput is the confirmed prior branch of a session continuation.
// ConfirmedSeq is the snapshot's confirmation watermark: the current Run's own
// confirmed sequence (0 for a fresh continuation). It is never a maximum over
// prior Runs, whose event sequences are independent per-Run numbers.
type RecoveryInput struct {
	Entries            []RecoveryEntry
	InjectedMessageIDs []string
	Checkpoint         *RecoveryCheckpoint
	ConfirmedSeq       int64
}

// TakeoverInput is the frozen initial snapshot of one Run plus the Run's
// durably confirmed progress when another worker takes the same Run over.
//
// Everything frozen (definition, model, tools, budget, scope, owner, input,
// history) is carried verbatim from Stored; only the recovery ledger is
// projected forward. Progress entries are appended after the stored ledger's
// active leaf with fresh entry ids and a chained parent link.
type TakeoverInput struct {
	Stored       []byte
	RunID        string
	SessionID    string
	OwnerUserID  string
	MessageID    string
	Progress     []RecoveryEntry
	Injected     bool
	Checkpoint   *RecoveryCheckpoint
	ConfirmedSeq int64
}

// Takeover projects the same-Run takeover view over the frozen initial
// snapshot. The caller has already authorized the presented lease and read the
// Run's durable events/tool batches/receipts; this method is pure and never
// interprets the frozen definition again.
func (t *T) Takeover(in TakeoverInput) ([]byte, error) {
	if t == nil {
		return nil, fmt.Errorf("agent/snapshot: nil projector")
	}
	return buildTakeover(in)
}

// Deps is empty: the snapshot projector is a pure invariant with no IO.
type Deps struct{}

// T is the immutable snapshot projector.
type T struct{}

// New returns the pure snapshot projector.
func New(deps Deps) (*T, error) {
	_ = deps
	return &T{}, nil
}

// Recovery entry ids are local to one snapshot ledger.
const initialEntryID = "e_1"

type selection struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

type modelDoc struct {
	ID              string `json:"id"`
	ContextWindow   int    `json:"context_window"`
	MaxOutputTokens int    `json:"max_output_tokens"`
}

type inputDoc struct {
	Text       string      `json:"text"`
	Selections []selection `json:"selections,omitempty"`
}

type historyDoc struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type toolDoc struct {
	Name         string          `json:"name"`
	Version      int             `json:"version"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	Write        bool            `json:"write"`
	Approval     string          `json:"approval"`
}

type budgetDoc struct {
	MaxSteps            int   `json:"max_steps"`
	MaxCostMicrocredits int64 `json:"max_cost_microcredits"`
}

type recoveryEntry struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parent_id"`
	RunID     string  `json:"run_id"`
	Role      string  `json:"role"`
	MessageID string  `json:"message_id,omitempty"`
	Content   []any   `json:"content"`
}

// textPartDoc is the canonical text content part. The text key is always
// present (an empty string is legal) so strict decoders never see a missing
// field.
type textPartDoc struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// assetPartDoc is the canonical asset content part: a pinned (ref, version,
// kind) reference with optional media metadata; no URL and no bytes.
type assetPartDoc struct {
	Type     string `json:"type"`
	Ref      string `json:"ref"`
	Version  string `json:"version"`
	Kind     string `json:"kind"`
	MimeType string `json:"mime_type,omitempty"`
	Alt      string `json:"alt,omitempty"`
}

type recoveryToolCall struct {
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Args      json.RawMessage `json:"args"`
	ReceiptID string          `json:"receipt_id,omitempty"`
}

type assistantRecoveryEntry struct {
	ID        string             `json:"id"`
	ParentID  *string            `json:"parent_id"`
	RunID     string             `json:"run_id"`
	Role      string             `json:"role"`
	Content   []any              `json:"content"`
	ToolCalls []recoveryToolCall `json:"tool_calls"`
}

type toolRecoveryEntry struct {
	ID         string  `json:"id"`
	ParentID   *string `json:"parent_id"`
	RunID      string  `json:"run_id"`
	Role       string  `json:"role"`
	Content    []any   `json:"content"`
	ToolCallID string  `json:"tool_call_id"`
	Name       string  `json:"name"`
	IsError    bool    `json:"is_error"`
	ReceiptID  string  `json:"receipt_id,omitempty"`
}

type recoveryCheckpointDoc struct {
	ID             string `json:"id"`
	Summary        string `json:"summary"`
	ThroughEntryID string `json:"through_entry_id"`
	ConfirmedSeq   int64  `json:"confirmed_seq"`
}

type recoveryDoc struct {
	Format             string                 `json:"format"`
	Entries            []any                  `json:"entries"`
	LeafID             *string                `json:"leaf_id"`
	InjectedMessageIDs []string               `json:"injected_message_ids"`
	ConfirmedSeq       int64                  `json:"confirmed_seq"`
	Checkpoint         *recoveryCheckpointDoc `json:"checkpoint,omitempty"`
}

type snapshotDoc struct {
	RunID             string       `json:"run_id"`
	SessionID         string       `json:"session_id"`
	DefinitionID      string       `json:"definition_id"`
	DefinitionVersion int          `json:"definition_version"`
	Scope             scopeDoc     `json:"scope"`
	OwnerUserID       string       `json:"owner_user_id"`
	Status            string       `json:"status"`
	Model             modelDoc     `json:"model"`
	Input             inputDoc     `json:"input"`
	History           []historyDoc `json:"history"`
	Tools             []toolDoc    `json:"tools"`
	Budget            budgetDoc    `json:"budget"`
	CancelRequested   bool         `json:"cancel_requested"`
	Recovery          *recoveryDoc `json:"recovery"`
}

type scopeDoc struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Build returns the deterministic initial snapshot JSON object. It fails closed
// when any frozen part is missing or inconsistent; history is empty on the
// first run and recovery is the single executable branch source.
func (t *T) Build(in Input) ([]byte, error) {
	if t == nil {
		return nil, fmt.Errorf("agent/snapshot: nil projector")
	}
	return buildSnapshot(in)
}

func buildSnapshot(in Input) ([]byte, error) {
	def := in.Definition
	if strings.TrimSpace(in.RunID) == "" || strings.TrimSpace(in.SessionID) == "" ||
		strings.TrimSpace(in.OwnerUserID) == "" || strings.TrimSpace(in.MessageID) == "" {
		return nil, fmt.Errorf("agent/snapshot: run, session, owner and message ids are required")
	}
	if strings.TrimSpace(in.ScopeType) == "" || strings.TrimSpace(in.ScopeID) == "" {
		return nil, fmt.Errorf("agent/snapshot: an effective scope is required")
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, fmt.Errorf("agent/snapshot: message text is required")
	}
	if strings.TrimSpace(def.ID) == "" || def.Version < 1 {
		return nil, fmt.Errorf("agent/snapshot: definition id and version are required")
	}
	if strings.TrimSpace(def.ModelID) == "" {
		return nil, fmt.Errorf("agent/snapshot: definition model is required")
	}
	if def.MaxSteps < 1 || def.MaxCostMicrocredits < 0 {
		return nil, fmt.Errorf("agent/snapshot: definition budget is invalid")
	}
	if def.MaxTokensPerStep < 1 || def.ModelContextWindow < def.MaxTokensPerStep {
		return nil, fmt.Errorf("agent/snapshot: definition model limits are invalid")
	}
	budget := def.MaxCostMicrocredits
	if in.BudgetMicrocredits < 0 {
		return nil, fmt.Errorf("agent/snapshot: budget must not be negative")
	}
	if in.BudgetMicrocredits > 0 {
		if def.MaxCostMicrocredits > 0 && in.BudgetMicrocredits > def.MaxCostMicrocredits {
			return nil, fmt.Errorf("agent/snapshot: message budget exceeds the definition ceiling")
		}
		budget = in.BudgetMicrocredits
	}

	selections, err := decodeSelections(in.SelectionsJSON)
	if err != nil {
		return nil, err
	}
	tools, err := buildTools(def)
	if err != nil {
		return nil, err
	}

	leafID := initialEntryID
	entries := make([]any, 0, 8)
	injected := []string{}
	confirmed := int64(0)
	var checkpoint *recoveryCheckpointDoc
	if in.Recovery == nil {
		entries = append(entries, recoveryEntry{
			ID: initialEntryID, ParentID: nil, RunID: in.RunID, Role: "user",
			MessageID: in.MessageID, Content: []any{textPartDoc{Type: "text", Text: in.Text}},
		})
	} else {
		if in.Recovery.ConfirmedSeq < 0 {
			return nil, fmt.Errorf("agent/snapshot: recovery confirmed seq is invalid")
		}
		confirmed = in.Recovery.ConfirmedSeq
		ids := map[string]bool{}
		messageIDs := map[string]bool{}
		maxIndex := 0
		lastID := ""
		for _, e := range in.Recovery.Entries {
			id := strings.TrimSpace(e.ID)
			if id == "" || ids[id] {
				return nil, fmt.Errorf("agent/snapshot: recovery entry id is empty or duplicated")
			}
			if strings.HasPrefix(id, "e_") {
				if n, err := strconv.Atoi(strings.TrimPrefix(id, "e_")); err == nil && n > maxIndex {
					maxIndex = n
				}
			}
			ids[id] = true
			e.ID = id
			doc, err := encodeRecoveryEntry(e)
			if err != nil {
				return nil, err
			}
			if e.Role == "user" || e.Role == "injected" {
				if e.MessageID != "" {
					messageIDs[e.MessageID] = true
				}
			}
			entries = append(entries, doc)
			lastID = id
		}
		if len(entries) > 0 {
			for _, id := range in.Recovery.InjectedMessageIDs {
				if !messageIDs[id] {
					return nil, fmt.Errorf("agent/snapshot: injected message id %q is not on the prior branch", id)
				}
				injected = append(injected, id)
			}
		} else if len(in.Recovery.InjectedMessageIDs) > 0 {
			return nil, fmt.Errorf("agent/snapshot: injected message ids need prior entries")
		}
		if in.Recovery.Checkpoint != nil {
			cp := in.Recovery.Checkpoint
			through := cp.ThroughEntryID
			// A checkpoint persisted with the index basis recorded by the
			// worker (index:N) is resolved to the real ledger entry id.
			if strings.HasPrefix(through, "index:") {
				n, err := strconv.Atoi(strings.TrimPrefix(through, "index:"))
				if err != nil || n < 0 || n >= len(in.Recovery.Entries) {
					return nil, fmt.Errorf("agent/snapshot: checkpoint through entry %q is outside the prior branch", through)
				}
				through = in.Recovery.Entries[n].ID
			}
			if strings.TrimSpace(cp.ID) == "" || strings.TrimSpace(cp.Summary) == "" || !ids[through] {
				return nil, fmt.Errorf("agent/snapshot: checkpoint through entry %q is not on the active branch", cp.ThroughEntryID)
			}
			if cp.ConfirmedSeq < 0 {
				return nil, fmt.Errorf("agent/snapshot: checkpoint confirmed seq is invalid")
			}
			if cp.ConfirmedSeq > confirmed {
				return nil, fmt.Errorf("agent/snapshot: checkpoint confirmed seq %d is ahead of the snapshot watermark %d", cp.ConfirmedSeq, confirmed)
			}
			checkpoint = &recoveryCheckpointDoc{ID: cp.ID, Summary: cp.Summary,
				ThroughEntryID: through, ConfirmedSeq: cp.ConfirmedSeq}
		}
		nextID := fmt.Sprintf("e_%d", maxIndex+1)
		var parent *string
		if lastID != "" {
			p := lastID
			parent = &p
		}
		entries = append(entries, recoveryEntry{
			ID: nextID, ParentID: parent, RunID: in.RunID, Role: "user",
			MessageID: in.MessageID, Content: []any{textPartDoc{Type: "text", Text: in.Text}},
		})
		leafID = nextID
	}
	doc := snapshotDoc{
		RunID:             in.RunID,
		SessionID:         in.SessionID,
		DefinitionID:      def.ID,
		DefinitionVersion: def.Version,
		Scope:             scopeDoc{Type: in.ScopeType, ID: in.ScopeID},
		OwnerUserID:       in.OwnerUserID,
		Status:            "running",
		Model: modelDoc{ID: def.ModelID, ContextWindow: def.ModelContextWindow,
			MaxOutputTokens: def.MaxTokensPerStep},
		Input:           inputDoc{Text: in.Text, Selections: selections},
		History:         []historyDoc{},
		Tools:           tools,
		Budget:          budgetDoc{MaxSteps: def.MaxSteps, MaxCostMicrocredits: budget},
		CancelRequested: false,
		Recovery: &recoveryDoc{
			Format:             agentprotocol.RecoveryFormat,
			Entries:            entries,
			LeafID:             &leafID,
			InjectedMessageIDs: injected,
			ConfirmedSeq:       confirmed,
			Checkpoint:         checkpoint,
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("agent/snapshot: encode snapshot: %w", err)
	}
	frame, err := json.Marshal(struct {
		Type     string          `json:"type"`
		Protocol string          `json:"protocol"`
		Snapshot json.RawMessage `json:"snapshot"`
	}{Type: agentprotocol.TypeSnapshotResult, Protocol: agentprotocol.Protocol, Snapshot: body})
	if err != nil {
		return nil, fmt.Errorf("agent/snapshot: encode validation frame: %w", err)
	}
	if err := agentprotocol.Validate(frame); err != nil {
		return nil, fmt.Errorf("agent/snapshot: snapshot violates agentprotocol: %w", err)
	}
	return body, nil
}

// encodeRecoveryEntry validates one RecoveryEntry and projects it into the
// canonical agent-recovery/v1 JSON shape. Build and the same-Run takeover
// projection share it so text and pinned-asset parts follow one declaration.
func encodeRecoveryEntry(e RecoveryEntry) (any, error) {
	id := strings.TrimSpace(e.ID)
	if id == "" {
		return nil, fmt.Errorf("agent/snapshot: recovery entry id is empty")
	}
	content, err := encodeRecoveryParts(e.Content)
	if err != nil {
		return nil, err
	}
	switch e.Role {
	case "user", "injected":
		return recoveryEntry{ID: id, ParentID: e.ParentID, RunID: e.RunID,
			Role: e.Role, MessageID: e.MessageID, Content: content}, nil
	case "assistant":
		calls := make([]recoveryToolCall, 0, len(e.ToolCalls))
		seenCall := map[string]bool{}
		for _, c := range e.ToolCalls {
			if strings.TrimSpace(c.CallID) == "" || strings.TrimSpace(c.Name) == "" || seenCall[c.CallID] {
				return nil, fmt.Errorf("agent/snapshot: recovery tool call is invalid")
			}
			seenCall[c.CallID] = true
			args := json.RawMessage(c.Args)
			if len(args) == 0 || !json.Valid(args) || args[0] != '{' {
				args = json.RawMessage(`{}`)
			}
			calls = append(calls, recoveryToolCall{CallID: c.CallID, Name: c.Name, Args: args, ReceiptID: c.ReceiptID})
		}
		return assistantRecoveryEntry{ID: id, ParentID: e.ParentID, RunID: e.RunID,
			Role: "assistant", Content: content, ToolCalls: calls}, nil
	case "tool":
		if strings.TrimSpace(e.ToolCallID) == "" || strings.TrimSpace(e.Name) == "" {
			return nil, fmt.Errorf("agent/snapshot: recovery tool entry is invalid")
		}
		return toolRecoveryEntry{ID: id, ParentID: e.ParentID, RunID: e.RunID,
			Role: "tool", Content: content, ToolCallID: e.ToolCallID, Name: e.Name,
			IsError: e.IsError, ReceiptID: e.ReceiptID}, nil
	default:
		return nil, fmt.Errorf("agent/snapshot: recovery entry role %q is invalid", e.Role)
	}
}

// encodeRecoveryParts validates ordered text/asset content parts. Empty
// content encodes as [] (never null), and an asset part must carry a pinned
// reference and one of the canonical asset kinds.
func encodeRecoveryParts(parts []RecoveryPart) ([]any, error) {
	out := make([]any, 0, len(parts))
	for i, p := range parts {
		part, err := encodeRecoveryPart(p)
		if err != nil {
			return nil, fmt.Errorf("agent/snapshot: recovery content part %d: %w", i, err)
		}
		out = append(out, part)
	}
	return out, nil
}

func encodeRecoveryPart(p RecoveryPart) (any, error) {
	switch p.Type {
	case "", "text":
		if p.Ref != "" || p.Version != "" || p.Kind != "" || p.MimeType != "" || p.Alt != "" {
			return nil, fmt.Errorf("asset fields require type \"asset\"")
		}
		return textPartDoc{Type: "text", Text: p.Text}, nil
	case "asset":
		if strings.TrimSpace(p.Ref) == "" {
			return nil, fmt.Errorf("asset part ref is required")
		}
		if strings.TrimSpace(p.Version) == "" {
			return nil, fmt.Errorf("asset part version is required")
		}
		switch p.Kind {
		case "image", "video", "audio", "file":
		default:
			return nil, fmt.Errorf("asset part kind %q is invalid", p.Kind)
		}
		if p.MimeType != "" && strings.TrimSpace(p.MimeType) == "" {
			return nil, fmt.Errorf("asset part mime_type must not be blank")
		}
		if p.Alt != "" && strings.TrimSpace(p.Alt) == "" {
			return nil, fmt.Errorf("asset part alt must not be blank")
		}
		return assetPartDoc{Type: "asset", Ref: p.Ref, Version: p.Version, Kind: p.Kind,
			MimeType: p.MimeType, Alt: p.Alt}, nil
	default:
		return nil, fmt.Errorf("unsupported content part type %q", p.Type)
	}
}

func decodeSelections(raw string) ([]selection, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var out []selection
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("agent/snapshot: selections must be a json array: %w", err)
	}
	for _, sel := range out {
		if strings.TrimSpace(sel.ID) == "" || strings.TrimSpace(sel.Kind) == "" || strings.TrimSpace(sel.Ref) == "" {
			return nil, fmt.Errorf("agent/snapshot: every selection needs id, kind and ref")
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	if out == nil {
		return nil, fmt.Errorf("agent/snapshot: selections must be a json array")
	}
	return out, nil
}

// EffectiveSkills pins the skill ids of one run to exact versions from the
// resolved definition. A requested id outside the frozen definition is a
// definition mismatch, never silently dropped. An empty request means the
// definition's full skill set. The result is the canonical JSON stored in the
// run row.
func (t *T) EffectiveSkills(def api.RunDefinition, requestedJSON string) (string, error) {
	if t == nil {
		return "", fmt.Errorf("agent/snapshot: nil projector")
	}
	return effectiveSkills(def, requestedJSON)
}

func effectiveSkills(def api.RunDefinition, requestedJSON string) (string, error) {
	canonical := make([]string, 0, len(def.SkillIDs)+len(def.Skills))
	seen := map[string]bool{}
	for _, raw := range def.SkillIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			return "", fmt.Errorf("agent/snapshot: definition skill id must not be empty")
		}
		if !seen[id] {
			canonical = append(canonical, id)
			seen[id] = true
		}
	}
	for _, sk := range def.Skills {
		if strings.TrimSpace(sk.ID) == "" || sk.Version < 1 {
			return "", fmt.Errorf("agent/snapshot: definition contains an invalid skill version")
		}
		id := fmt.Sprintf("%s@v%d", sk.ID, sk.Version)
		if !seen[id] {
			canonical = append(canonical, id)
			seen[id] = true
		}
	}
	allowed := make(map[string]bool, len(canonical))
	for _, id := range canonical {
		allowed[id] = true
	}
	requested := []string{}
	raw := strings.TrimSpace(requestedJSON)
	if raw != "" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &requested); err != nil {
			return "", fmt.Errorf("agent/snapshot: skill ids must be a json string array: %w", err)
		}
	}
	if len(requested) == 0 {
		requested = canonical
	}
	for _, id := range requested {
		if strings.TrimSpace(id) == "" || !allowed[id] {
			return "", fmt.Errorf("agent/snapshot: skill %q is not admitted by the frozen definition", id)
		}
	}
	body, err := json.Marshal(requested)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func buildTools(def api.RunDefinition) ([]toolDoc, error) {
	allowed := make(map[string]bool, len(def.ToolNames))
	for _, name := range def.ToolNames {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("agent/snapshot: definition tool name must not be empty")
		}
		if allowed[name] {
			return nil, fmt.Errorf("agent/snapshot: duplicate definition tool %q", name)
		}
		allowed[name] = true
	}
	specs := append([]toolapi.Spec(nil), def.Tools...)
	sort.Slice(specs, func(i, j int) bool { return string(specs[i].Name) < string(specs[j].Name) })
	out := make([]toolDoc, 0, len(specs))
	seen := map[string]bool{}
	for _, spec := range specs {
		name := string(spec.Name)
		if strings.TrimSpace(name) == "" || spec.Version < 1 {
			return nil, fmt.Errorf("agent/snapshot: invalid tool spec name/version")
		}
		if seen[name] {
			return nil, fmt.Errorf("agent/snapshot: duplicate tool %q", name)
		}
		seen[name] = true
		if len(allowed) > 0 && !allowed[name] {
			return nil, fmt.Errorf("agent/snapshot: tool %q is not admitted by the definition", name)
		}
		switch spec.Approval {
		case toolapi.ApprovalNone, toolapi.ApprovalAlways, toolapi.ApprovalByPolicy:
		default:
			return nil, fmt.Errorf("agent/snapshot: tool %q has an invalid approval policy", name)
		}
		if spec.Write && spec.Approval == toolapi.ApprovalNone {
			return nil, fmt.Errorf("agent/snapshot: write tool %q needs an approval policy", name)
		}
		if len(spec.InputSchema) > 0 && !json.Valid(spec.InputSchema) {
			return nil, fmt.Errorf("agent/snapshot: tool %q input_schema is not valid json", name)
		}
		if len(spec.OutputSchema) > 0 && !json.Valid(spec.OutputSchema) {
			return nil, fmt.Errorf("agent/snapshot: tool %q output_schema is not valid json", name)
		}
		doc := toolDoc{
			Name: name, Version: spec.Version, InputSchema: append(json.RawMessage(nil), spec.InputSchema...),
			OutputSchema: append(json.RawMessage(nil), spec.OutputSchema...),
			Write:        spec.Write, Approval: spec.Approval.String(),
		}
		if doc.InputSchema == nil {
			doc.InputSchema = json.RawMessage("null")
		}
		out = append(out, doc)
	}
	for name := range allowed {
		if !seen[name] {
			return nil, fmt.Errorf("agent/snapshot: admitted tool %q has no frozen spec", name)
		}
	}
	return out, nil
}
