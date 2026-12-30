package internal

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/redact"
	fsubmission "bashart/backend/foundation/submission"
)

// ValidatePrincipal rejects anything that is not a live user-owned subject.
func ValidatePrincipal(p api.Principal) error {
	if strings.TrimSpace(p.UserID) == "" {
		return fmt.Errorf("%w: principal user_id is required", api.ErrInvalid)
	}
	if p.OwnerKind != "user" {
		return fmt.Errorf("%w: principal owner_kind must be user", api.ErrInvalid)
	}
	if strings.TrimSpace(p.Actor) == "" {
		return fmt.Errorf("%w: principal actor is required", api.ErrInvalid)
	}
	return nil
}

// ValidateGrant requires the authorizer to supply a live control grant that is
// bound to a concrete subject and carries at least one capability. The task
// scheme persists Subject and Capabilities verbatim, so neither is defaulted.
func ValidateGrant(g api.TaskControlGrant, now time.Time) error {
	if strings.TrimSpace(g.ID) == "" {
		return fmt.Errorf("%w: control grant id is required", api.ErrDenied)
	}
	if strings.TrimSpace(g.Subject) == "" {
		return fmt.Errorf("%w: control grant subject is required", api.ErrDenied)
	}
	capabilities := 0
	for _, capability := range g.Capabilities {
		if strings.TrimSpace(string(capability)) != "" {
			capabilities++
		}
	}
	if capabilities == 0 {
		return fmt.Errorf("%w: control grant capabilities are required", api.ErrDenied)
	}
	if g.ExpiresAt.IsZero() || !g.ExpiresAt.After(now) {
		return fmt.Errorf("%w: control grant is expired", api.ErrDenied)
	}
	return nil
}

// ValidateSubmission enforces the closed request shape before authorization.
func ValidateSubmission(s api.Submission) error {
	if strings.TrimSpace(s.Target.Kind) == "" || strings.TrimSpace(s.Target.ID) == "" {
		return fmt.Errorf("%w: target kind and id are required", api.ErrInvalid)
	}
	if strings.TrimSpace(s.ConsumerKind) == "" {
		return fmt.Errorf("%w: consumer_kind is required", api.ErrInvalid)
	}
	key := strings.TrimSpace(s.IdempotencyKey)
	if key == "" {
		return fmt.Errorf("%w: idempotency_key is required", api.ErrInvalid)
	}
	if len([]rune(key)) > 160 {
		return fmt.Errorf("%w: idempotency_key exceeds 160 characters", api.ErrInvalid)
	}
	if err := ValidateIntent(s.Intent); err != nil {
		return err
	}
	return ValidateSnapshot(s)
}

// ValidateSnapshot checks the optional generic frozen submission. A snapshot
// must already be frozen (non-empty fingerprint) and satisfy the foundation
// contract; task never recomputes or rewrites it.
func ValidateSnapshot(s api.Submission) error {
	if s.Snapshot == nil {
		return nil
	}
	if err := fsubmission.Validate(*s.Snapshot); err != nil {
		return fmt.Errorf("%w: submission snapshot: %v", api.ErrInvalid, err)
	}
	if strings.TrimSpace(s.Snapshot.Fingerprint) == "" {
		return fmt.Errorf("%w: submission snapshot must be frozen with a fingerprint", api.ErrInvalid)
	}
	return nil
}

// ValidateSnapshotOwner refuses a snapshot minted for another owner scope: a
// caller may only submit a frozen snapshot that belongs to its own principal.
func ValidateSnapshotOwner(s api.Submission, userID string) error {
	if s.Snapshot == nil {
		return nil
	}
	if strings.TrimSpace(s.Snapshot.OwnerScope) == "" || s.Snapshot.OwnerScope != userID {
		return fmt.Errorf("%w: submission snapshot ownerScope does not match principal", api.ErrInvalid)
	}
	return nil
}

