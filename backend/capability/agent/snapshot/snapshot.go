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
	ID        string         `json:"id"`
	ParentID  *string        `json:"parent_id"`
	RunID     string         `json:"run_id"`
	Role      string         `json:"role"`
	MessageID string         `json:"message_id,omitempty"`
	Content   []recoveryPart `json:"content"`
}

type recoveryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type recoveryDoc struct {
	Format             string          `json:"format"`
	Entries            []recoveryEntry `json:"entries"`
	LeafID             *string         `json:"leaf_id"`
	InjectedMessageIDs []string        `json:"injected_message_ids"`
	ConfirmedSeq       int64           `json:"confirmed_seq"`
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

	entryID := initialEntryID
	noParent := (*string)(nil)
	leafID := entryID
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
			Format: agentprotocol.RecoveryFormat,
			Entries: []recoveryEntry{{
				ID: entryID, ParentID: noParent, RunID: in.RunID, Role: "user",
				MessageID: in.MessageID, Content: []recoveryPart{{Type: "text", Text: in.Text}},
			}},
			LeafID:             &leafID,
			InjectedMessageIDs: []string{},
			ConfirmedSeq:       0,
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
