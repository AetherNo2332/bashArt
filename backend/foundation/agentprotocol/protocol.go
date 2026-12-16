// Package agentprotocol is the pure, cross-language /internal-agent frame
// contract. The JSON declarations live in contracts/agentprotocol and are
// shared verbatim with the Node worker; this package is the Go strict decoder
// plus the one error taxonomy both sides branch on.
//
// It imports only the standard library and never talks to a store, provider
// or business domain.
package agentprotocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Protocol is the frozen wire version. Bump only for a breaking change.
const Protocol = "agentprotocol/v1"

// MaxFrameBytes bounds one hostile or broken frame.
const MaxFrameBytes = 4 << 20

// Frame types.
const (
	TypeClaimRequest       = "claim.request"
	TypeClaimResult        = "claim.result"
	TypeRenewRequest       = "renew.request"
	TypeRenewResult        = "renew.result"
	TypeCancelRequest      = "cancel.request"
	TypeCancelResult       = "cancel.result"
	TypeSnapshotRequest    = "snapshot.request"
	TypeSnapshotResult     = "snapshot.result"
	TypeModelStepRequest   = "model-step.request"
	TypeModelStepResult    = "model-step.result"
	TypeToolBatchRequest   = "tool-batch.request"
	TypeToolBatchResult    = "tool-batch.result"
	TypeToolAdvanceRequest = "tool-advance.request"
	TypeToolAdvanceResult  = "tool-advance.result"
	TypeCompactionRequest  = "compaction.request"
	TypeCompactionResult   = "compaction.result"
	TypeEventsRequest      = "events.request"
	TypeEventsResult       = "events.result"
	TypeTerminalRequest    = "terminal.request"
	TypeTerminalResult     = "terminal.result"
	TypeError              = "error"
)

// Error classes.
const (
	ClassRetryable = "retryable"
	ClassStop      = "stop"
)

// Error codes. Retryable codes may be retried (with retry_after_ms when set);
// every other code is a stop: withdraw local work instead of looping forever.
const (
	CodeUnavailable           = "unavailable"
	CodeRateLimited           = "rate_limited"
	CodeTimeout               = "timeout"
	CodeStreamInterrupted     = "stream_interrupted"
	CodeInvalidFrame          = "invalid_frame"
	CodeUnknownField          = "unknown_field"
	CodeUnsupportedVersion    = "unsupported_version"
	CodeUnauthenticated       = "unauthenticated"
	CodeForbidden             = "forbidden"
	CodeRunNotFound           = "run_not_found"
	CodeLeaseLost             = "lease_lost"
	CodeCanceled              = "canceled"
	CodeDuplicateStepMismatch = "duplicate_step_mismatch"
	CodeApprovalPending       = "approval_pending"
	CodeBudgetExhausted       = "budget_exhausted"
	CodeScopeNotEnabled       = "scope_not_enabled"
	CodeDefinitionMismatch    = "definition_mismatch"
	CodePermissionDenied      = "permission_denied"
	CodeInternal              = "internal"

	// Validation-layer codes (stop class; also part of the shared examples).
	CodeMissingField = "missing_field"
	CodeInvalidType  = "invalid_type"
	CodeInvalidValue = "invalid_value"
	// CodeInvalidErrorClass is returned when an error frame's class contradicts
	// the frozen class of its code.
	CodeInvalidErrorClass = "invalid_error_class"
	// Recovery-ledger validation codes (all stop).
	CodeDuplicateID      = "duplicate_id"
	CodeBrokenLink       = "broken_link"
	CodeToolCallMismatch = "tool_call_mismatch"
	CodeStaleCheckpoint  = "stale_checkpoint"

	// RecoveryFormat is the frozen format tag of snapshot.recovery.
	RecoveryFormat = "agent-recovery/v1"
)

var retryable = map[string]bool{
	CodeUnavailable:       true,
	CodeRateLimited:       true,
	CodeTimeout:           true,
	CodeStreamInterrupted: true,
}

// ClassOf returns the frozen class of an error code, or "" for an unknown code.
func ClassOf(code string) string {
	if retryable[code] {
		return ClassRetryable
	}
	switch code {
	case CodeInvalidFrame, CodeUnknownField, CodeUnsupportedVersion, CodeUnauthenticated,
		CodeForbidden, CodeRunNotFound, CodeLeaseLost, CodeCanceled, CodeDuplicateStepMismatch,
		CodeApprovalPending, CodeBudgetExhausted, CodeScopeNotEnabled, CodeDefinitionMismatch,
		CodePermissionDenied, CodeInternal, CodeMissingField, CodeInvalidType,
		CodeInvalidValue, CodeInvalidErrorClass, CodeDuplicateID, CodeBrokenLink,
		CodeToolCallMismatch, CodeStaleCheckpoint:
		return ClassStop
	}
	return ""
}

// Retryable reports whether a code may be retried by the Worker.
func Retryable(code string) bool { return retryable[code] }

// FrameError is the classified validation failure returned by Validate.
type FrameError struct {
	Code    string
	Message string
}

func (e *FrameError) Error() string { return "agentprotocol: " + e.Code + ": " + e.Message }