// ValidateIntent validates generation intent and the actor-supplied cost cap.
func ValidateIntent(i api.Intent) error {
	capability := strings.ToLower(strings.TrimSpace(i.Capability))
	if TypeForCapability(capability) == "" {
		return fmt.Errorf("%w: capability %q is not supported", api.ErrInvalid, i.Capability)
	}
	// A control lease (agent.run) is a non-billing execution lease: it has no
	// model route and no generation prompt to freeze. The injected preparer
	// still has to declare the plan unbilled explicitly.
	if capability != "agent.run" && strings.TrimSpace(i.Model) == "" {
		return fmt.Errorf("%w: logical model is required", api.ErrInvalid)
	}
	// agent.model_step carries its frozen request object in Options["request"];
	// it does not carry a generation prompt.
	if strings.TrimSpace(i.Prompt) == "" && capability != "image" &&
		capability != "agent.model_step" && capability != "agent.run" {
		return fmt.Errorf("%w: prompt is required", api.ErrInvalid)
	}
	if len(i.References) > 20 {
		return fmt.Errorf("%w: too many references", api.ErrInvalid)
	}
	for _, ref := range i.References {
		if strings.TrimSpace(ref.ResourceID) == "" {
			return fmt.Errorf("%w: reference resource_id is required", api.ErrInvalid)
		}
	}
	if i.MaxChargeMicrocredits < 0 {
		return fmt.Errorf("%w: max_charge_microcredits must be non-negative", api.ErrInvalid)
	}
	return nil
}

// TypeForCapability is the single task-type naming rule. The legacy media
// capabilities keep their canvas_* names; the two agent task families keep
// the frozen names the agent worker scope matches verbatim.
func TypeForCapability(capability string) string {
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "text", "image", "video", "audio":
		return "canvas_" + strings.ToLower(strings.TrimSpace(capability))
	case "agent.run":
		return "agent_run"
	case "agent.model_step":
		return "agent_model_step"
	default:
		return ""
	}
}

// KeyHash scopes an idempotency key to the authenticated user. It is the
// single idempotency-key hash rule (foundation/id.HashHex, length-prefixed):
// the parts cannot collide across boundaries, unlike a "\x00" join where
// ("ab","c") and ("a","bc") hash identically.
func KeyHash(userID, key string) string {
	return id.HashHex("task.idempotency", userID, strings.TrimSpace(key))
}

// Fingerprint is the canonical, field-sensitive request fingerprint. The
// transport idempotency fields are excluded; two replays of one logical request
// must hash identically.
func Fingerprint(s api.Submission) (string, error) {
	snapshotFingerprint := ""
	if s.Snapshot != nil {
		snapshotFingerprint = s.Snapshot.Fingerprint
	}
	value := struct {
		Target              api.Target        `json:"target"`
		ConsumerKind        string            `json:"consumer_kind"`
		WorkbenchKind       string            `json:"workbench_kind"`
		Application         string            `json:"application"`
		BusinessRef         string            `json:"business_ref"`
		Metadata            map[string]string `json:"metadata"`
		Intent              api.Intent        `json:"intent"`
		SnapshotFingerprint string            `json:"snapshot_fingerprint,omitempty"`
	}{
		Target: s.Target, ConsumerKind: s.ConsumerKind, WorkbenchKind: s.WorkbenchKind,
		Application: s.Application, BusinessRef: s.BusinessRef, Metadata: s.Metadata, Intent: s.Intent,
		SnapshotFingerprint: snapshotFingerprint,
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("%w: cannot encode submission fingerprint", api.ErrInvalid)
	}
	return id.HashHex("task.fingerprint", string(encoded)), nil
}

// ProtectText removes credential shapes before any text reaches storage. The
// only sanitizer is foundation/redact.Text: bearer tokens, key=value
// credentials (token/password/secret/api_key/client_secret/secret_key/
// api_secret/session_token/id_token…) and URL userinfo/query are its contract,
// so task never maintains a second sensitive-word list or regexp set.
func ProtectText(value string) string {
	return redact.Text(value)
}

// ProtectJSON redacts sensitive map keys recursively and scrubs credentials in
// surviving string values. Invalid JSON falls back to text scrubbing.
func ProtectJSON(raw json.RawMessage) json.RawMessage {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return json.RawMessage(ProtectText(string(raw)))
	}
	decoded = redactValue(decoded)
	encoded, err := json.Marshal(decoded)
	if err != nil {
		return json.RawMessage(ProtectText(string(raw)))
	}
	return json.RawMessage(encoded)
}

func redactValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			lower := strings.ToLower(key)
			// max_output_tokens is a generation bound (a number), not a
			// credential: the agent model-step request schema names it and a
			// frozen step must keep it.
			if lower == "max_output_tokens" {
				if _, ok := child.(float64); ok {
					out[key] = child
					continue
				}
			}
			if strings.Contains(lower, "password") || strings.Contains(lower, "secret") ||
				strings.Contains(lower, "token") || strings.Contains(lower, "api_key") ||
				strings.Contains(lower, "apikey") || lower == "authorization" || lower == "cookie" {
				out[key] = redact.Placeholder
				continue
			}
			out[key] = redactValue(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			out[i] = redactValue(child)
		}
		return out
	case string:
		return ProtectText(typed)
	default:
		return value
	}
}
