// Package http is the management surface of capability/agent. send.go holds
// the trusted send entry: authorize the caller, check the enabled scope,
// resolve the exact server-owned definition and its tool/skill/model limits,
// then commit the first send or continuation through the store's single atomic
// transaction. A first send returns no RunID and never creates a Run.
package http

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
)

// SendDeps is the complete dependency statement of the send entry.
type SendDeps struct {
	Store       *store.S
	Definitions api.DefinitionResolver
	Scopes      api.ScopeGate
	Authorizer  api.Authorizer
}

// SendService is the immutable send facade.
type SendService struct {
	deps SendDeps
	snap *snapshot.T
}

// NewSend validates the dependency statement.
func NewSend(deps SendDeps) (*SendService, error) {
	if deps.Store == nil || deps.Definitions == nil || deps.Scopes == nil || deps.Authorizer == nil {
		return nil, errors.New("agent/http: SendDeps requires Store, Definitions, Scopes and Authorizer")
	}
	snap, err := snapshot.New(snapshot.Deps{})
	if err != nil {
		return nil, err
	}
	return &SendService{deps: deps, snap: snap}, nil
}

type sendFingerprintBody struct {
	Scope              dto.ScopeRef    `json:"scope"`
	SessionID          string          `json:"session_id"`
	Text               string          `json:"text"`
	Selections         []dto.Selection `json:"selections"`
	ModelID            string          `json:"model_id"`
	SkillIDs           []string        `json:"skill_ids"`
	BudgetMicrocredits int64           `json:"budget_microcredits"`
	QueueMode          string          `json:"queue_mode"`
}

