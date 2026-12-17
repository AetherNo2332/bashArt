package agentgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	identityapi "bashart/backend/capability/identity/api"
)

// approvalTarget/approvalClaims are declared in tokens.go; the wire binding
// below is the Node -> Go introspection payload from B02 section 4.

type approvalTime struct {
	Time  time.Time
	Valid bool
}

// UnmarshalJSON accepts the Node JSON representation of expires_at: an RFC3339
// (nano) string, or a positive Unix-seconds / Unix-milliseconds number.
// Anything else is invalid, which makes the approval ineligible rather than
// accidentally extending it.
func (t *approvalTime) UnmarshalJSON(data []byte) error {
	t.Time = time.Time{}
	t.Valid = false
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		if value == "" {
			return nil
		}
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return err
		}
		t.Time = parsed
		t.Valid = true
		return nil
	}
	var raw int64
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if raw <= 0 {
		return nil
	}
	// Distinguish epoch milliseconds (JS Date.now()) from epoch seconds; no
	// realistic approval expiry expressed in seconds reaches 1e12.
	if raw >= 1_000_000_000_000 {
		t.Time = time.UnixMilli(raw).UTC()
	} else {
		t.Time = time.Unix(raw, 0).UTC()
	}
	t.Valid = true
	return nil
}

// approvalBinding is the subset of the Node-owned approval row that Go needs
// to verify ownership and mint a credential bound to the exact operation.
type approvalBinding struct {
	ID                string         `json:"id"`
	OwnerUserID       string         `json:"owner_user_id"`
	RunID             string         `json:"run_id"`
	OperationID       string         `json:"operation_id"`
	Target            approvalTarget `json:"target"`
	DefinitionID      string         `json:"definition_id"`
	DefinitionVersion int            `json:"definition_version"`
	ToolName          string         `json:"tool_name"`
	ToolVersion       int            `json:"tool_version"`
	CallDigest        string         `json:"call_digest"`
	Status            string         `json:"status"`
	ExpiresAt         approvalTime   `json:"expires_at"`
	Summary           string         `json:"summary"`
}

func nonEmpty(value string) bool { return strings.TrimSpace(value) != "" }

// EligibleForApproval reports whether a pending approval may receive a fresh
// signed credential. It requires every bound field and a still-future expiry.
func (b approvalBinding) EligibleForApproval(now time.Time) bool {
	if b.Status != "pending" || !b.ExpiresAt.Valid || !b.ExpiresAt.Time.After(now) {
		return false
	}
	return nonEmpty(b.RunID) && nonEmpty(b.OperationID) &&
		nonEmpty(b.Target.Type) && nonEmpty(b.Target.ID) &&
		nonEmpty(b.DefinitionID) && b.DefinitionVersion >= 1 &&
		nonEmpty(b.ToolName) && b.ToolVersion >= 1 &&
		nonEmpty(b.CallDigest)
}

// gatewayFailure is an internal mapping from a failed Node call to the public
// legacy error shape.
type gatewayFailure struct {
	status int
	reason string
	cause  error
}