func fail(code, format string, args ...any) error {
	return &FrameError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrorCode extracts the code of a Validate failure, or "" for other errors.
func ErrorCode(err error) string {
	if fe, ok := err.(*FrameError); ok {
		return fe.Code
	}
	return ""
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

func validID(s string) bool { return idPattern.MatchString(s) }

// Validate strictly validates one raw frame: no unknown field, no wrong type,
// no missing required field and the semantic invariants shared by both sides.
func Validate(raw []byte) error {
	if len(raw) == 0 {
		return fail(CodeInvalidFrame, "empty frame")
	}
	if len(raw) > MaxFrameBytes {
		return fail(CodeInvalidFrame, "frame larger than %d bytes", MaxFrameBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]json.RawMessage
	if err := dec.Decode(&m); err != nil {
		return fail(CodeInvalidFrame, "not a json object: %v", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fail(CodeInvalidFrame, "trailing content after frame")
	}
	if m == nil {
		return fail(CodeInvalidFrame, "not a json object")
	}
	typ, err := stringField(m, "type")
	if err != nil {
		return err
	}
	proto, err := stringField(m, "protocol")
	if err != nil {
		return err
	}
	if proto != Protocol {
		return fail(CodeUnsupportedVersion, "protocol %q is not %q", proto, Protocol)
	}
	v, ok := validators[typ]
	if !ok {
		return fail(CodeInvalidFrame, "unknown frame type %q", typ)
	}
	return v(m)
}

func stringField(m map[string]json.RawMessage, key string) (string, error) {
	raw, ok := m[key]
	if !ok {
		return "", fail(CodeMissingField, "missing field %q", key)
	}
	return decodeString(raw, key)
}

func decodeString(raw json.RawMessage, key string) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fail(CodeInvalidType, "%s must be a string", key)
	}
	if strings.TrimSpace(s) == "" {
		return "", fail(CodeInvalidValue, "%s must not be empty", key)
	}
	return s, nil
}

func optString(m map[string]json.RawMessage, key string) (string, error) {
	raw, ok := m[key]
	if !ok {
		return "", nil
	}
	return decodeString(raw, key)
}

func intField(m map[string]json.RawMessage, key string, min, max int64) (int64, error) {
	raw, ok := m[key]
	if !ok {
		return 0, fail(CodeMissingField, "missing field %q", key)
	}
	return decodeInt(raw, key, min, max)
}

func decodeInt(raw json.RawMessage, key string, min, max int64) (int64, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var anyv any
	if err := dec.Decode(&anyv); err != nil {
		return 0, fail(CodeInvalidType, "%s must be an integer", key)
	}
	n, ok := anyv.(json.Number)
	if !ok {
		return 0, fail(CodeInvalidType, "%s must be an integer", key)
	}
	v, err := strconv.ParseInt(string(n), 10, 64)
	if err != nil {
		return 0, fail(CodeInvalidType, "%s must be an integer", key)
	}
	if v < min || (max > 0 && v > max) {
		return 0, fail(CodeInvalidValue, "%s out of range", key)
	}
	return v, nil
}

func optInt(m map[string]json.RawMessage, key string, min, max int64) (int64, bool, error) {
	raw, ok := m[key]
	if !ok {
		return 0, false, nil
	}
	v, err := decodeInt(raw, key, min, max)
	return v, true, err
}

func objectField(m map[string]json.RawMessage, key string) (map[string]json.RawMessage, error) {
	raw, ok := m[key]
	if !ok {
		return nil, fail(CodeMissingField, "missing field %q", key)
	}
	return decodeObject(raw, key)
}

func decodeObject(raw json.RawMessage, key string) (map[string]json.RawMessage, error) {
	var o map[string]json.RawMessage
	if err := json.Unmarshal(raw, &o); err != nil || o == nil {
		return nil, fail(CodeInvalidType, "%s must be an object", key)
	}
	return o, nil
}

func optObject(m map[string]json.RawMessage, key string) (map[string]json.RawMessage, bool, error) {
	raw, ok := m[key]
	if !ok {
		return nil, false, nil
	}
	o, err := decodeObject(raw, key)
	if err != nil {
		return nil, true, err
	}
	return o, true, nil
}

func arrayField(m map[string]json.RawMessage, key string) ([]json.RawMessage, error) {
	raw, ok := m[key]
	if !ok {
		return nil, fail(CodeMissingField, "missing field %q", key)
	}
	return decodeArray(raw, key)
}

func decodeArray(raw json.RawMessage, key string) ([]json.RawMessage, error) {
	var a []json.RawMessage
	if err := json.Unmarshal(raw, &a); err != nil || a == nil {
		return nil, fail(CodeInvalidType, "%s must be an array", key)
	}
	return a, nil
}

func boolField(m map[string]json.RawMessage, key string) (bool, error) {
	raw, ok := m[key]
	if !ok {
		return false, fail(CodeMissingField, "missing field %q", key)
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, fail(CodeInvalidType, "%s must be a boolean", key)
	}
	return b, nil
}

// verifyKeys reports unknown fields before missing ones: a typo should not be
// silently dropped just because a required key is also absent.
func verifyKeys(m map[string]json.RawMessage, required []string, optional ...string) error {
	allowed := map[string]bool{}
	for _, k := range required {
		allowed[k] = true
	}
	for _, k := range optional {
		allowed[k] = true
	}
	for k := range m {
		if !allowed[k] {
			return fail(CodeUnknownField, "unknown field %q", k)
		}
	}
	for _, k := range required {
		if _, ok := m[k]; !ok {
			return fail(CodeMissingField, "missing field %q", k)
		}
	}
	return nil
}

func enumField(m map[string]json.RawMessage, key string, allowed ...string) (string, error) {
	s, err := stringField(m, key)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", fail(CodeInvalidValue, "%s=%q is not allowed", key, s)
}

func idField(m map[string]json.RawMessage, key string) (string, error) {
	s, err := stringField(m, key)
	if err != nil {
		return "", err
	}
	if !validID(s) {
		return "", fail(CodeInvalidValue, "%s is not a valid id", key)
	}
	return s, nil
}

func timeField(m map[string]json.RawMessage, key string) (string, error) {
	s, err := stringField(m, key)
	if err != nil {
		return "", err
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		return "", fail(CodeInvalidValue, "%s must be RFC3339", key)
	}
	return s, nil
}

func validateLease(raw json.RawMessage) error {
	m, err := decodeObject(raw, "lease")
	if err != nil {
		return err
	}
	if err := verifyKeys(m, []string{"run_id", "lease_id", "fence"}); err != nil {
		return err
	}
	if _, err := idField(m, "run_id"); err != nil {
		return err
	}
	if _, err := idField(m, "lease_id"); err != nil {
		return err
	}
	if _, err := intField(m, "fence", 1, 1<<40); err != nil {
		return err
	}
	return nil
}

func leaseField(m map[string]json.RawMessage) error {
	raw, ok := m["lease"]
	if !ok {
		return fail(CodeMissingField, "missing field %q", "lease")
	}
	return validateLease(raw)
}

func validateUsage(raw json.RawMessage) error {
	m, err := decodeObject(raw, "usage")
	if err != nil {
		return err
	}
	if err := verifyKeys(m, []string{"input_tokens", "output_tokens"}, "cached_tokens", "cache_write_tokens"); err != nil {
		return err
	}
	for _, k := range []string{"input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens"} {
		if _, ok := m[k]; ok {
			if _, err := intField(m, k, 0, 1<<40); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateToolSpec(raw json.RawMessage) error {
	m, err := decodeObject(raw, "tools[]")
	if err != nil {
		return err
	}
	if err := verifyKeys(m, []string{"name", "version", "input_schema", "write", "approval"}, "description", "output_schema"); err != nil {
		return err
	}
	if _, err := idField(m, "name"); err != nil {
		return err
	}
	if _, err := intField(m, "version", 1, 1<<30); err != nil {
		return err
	}
	for _, k := range []string{"input_schema", "output_schema"} {
		if raw, ok := m[k]; ok {
			var anyv any
			if err := json.Unmarshal(raw, &anyv); err != nil {
				return fail(CodeInvalidType, "%s must be json", k)
			}
		}
	}
	if _, err := boolField(m, "write"); err != nil {
		return err
	}
	if _, err := enumField(m, "approval", "none", "always", "by_policy"); err != nil {
		return err
	}
	return nil
}

func validateScope(raw json.RawMessage) error {
	m, err := decodeObject(raw, "scope")
	if err != nil {
		return err
	}
	if err := verifyKeys(m, []string{"type", "id"}); err != nil {
		return err
	}
	if _, err := stringField(m, "type"); err != nil {
		return err
	}
	_, err = idField(m, "id")
	return err
}

// ---- recovery ledger (snapshot.recovery) ----
//
// The recovery object is the single source for reconstructing a session's
// active branch. snapshot.history stays a display projection only.

type recoveryEntryInfo struct {
	id       string
	parent   string
	role     string
	calls    []string
	toolCall string
	message  string
}

func nullableID(raw json.RawMessage, key string) (string, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	s, err := decodeString(raw, key)
	if err != nil {
		return "", err
	}
	if !validID(s) {
		return "", fail(CodeInvalidValue, "%s is not a valid id", key)
	}
	return s, nil
}

func optID(m map[string]json.RawMessage, key string) (string, error) {
	raw, ok := m[key]
	if !ok {
		return "", nil
	}
	s, err := decodeString(raw, key)
	if err != nil {
		return "", err
	}
	if !validID(s) {
		return "", fail(CodeInvalidValue, "%s is not a valid id", key)
	}
	return s, nil
}

func validateContentParts(items []json.RawMessage) error {
	for _, item := range items {
		part, err := decodeObject(item, "content[]")
		if err != nil {
			return err
		}
		typ, err := enumField(part, "type", "text", "asset")
		if err != nil {
			return err
		}
		switch typ {
		case "text":
			if err := verifyKeys(part, []string{"type", "text"}); err != nil {
				return err
			}
			if _, err := stringField(part, "text"); err != nil {
				return err
			}
		case "asset":
			if err := verifyKeys(part, []string{"type", "ref", "version", "kind"}, "mime_type", "alt"); err != nil {
				return err
			}
			if _, err := idField(part, "ref"); err != nil {
				return err
			}
			if _, err := stringField(part, "version"); err != nil {
				return err
			}
			if _, err := enumField(part, "kind", "image", "video", "audio", "file"); err != nil {
				return err
			}
			if _, err := optString(part, "mime_type"); err != nil {
				return err
			}
			if _, err := optString(part, "alt"); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRecovery(raw json.RawMessage) error {
	r, err := decodeObject(raw, "recovery")
	if err != nil {
		return err
	}
	if err := verifyKeys(r, []string{"format", "entries", "leaf_id", "injected_message_ids", "confirmed_seq"}, "checkpoint"); err != nil {
		return err
	}
	format, err := stringField(r, "format")
	if err != nil {
		return err
	}
	if format != RecoveryFormat {
		return fail(CodeInvalidValue, "recovery.format must be %q", RecoveryFormat)
	}
	entriesRaw, err := arrayField(r, "entries")
	if err != nil {
		return err
	}
	entries := map[string]recoveryEntryInfo{}
	for _, item := range entriesRaw {
		e, err := decodeObject(item, "recovery.entries[]")
		if err != nil {
			return err
		}
		role, err := enumField(e, "role", "user", "assistant", "tool", "injected")
		if err != nil {
			return err
		}
		switch role {
		case "user", "injected":
			if err := verifyKeys(e, []string{"id", "parent_id", "run_id", "role", "content"}, "message_id"); err != nil {
				return err
			}
		case "assistant":
			if err := verifyKeys(e, []string{"id", "parent_id", "run_id", "role", "content", "tool_calls"}); err != nil {
				return err
			}
		case "tool":
			if err := verifyKeys(e, []string{"id", "parent_id", "run_id", "role", "content", "tool_call_id", "name", "is_error"}, "receipt_id"); err != nil {
				return err
			}
		}
		id, err := idField(e, "id")
		if err != nil {
			return err
		}
		if _, ok := entries[id]; ok {
			return fail(CodeDuplicateID, "duplicate recovery entry id %q", id)
		}
		parent, err := nullableID(e["parent_id"], "parent_id")
		if err != nil {
			return err
		}
		if _, err := idField(e, "run_id"); err != nil {
			return err
		}
		content, err := decodeArray(e["content"], "content")
		if err != nil {
			return err
		}
		if err := validateContentParts(content); err != nil {
			return err
		}
		info := recoveryEntryInfo{id: id, parent: parent, role: role}
		switch role {
		case "user", "injected":
			msg, err := optID(e, "message_id")
			if err != nil {
				return err
			}
			info.message = msg
		case "assistant":
			calls, err := arrayField(e, "tool_calls")
			if err != nil {
				return err
			}
			for _, ci := range calls {
				c, err := decodeObject(ci, "tool_calls[]")
				if err != nil {
					return err
				}
				if err := verifyKeys(c, []string{"call_id", "name", "args"}, "receipt_id"); err != nil {
					return err
				}
				callID, err := idField(c, "call_id")
				if err != nil {
					return err
				}
				if _, err := idField(c, "name"); err != nil {
					return err
				}
				if _, err := decodeObject(c["args"], "args"); err != nil {
					return err
				}
				if _, err := optID(c, "receipt_id"); err != nil {
					return err
				}
				info.calls = append(info.calls, callID)
			}
		case "tool":
			callID, err := idField(e, "tool_call_id")
			if err != nil {
				return err
			}
			info.toolCall = callID
			if _, err := idField(e, "name"); err != nil {
				return err
			}
			if _, err := boolField(e, "is_error"); err != nil {
				return err
			}
			if _, err := optID(e, "receipt_id"); err != nil {
				return err
			}
		}
		entries[id] = info
	}

	// Every persisted entry's parent must exist, even for branches that are
	// not active: a dangling link is corrupt recovery data, never "end of chain".
	for _, e := range entries {
		if e.parent != "" {
			if _, ok := entries[e.parent]; !ok {
				return fail(CodeBrokenLink, "parent_id %q does not exist", e.parent)
			}
		}
	}

	leaf := ""
	if raw, ok := r["leaf_id"]; !ok {
		return fail(CodeMissingField, `missing field "leaf_id"`)
	} else {
		leaf, err = nullableID(raw, "leaf_id")
		if err != nil {
			return err
		}
	}
	branch := make([]recoveryEntryInfo, 0, len(entries))
	if leaf != "" {
		if _, ok := entries[leaf]; !ok {
			return fail(CodeBrokenLink, "leaf_id %q is not an entry", leaf)
		}
		seen := map[string]bool{}
		cur := leaf
		for cur != "" {
			if seen[cur] {
				return fail(CodeBrokenLink, "recovery parent cycle at %q", cur)
			}
			en, ok := entries[cur]
			if !ok {
				return fail(CodeBrokenLink, "parent_id %q does not exist", cur)
			}
			seen[cur] = true
			branch = append(branch, en)
			cur = en.parent
		}
		for i, j := 0, len(branch)-1; i < j; i, j = i+1, j-1 {
			branch[i], branch[j] = branch[j], branch[i]
		}
	}

	// Tool pairing is validated only on the active branch: discarded sibling
	// branches may legitimately reuse a call id on a retry.
	definedCalls := map[string]bool{}
	resultSeen := map[string]bool{}
	branchMessage := map[string]bool{}
	onBranch := map[string]bool{}
	for _, e := range branch {
		onBranch[e.id] = true
		if e.message != "" {
			branchMessage[e.message] = true
		}
		switch e.role {
		case "assistant":
			for _, callID := range e.calls {
				if definedCalls[callID] {
					return fail(CodeDuplicateID, "duplicate tool call id %q on the active branch", callID)
				}
				definedCalls[callID] = true
			}
		case "tool":
			if !definedCalls[e.toolCall] {
				return fail(CodeToolCallMismatch, "tool result %q has no matching call on the active branch", e.toolCall)
			}
			if resultSeen[e.toolCall] {
				return fail(CodeDuplicateID, "duplicate tool result for call %q", e.toolCall)
			}
			resultSeen[e.toolCall] = true
		}
	}

	injRaw, err := arrayField(r, "injected_message_ids")
	if err != nil {
		return err
	}
	injected := map[string]bool{}
	for _, item := range injRaw {
		id, err := decodeString(item, "injected_message_ids[]")
		if err != nil {
			return err
		}
		if !validID(id) {
			return fail(CodeInvalidValue, "injected_message_ids[] is not a valid id")
		}
		if injected[id] {
			return fail(CodeDuplicateID, "duplicate injected message id %q", id)
		}
		injected[id] = true
		if !branchMessage[id] {
			return fail(CodeInvalidValue, "injected message id %q is not a user/injected entry on the active branch", id)
		}
	}

	confirmedSeq, err := intField(r, "confirmed_seq", 0, 1<<50)
	if err != nil {
		return err
	}
	if rawCP, ok := r["checkpoint"]; ok && !bytes.Equal(bytes.TrimSpace(rawCP), []byte("null")) {
		cp, err := decodeObject(rawCP, "checkpoint")
		if err != nil {
			return err
		}
		if err := verifyKeys(cp, []string{"id", "summary", "through_entry_id", "confirmed_seq"}); err != nil {
			return err
		}
		if _, err := idField(cp, "id"); err != nil {
			return err
		}
		if _, err := stringField(cp, "summary"); err != nil {
			return err
		}
		through, err := idField(cp, "through_entry_id")
		if err != nil {
			return err
		}
		cpSeq, err := intField(cp, "confirmed_seq", 0, 1<<50)
		if err != nil {
			return err
		}
		if !onBranch[through] {
			return fail(CodeStaleCheckpoint, "checkpoint through_entry_id %q is not on the active branch", through)
		}
		if cpSeq > confirmedSeq {
			return fail(CodeStaleCheckpoint, "checkpoint confirmed_seq %d is ahead of recovery.confirmed_seq %d", cpSeq, confirmedSeq)
		}
	}
	return nil
}

var validators = map[string]func(map[string]json.RawMessage) error{
	TypeClaimRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "worker_id", "slots_free"}); err != nil {
			return err
		}
		if _, err := idField(m, "worker_id"); err != nil {
			return err
		}
		_, err := intField(m, "slots_free", 1, 64)
		return err
	},
	TypeClaimResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "claim", "retry_after_ms"}); err != nil {
			return err
		}
		if _, err := intField(m, "retry_after_ms", 0, 600000); err != nil {
			return err
		}
		raw := m["claim"]
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil
		}
		c, err := decodeObject(raw, "claim")
		if err != nil {
			return err
		}
		if err := verifyKeys(c, []string{"run_id", "lease_id", "fence", "lease_expires_at"}); err != nil {
			return err
		}
		if _, err := idField(c, "run_id"); err != nil {
			return err
		}
		if _, err := idField(c, "lease_id"); err != nil {
			return err
		}
		if _, err := intField(c, "fence", 1, 1<<40); err != nil {
			return err
		}
		_, err = timeField(c, "lease_expires_at")
		return err
	},
	TypeRenewRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease"}); err != nil {
			return err
		}
		return leaseField(m)
	},
	TypeRenewResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease_expires_at", "cancel_requested"}); err != nil {
			return err
		}
		if _, err := timeField(m, "lease_expires_at"); err != nil {
			return err
		}
		_, err := boolField(m, "cancel_requested")
		return err
	},
	TypeCancelRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease"}, "reason"); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		_, err := optString(m, "reason")
		return err
	},
	TypeCancelResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "status"}); err != nil {
			return err
		}
		_, err := enumField(m, "status", "canceled", "terminal")
		return err
	},
	TypeSnapshotRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease"}); err != nil {
			return err
		}
		return leaseField(m)
	},
	TypeSnapshotResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "snapshot"}); err != nil {
			return err
		}
		s, err := objectField(m, "snapshot")
		if err != nil {
			return err
		}
		if err := verifyKeys(s, []string{"run_id", "session_id", "definition_id", "definition_version", "scope", "owner_user_id", "status", "model", "input", "history", "tools", "budget", "cancel_requested"}, "recovery"); err != nil {
			return err
		}
		for _, k := range []string{"run_id", "session_id", "owner_user_id"} {
			if _, err := idField(s, k); err != nil {
				return err
			}
		}
		if _, err := idField(s, "definition_id"); err != nil {
			return err
		}
		if _, err := intField(s, "definition_version", 1, 1<<30); err != nil {
			return err
		}
		if _, err := enumField(s, "status", "running"); err != nil {
			return err
		}
		if err := validateScope(s["scope"]); err != nil {
			return err
		}
		model, err := objectField(s, "model")
		if err != nil {
			return err
		}
		if err := verifyKeys(model, []string{"id", "context_window", "max_output_tokens"}); err != nil {
			return err
		}
		if _, err := stringField(model, "id"); err != nil {
			return err
		}
		if _, err := intField(model, "context_window", 1, 1<<30); err != nil {
			return err
		}
		if _, err := intField(model, "max_output_tokens", 1, 1<<30); err != nil {
			return err
		}
		input, err := objectField(s, "input")
		if err != nil {
			return err
		}
		if err := verifyKeys(input, []string{"text"}, "selections"); err != nil {
			return err
		}
		if _, err := stringField(input, "text"); err != nil {
			return err
		}
		if raw, ok := input["selections"]; ok {
			arr, err := decodeArray(raw, "selections")
			if err != nil {
				return err
			}
			for _, item := range arr {
				sel, err := decodeObject(item, "selection")
				if err != nil {
					return err
				}
				if err := verifyKeys(sel, []string{"id", "kind", "ref"}); err != nil {
					return err
				}
				for _, k := range []string{"id", "kind", "ref"} {
					if _, err := stringField(sel, k); err != nil {
						return err
					}
				}
			}
		}
		history, err := arrayField(s, "history")
		if err != nil {
			return err
		}
		for _, item := range history {
			msg, err := decodeObject(item, "history[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(msg, []string{"role", "content"}); err != nil {
				return err
			}
			if _, err := enumField(msg, "role", "user", "assistant", "tool"); err != nil {
				return err
			}
			if _, err := stringField(msg, "content"); err != nil {
				return err
			}
		}
		tools, err := arrayField(s, "tools")
		if err != nil {
			return err
		}
		for _, rawTool := range tools {
			if err := validateToolSpec(rawTool); err != nil {
				return err
			}
		}
		budget, err := objectField(s, "budget")
		if err != nil {
			return err
		}
		if err := verifyKeys(budget, []string{"max_steps", "max_cost_microcredits"}); err != nil {
			return err
		}
		if _, err := intField(budget, "max_steps", 1, 1<<20); err != nil {
			return err
		}
		if _, err := intField(budget, "max_cost_microcredits", 0, 1<<50); err != nil {
			return err
		}
		if _, err = boolField(s, "cancel_requested"); err != nil {
			return err
		}
		if raw, ok := s["recovery"]; ok {
			return validateRecovery(raw)
		}
		return nil
	},
	TypeModelStepRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "step_id", "step_index", "request"}); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		if _, err := idField(m, "step_id"); err != nil {
			return err
		}
		if _, err := intField(m, "step_index", 0, 1<<30); err != nil {
			return err
		}
		req, err := objectField(m, "request")
		if err != nil {
			return err
		}
		if err := verifyKeys(req, []string{"messages"}, "system", "tools", "max_output_tokens"); err != nil {
			return err
		}
		if _, err := optString(req, "system"); err != nil {
			return err
		}
		if _, _, err := optInt(req, "max_output_tokens", 1, 1<<30); err != nil {
			return err
		}
		if raw, ok := req["tools"]; ok {
			arr, err := decodeArray(raw, "tools")
			if err != nil {
				return err
			}
			for _, item := range arr {
				s, err := decodeString(item, "tools[]")
				if err != nil {
					return err
				}
				if !validID(s) {
					return fail(CodeInvalidValue, "tools[] is not a valid tool name")
				}
			}
		}
		msgs, err := arrayField(req, "messages")
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			return fail(CodeInvalidValue, "messages must not be empty")
		}
		for _, item := range msgs {
			msg, err := decodeObject(item, "messages[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(msg, []string{"role", "content"}, "tool_call_id", "name"); err != nil {
				return err
			}
			if _, err := enumField(msg, "role", "user", "assistant", "tool"); err != nil {
				return err
			}
			if _, err := stringField(msg, "content"); err != nil {
				return err
			}
			if _, err := optString(msg, "tool_call_id"); err != nil {
				return err
			}
			if _, err := optString(msg, "name"); err != nil {
				return err
			}
		}
		return nil
	},
	TypeModelStepResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "step_id", "status", "message", "usage", "stop_reason", "cost_microcredits"}); err != nil {
			return err
		}
		if _, err := idField(m, "step_id"); err != nil {
			return err
		}
		if _, err := enumField(m, "status", "completed"); err != nil {
			return err
		}
		if _, err := intField(m, "cost_microcredits", 0, 1<<50); err != nil {
			return err
		}
		if _, err := enumField(m, "stop_reason", "stop", "tool_use", "length"); err != nil {
			return err
		}
		if err := validateUsage(m["usage"]); err != nil {
			return err
		}
		msg, err := objectField(m, "message")
		if err != nil {
			return err
		}
		if err := verifyKeys(msg, []string{"text", "tool_calls"}); err != nil {
			return err
		}
		// text may be the empty string (pure tool call); require the key only.
		if _, ok := msg["text"]; !ok {
			return fail(CodeMissingField, "missing field %q", "text")
		}
		var text string
		if err := json.Unmarshal(msg["text"], &text); err != nil {
			return fail(CodeInvalidType, "text must be a string")
		}
		calls, err := arrayField(msg, "tool_calls")
		if err != nil {
			return err
		}
		for _, item := range calls {
			c, err := decodeObject(item, "tool_calls[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(c, []string{"call_id", "name", "args"}); err != nil {
				return err
			}
			if _, err := idField(c, "call_id"); err != nil {
				return err
			}
			if _, err := idField(c, "name"); err != nil {
				return err
			}
			args, err := decodeObject(c["args"], "args")
			if err != nil {
				return err
			}
			_ = args
		}
		return nil
	},
	TypeToolBatchRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "batch_id", "step_id", "calls"}); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		if _, err := idField(m, "batch_id"); err != nil {
			return err
		}
		if _, err := idField(m, "step_id"); err != nil {
			return err
		}
		calls, err := arrayField(m, "calls")
		if err != nil {
			return err
		}
		if len(calls) == 0 || len(calls) > 64 {
			return fail(CodeInvalidValue, "calls must contain 1..64 entries")
		}
		for _, item := range calls {
			c, err := decodeObject(item, "calls[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(c, []string{"call_id", "name", "args"}); err != nil {
				return err
			}
			if _, err := idField(c, "call_id"); err != nil {
				return err
			}
			if _, err := idField(c, "name"); err != nil {
				return err
			}
			if _, err := decodeObject(c["args"], "args"); err != nil {
				return err
			}
		}
		return nil
	},
	TypeToolBatchResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "batch_id", "decisions", "next_index"}); err != nil {
			return err
		}
		if _, err := idField(m, "batch_id"); err != nil {
			return err
		}
		if _, err := intField(m, "next_index", 0, 1<<30); err != nil {
			return err
		}
		decisions, err := arrayField(m, "decisions")
		if err != nil {
			return err
		}
		for _, item := range decisions {
			d, err := decodeObject(item, "decisions[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(d, []string{"call_id", "status"}, "approval_id", "reason"); err != nil {
				return err
			}
			if _, err := idField(d, "call_id"); err != nil {
				return err
			}
			if _, err := enumField(d, "status", "execute", "pending_approval", "denied"); err != nil {
				return err
			}
			if _, err := optString(d, "approval_id"); err != nil {
				return err
			}
			if _, err := optString(d, "reason"); err != nil {
				return err
			}
		}
		return nil
	},
	TypeToolAdvanceRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "batch_id", "after_index"}); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		if _, err := idField(m, "batch_id"); err != nil {
			return err
		}
		_, err := intField(m, "after_index", 0, 1<<30)
		return err
	},
	TypeToolAdvanceResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "batch_id", "status", "results", "next_index"}, "approval"); err != nil {
			return err
		}
		if _, err := idField(m, "batch_id"); err != nil {
			return err
		}
		if _, err := enumField(m, "status", "pending_approval", "partial", "complete", "denied"); err != nil {
			return err
		}
		if _, err := intField(m, "next_index", 0, 1<<30); err != nil {
			return err
		}
		results, err := arrayField(m, "results")
		if err != nil {
			return err
		}
		for _, item := range results {
			r, err := decodeObject(item, "results[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(r, []string{"call_id", "status"}, "content", "error", "cost"); err != nil {
				return err
			}
			if _, err := idField(r, "call_id"); err != nil {
				return err
			}
			if _, err := enumField(r, "status", "ok", "error", "denied", "pending_approval"); err != nil {
				return err
			}
			if raw, ok := r["content"]; ok {
				arr, err := decodeArray(raw, "content")
				if err != nil {
					return err
				}
				for _, ci := range arr {
					c, err := decodeObject(ci, "content[]")
					if err != nil {
						return err
					}
					if err := verifyKeys(c, []string{"kind"}, "text", "ref"); err != nil {
						return err
					}
					if _, err := stringField(c, "kind"); err != nil {
						return err
					}
				}
			}
			if raw, ok := r["error"]; ok {
				e, err := decodeObject(raw, "error")
				if err != nil {
					return err
				}
				if err := verifyKeys(e, []string{"class", "message"}, "retryable"); err != nil {
					return err
				}
				if _, err := enumField(e, "class", "invalid", "denied", "unavailable", "rate_limited", "internal"); err != nil {
					return err
				}
				if _, err := decodeString(e["message"], "message"); err != nil {
					return err
				}
				if raw, ok := e["retryable"]; ok {
					var b bool
					if err := json.Unmarshal(raw, &b); err != nil {
						return fail(CodeInvalidType, "retryable must be a boolean")
					}
				}
			}
			if raw, ok := r["cost"]; ok {
				arr, err := decodeArray(raw, "cost")
				if err != nil {
					return err
				}
				for _, ci := range arr {
					c, err := decodeObject(ci, "cost[]")
					if err != nil {
						return err
					}
					if err := verifyKeys(c, []string{"unit", "amount", "ledger"}); err != nil {
						return err
					}
					if _, err := stringField(c, "unit"); err != nil {
						return err
					}
					if _, err := intField(c, "amount", 0, 1<<50); err != nil {
						return err
					}
					if _, err := stringField(c, "ledger"); err != nil {
						return err
					}
				}
			}
		}
		if raw, ok := m["approval"]; ok {
			ap, err := decodeObject(raw, "approval")
			if err != nil {
				return err
			}
			if err := verifyKeys(ap, []string{"approval_id", "status"}); err != nil {
				return err
			}
			if _, err := idField(ap, "approval_id"); err != nil {
				return err
			}
			if _, err := enumField(ap, "status", "pending", "approved", "denied"); err != nil {
				return err
			}
		}
		return nil
	},
	TypeCompactionRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "compaction_id", "reason", "checkpoint"}); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		if _, err := idField(m, "compaction_id"); err != nil {
			return err
		}
		if _, err := enumField(m, "reason", "budget", "overflow", "manual"); err != nil {
			return err
		}
		cp, err := objectField(m, "checkpoint")
		if err != nil {
			return err
		}
		if err := verifyKeys(cp, []string{"summary", "replaces_through_index", "tokens_before", "tokens_after"}); err != nil {
			return err
		}
		if _, err := stringField(cp, "summary"); err != nil {
			return err
		}
		for _, k := range []string{"replaces_through_index", "tokens_before", "tokens_after"} {
			if _, err := intField(cp, k, 0, 1<<40); err != nil {
				return err
			}
		}
		return nil
	},
	TypeCompactionResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "compaction_id", "status"}, "checkpoint_id"); err != nil {
			return err
		}
		if _, err := idField(m, "compaction_id"); err != nil {
			return err
		}
		if _, err := enumField(m, "status", "accepted", "rejected", "stale"); err != nil {
			return err
		}
		_, err := optString(m, "checkpoint_id")
		return err
	},
	TypeEventsRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "events"}); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		events, err := arrayField(m, "events")
		if err != nil {
			return err
		}
		for _, item := range events {
			e, err := decodeObject(item, "events[]")
			if err != nil {
				return err
			}
			if err := verifyKeys(e, []string{"event_id", "kind"}, "text", "call_id", "name", "status"); err != nil {
				return err
			}
			if _, err := idField(e, "event_id"); err != nil {
				return err
			}
			if _, err := enumField(e, "kind", "text_delta", "tool_call", "tool_result", "status"); err != nil {
				return err
			}
			for _, k := range []string{"text", "call_id", "name", "status"} {
				if _, err := optString(e, k); err != nil {
					return err
				}
			}
		}
		return nil
	},
	TypeEventsResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "accepted", "latest_seq"}); err != nil {
			return err
		}
		if _, err := intField(m, "accepted", 0, 1<<30); err != nil {
			return err
		}
		_, err := intField(m, "latest_seq", 0, 1<<50)
		return err
	},
	TypeTerminalRequest: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "lease", "status"}, "final_text", "error", "usage"); err != nil {
			return err
		}
		if err := leaseField(m); err != nil {
			return err
		}
		if _, err := enumField(m, "status", "succeeded", "failed", "canceled"); err != nil {
			return err
		}
		if _, err := optString(m, "final_text"); err != nil {
			return err
		}
		if raw, ok := m["error"]; ok {
			e, err := decodeObject(raw, "error")
			if err != nil {
				return err
			}
			if err := verifyKeys(e, []string{"code", "message"}, "retryable"); err != nil {
				return err
			}
			code, err := stringField(e, "code")
			if err != nil {
				return err
			}
			if ClassOf(code) == "" {
				return fail(CodeInvalidValue, "error.code %q is not a known code", code)
			}
			if _, err := decodeString(e["message"], "message"); err != nil {
				return err
			}
			if raw, ok := e["retryable"]; ok {
				var b bool
				if err := json.Unmarshal(raw, &b); err != nil {
					return fail(CodeInvalidType, "retryable must be a boolean")
				}
			}
		}
		if raw, ok := m["usage"]; ok {
			if err := validateUsage(raw); err != nil {
				return err
			}
		}
		return nil
	},
	TypeTerminalResult: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "status", "duplicate"}); err != nil {
			return err
		}
		if _, err := enumField(m, "status", "succeeded", "failed", "canceled"); err != nil {
			return err
		}
		_, err := boolField(m, "duplicate")
		return err
	},
	TypeError: func(m map[string]json.RawMessage) error {
		if err := verifyKeys(m, []string{"type", "protocol", "code", "class", "message"}, "step_id", "retry_after_ms"); err != nil {
			return err
		}
		code, err := stringField(m, "code")
		if err != nil {
			return err
		}
		want := ClassOf(code)
		if want == "" {
			return fail(CodeInvalidValue, "unknown error code %q", code)
		}
		class, err := enumField(m, "class", ClassRetryable, ClassStop)
		if err != nil {
			return err
		}
		if class != want {
			return fail(CodeInvalidErrorClass, "code %q requires class %q", code, want)
		}
		if _, err := stringField(m, "message"); err != nil {
			return err
		}
		step, err := optString(m, "step_id")
		if err != nil {
			return err
		}
		if code == CodeStreamInterrupted && step == "" {
			return fail(CodeMissingField, "stream_interrupted requires step_id")
		}
		if _, _, err := optInt(m, "retry_after_ms", 0, 600000); err != nil {
			return err
		}
		return nil
	},
}