func sendFingerprint(req dto.SendRequest) (string, error) {
	selections := req.Selections
	if selections == nil {
		selections = []dto.Selection{}
	}
	skills := req.SkillIDs
	if skills == nil {
		skills = []string{}
	}
	body, err := json.Marshal(sendFingerprintBody{
		Scope: req.Scope, SessionID: req.SessionID, Text: req.Text, Selections: selections,
		ModelID: req.ModelID, SkillIDs: skills, BudgetMicrocredits: req.BudgetMicrocredits, QueueMode: req.QueueMode,
	})
	if err != nil {
		return "", fmt.Errorf("%w: send fingerprint: %v", api.ErrInvalid, err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

func validateSend(req dto.SendRequest) error {
	if strings.TrimSpace(req.Caller.UserID) == "" {
		return api.ErrDenied
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" || strings.TrimSpace(req.Text) == "" {
		return fmt.Errorf("%w: idempotency key and text are required", api.ErrInvalid)
	}
	for _, sel := range req.Selections {
		if strings.TrimSpace(sel.ID) == "" || strings.TrimSpace(sel.Kind) == "" || strings.TrimSpace(sel.Ref) == "" {
			return fmt.Errorf("%w: every selection needs id, kind and ref", api.ErrInvalid)
		}
	}
	if req.BudgetMicrocredits < 0 {
		return fmt.Errorf("%w: budget must not be negative", api.ErrInvalid)
	}
	return nil
}

// resolve admits the request only through the server-owned definition and the
// enabled scope. Requested model/skills/budget may lower or select within the
// definition but can never raise its ceiling.
func (t *SendService) resolve(ctx context.Context, owner string, scope dto.ScopeRef, defID string, defVersion int, req dto.SendRequest) (api.RunDefinition, string, error) {
	caller := dto.Caller{UserID: owner}
	if err := t.deps.Scopes.CheckScope(ctx, caller, scope); err != nil {
		return api.RunDefinition{}, "", err
	}
	def, err := t.deps.Definitions.Resolve(ctx, api.ResolveDefinitionRequest{
		Scope: scope, DefinitionID: defID, Version: defVersion,
	})
	if err != nil {
		if errors.Is(err, api.ErrDefinitionNotFound) && defVersion > 0 {
			return api.RunDefinition{}, "", fmt.Errorf("%w: %v", api.ErrDefinitionMismatch, err)
		}
		return api.RunDefinition{}, "", err
	}
	if defVersion > 0 && (def.ID != defID || def.Version != defVersion) {
		return api.RunDefinition{}, "", fmt.Errorf("%w: definition binding does not match its resolved version", api.ErrDefinitionMismatch)
	}
	if strings.TrimSpace(req.ModelID) != "" && req.ModelID != def.ModelID {
		return api.RunDefinition{}, "", fmt.Errorf("%w: model %q is not allowed by this definition", api.ErrDefinitionMismatch, req.ModelID)
	}
	if req.BudgetMicrocredits > 0 && def.MaxCostMicrocredits > 0 && req.BudgetMicrocredits > def.MaxCostMicrocredits {
		return api.RunDefinition{}, "", fmt.Errorf("%w: budget exceeds the definition ceiling", api.ErrBudgetExhausted)
	}
	requestedSkills := req.SkillIDs
	if requestedSkills == nil {
		requestedSkills = []string{}
	}
	rawSkills, err := json.Marshal(requestedSkills)
	if err != nil {
		return api.RunDefinition{}, "", fmt.Errorf("%w: skill ids: %v", api.ErrInvalid, err)
	}
	skills, err := t.snap.EffectiveSkills(def, string(rawSkills))
	if err != nil {
		return api.RunDefinition{}, "", fmt.Errorf("%w: %v", api.ErrDefinitionMismatch, err)
	}
	return def, skills, nil
}

// Send commits one first send or continuation. A replayed idempotency key
// returns the original receipt (without a RunID); it never enqueues twice.
func (t *SendService) Send(ctx context.Context, req dto.SendRequest) (dto.SendResult, error) {
	if t == nil {
		return dto.SendResult{}, errors.New("agent/http: nil send facade")
	}
	if err := validateSend(req); err != nil {
		return dto.SendResult{}, err
	}
	fingerprint, err := sendFingerprint(req)
	if err != nil {
		return dto.SendResult{}, err
	}
	// A committed first send answers retries from its durable receipt before
	// re-resolving a definition that may legitimately have moved on.
	if replay, ok, err := t.deps.Store.LookupSendReplay(ctx, req.Caller.UserID, req.IdempotencyKey, fingerprint); err != nil {
		if errors.Is(err, store.ErrIdempotencyReuse) {
			return dto.SendResult{}, api.ErrIdempotencyReuse
		}
		return dto.SendResult{}, err
	} else if ok {
		return dto.SendResult{SessionID: replay.SessionID, MessageID: replay.MessageID,
			Revision: replay.Revision, Replayed: true}, nil
	}

	scope := req.Scope
	defID, defVersion := "", 0
	if req.SessionID != "" {
		sess, err := t.deps.Store.GetSession(ctx, req.Caller.UserID, req.SessionID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return dto.SendResult{}, api.ErrNotFound
			}
			return dto.SendResult{}, err
		}
		if sess.Status != "active" || sess.DeletedAt != nil {
			return dto.SendResult{}, fmt.Errorf("%w: session is not active", api.ErrConflict)
		}
		if strings.TrimSpace(scope.Type) != "" && (scope.Type != sess.ScopeType || scope.ID != sess.ScopeID) {
			return dto.SendResult{}, fmt.Errorf("%w: scope does not match the session", api.ErrConflict)
		}
		scope = dto.ScopeRef{Type: sess.ScopeType, ID: sess.ScopeID}
		defID, defVersion = sess.DefinitionID, sess.DefinitionVersion
	} else {
		if strings.TrimSpace(scope.Type) == "" || strings.TrimSpace(scope.ID) == "" {
			return dto.SendResult{}, fmt.Errorf("%w: first send requires a scope", api.ErrInvalid)
		}
	}
	if err := t.deps.Authorizer.Authorize(ctx, req.Caller, api.ActionWriteSession, api.AuthTarget{
		Scope: scope, SessionID: req.SessionID, OwnerUserID: req.Caller.UserID,
	}); err != nil {
		return dto.SendResult{}, err
	}
	def, skills, err := t.resolve(ctx, req.Caller.UserID, scope, defID, defVersion, req)
	if err != nil {
		return dto.SendResult{}, err
	}
	budget := req.BudgetMicrocredits
	if budget == 0 {
		budget = def.MaxCostMicrocredits
	}
	mode := req.QueueMode
	if mode == "" {
		mode = "queue"
	}
	out, err := t.deps.Store.SendFirst(ctx, store.SendInput{
		UserID: req.Caller.UserID, ScopeType: scope.Type, ScopeID: scope.ID,
		SessionID: req.SessionID, IdempotencyKey: req.IdempotencyKey, Fingerprint: fingerprint,
		Text: req.Text, SelectionsJSON: marshalSelections(req.Selections), ModelID: def.ModelID,
		SkillIDsJSON: skills, BudgetMicrocredits: budget, Mode: mode,
		DefinitionID: def.ID, DefinitionVersion: def.Version,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrIdempotencyReuse):
			return dto.SendResult{}, api.ErrIdempotencyReuse
		case errors.Is(err, store.ErrOwnerInactive):
			return dto.SendResult{}, fmt.Errorf("%w: %v", api.ErrDenied, err)
		case errors.Is(err, store.ErrConflict):
			return dto.SendResult{}, fmt.Errorf("%w: %v", api.ErrConflict, err)
		case errors.Is(err, store.ErrNotFound):
			return dto.SendResult{}, api.ErrNotFound
		}
		return dto.SendResult{}, err
	}
	return dto.SendResult{SessionID: out.SessionID, MessageID: out.MessageID,
		Revision: out.Revision, Replayed: out.Replayed}, nil
}

func marshalSelections(selections []dto.Selection) string {
	if len(selections) == 0 {
		return "[]"
	}
	body, err := json.Marshal(selections)
	if err != nil {
		return "[]"
	}
	return string(body)
}