// decodeApprovalBinding reads the B02 section 4 binding object. It accepts the
// direct object and tolerates a single {"approval": {...}} wrapper so a Node
// view projection can be reused without changing any bound field semantics.
func decodeApprovalBinding(body []byte) (approvalBinding, error) {
	var binding approvalBinding
	if err := json.Unmarshal(body, &binding); err != nil {
		return approvalBinding{}, err
	}
	if binding.ID != "" || binding.OwnerUserID != "" || binding.Status != "" {
		return binding, nil
	}
	var envelope struct {
		Approval *approvalBinding `json:"approval"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Approval != nil {
		return *envelope.Approval, nil
	}
	return binding, nil
}

// fetchApprovalBinding reads the binding from the Node private endpoint using
// the same delegation (and trust headers) as the forwarded decision. Node
// errors are mapped to the retired public contract: 404/409 remain the old
// not-found/conflict result, anything else is agent_unavailable.
func (g *AgentWorkerGateway) fetchApprovalBinding(ctx context.Context, approvalID string, principal identityapi.Principal, reqID, delegation string) (approvalBinding, *gatewayFailure) {
	target := g.joinURL(&url.URL{Path: internalApprovalPathPrefix + approvalID})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("build approval introspection request: %w", err)}
	}
	req.Header.Set(ContractVersionHeader, ContractVersion)
	req.Header.Set(UserIDHeader, principal.UserID)
	if principal.SessionID != "" {
		req.Header.Set(SessionIDHeader, principal.SessionID)
	}
	req.Header.Set(DelegationHeader, delegation)
	req.Header.Set(RequestIDHeader, reqID)
	req.Header.Set("Accept", "application/json")
	// Deliberately no approval credential on the read: the client cannot mint
	// one and the gateway is only fetching the binding here.

	resp, err := g.client.Do(req)
	if err != nil {
		return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("approval introspection request: %w", err)}
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxIntrospectionBodyBytes+1))
		if readErr != nil {
			return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("read approval binding: %w", readErr)}
		}
		if len(body) > maxIntrospectionBodyBytes {
			return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: errors.New("approval binding response is too large")}
		}
		binding, decodeErr := decodeApprovalBinding(body)
		if decodeErr != nil {
			return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("decode approval binding: %w", decodeErr)}
		}
		return binding, nil
	case http.StatusNotFound:
		return approvalBinding{}, &gatewayFailure{status: http.StatusNotFound, reason: "approval_decision_failed", cause: errors.New("approval not found")}
	case http.StatusConflict:
		return approvalBinding{}, &gatewayFailure{status: http.StatusConflict, reason: "approval_decision_failed", cause: errors.New("approval is not decidable")}
	default:
		return approvalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("approval introspection returned status %d", resp.StatusCode)}
	}
}

// serveApprovalDecide implements the D4 special flow:
//
//  1. authenticate caller (done by ServeHTTP) and validate the public decide
//     body exactly like the retired handler;
//  2. read the approval binding from Node with contract + delegation headers;
//  3. require owner_user_id == caller (another account is the legacy 404, so
//     approval existence is not disclosed across accounts);
//  4. sign an AgentApproval credential only when the caller chose approve, the
//     row is still pending, unexpired, complete and bound to this ID; its exp
//     is min(approval.expires_at, now+ApprovalTTL);
//  5. forward the original public body unchanged, attaching the credential
//     only in that eligible case. Deny and already-decided replays are
//     forwarded without any credential so Node owns idempotency/conflicts.
func (g *AgentWorkerGateway) serveApprovalDecide(w http.ResponseWriter, r *http.Request, principal identityapi.Principal, reqID, delegation, approvalID string) {
	body, readErr := io.ReadAll(io.LimitReader(r.Body, maxDecideBodyBytes+1))
	if readErr != nil || len(body) > maxDecideBodyBytes {
		writePublicError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	var wire struct {
		Decision       string `json:"decision"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	// Decode exactly as the retired handler did (first JSON value, unknown
	// fields ignored) so validation precedence stays compatible.
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&wire); err != nil {
		writePublicError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	idempotencyKey := strings.TrimSpace(wire.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	if (wire.Decision != "approve" && wire.Decision != "deny") || idempotencyKey == "" {
		writePublicError(w, http.StatusBadRequest, "invalid_decision")
		return
	}

	binding, failure := g.fetchApprovalBinding(r.Context(), approvalID, principal, reqID, delegation)
	if failure != nil {
		if r.Context().Err() != nil {
			return
		}
		if failure.status >= http.StatusInternalServerError {
			g.log("agentgateway: approval introspection for %s failed: %v", approvalID, failure.cause)
		}
		writePublicError(w, failure.status, failure.reason)
		return
	}
	// Old getApprovalQuery/DecideApproval were owner-scoped, so another
	// account's approval looked exactly like a missing one: 404
	// approval_decision_failed. Keep that non-disclosure semantic.
	if binding.OwnerUserID != principal.UserID {
		writePublicError(w, http.StatusNotFound, "approval_decision_failed")
		return
	}
	if binding.ID != approvalID {
		g.log("agentgateway: approval introspection returned a different approval id")
		writePublicError(w, http.StatusServiceUnavailable, "agent_unavailable")
		return
	}

	credential := ""
	if wire.Decision == "approve" {
		switch binding.Status {
		case "pending":
			now := g.now()
			if !binding.EligibleForApproval(now) {
				// A stale/expired or incomplete pending row never gets a
				// credential and is not forwarded as an approve decision.
				writePublicError(w, http.StatusConflict, "approval_decision_failed")
				return
			}
			claims, ok := g.approvalClaimsFor(binding, now)
			if !ok {
				writePublicError(w, http.StatusConflict, "approval_decision_failed")
				return
			}
			signed, err := signApproval(g.approvalKey, claims)
			if err != nil {
				g.log("agentgateway: approval credential signing failed: %v", err)
				writePublicError(w, http.StatusInternalServerError, "internal")
				return
			}
			credential = signed
		case "expired":
			// Old ErrApprovalExpired mapped to 409 approval_decision_failed.
			writePublicError(w, http.StatusConflict, "approval_decision_failed")
			return
		default:
			// "approved"/"denied"/unknown status: do not invent a credential.
			// Let Node return the idempotent original result or its conflict.
		}
	}

	g.forward(w, r, principal, reqID, delegation, bytes.NewReader(body), int64(len(body)), credential)
}

// approvalClaimsFor builds the frozen AgentApproval claims for an eligible
// binding. exp is min(approval.expires_at, now+ApprovalTTL) and must be in the
// future; iat is the issuing clock.
func (g *AgentWorkerGateway) approvalClaimsFor(binding approvalBinding, now time.Time) (approvalClaims, bool) {
	if !binding.EligibleForApproval(now) {
		return approvalClaims{}, false
	}
	nowUnix := now.Unix()
	exp := binding.ExpiresAt.Time.Unix()
	if capExp := now.Add(g.approvalTTL).Unix(); capExp < exp {
		exp = capExp
	}
	if exp <= nowUnix {
		return approvalClaims{}, false
	}
	return approvalClaims{
		V:                 1,
		Aud:               approvalAudience,
		ApprovalID:        binding.ID,
		OwnerUserID:       binding.OwnerUserID,
		RunID:             binding.RunID,
		OperationID:       binding.OperationID,
		Target:            approvalTarget{Type: binding.Target.Type, ID: binding.Target.ID},
		DefinitionID:      binding.DefinitionID,
		DefinitionVersion: binding.DefinitionVersion,
		ToolName:          binding.ToolName,
		ToolVersion:       binding.ToolVersion,
		CallDigest:        binding.CallDigest,
		Iat:               nowUnix,
		Exp:               exp,
	}, true
}
