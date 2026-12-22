package http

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

	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/foundation/identity"
)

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
func decodeApprovalBinding(body []byte) (api.ApprovalBinding, error) {
	var binding api.ApprovalBinding
	if err := json.Unmarshal(body, &binding); err != nil {
		return api.ApprovalBinding{}, err
	}
	if binding.ID != "" || binding.OwnerUserID != "" || binding.Status != "" {
		return binding, nil
	}
	var envelope struct {
		Approval *api.ApprovalBinding `json:"approval"`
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
func (h *Handler) fetchApprovalBinding(ctx context.Context, approvalID string, principal identity.Principal, reqID, delegation string) (api.ApprovalBinding, *gatewayFailure) {
	target := h.joinURL(&url.URL{Path: internalApprovalPathPrefix + approvalID})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("build approval introspection request: %w", err)}
	}
	req.Header.Set(api.ContractVersionHeader, api.ContractVersion)
	req.Header.Set(api.UserIDHeader, principal.UserID)
	if principal.SessionID != "" {
		req.Header.Set(api.SessionIDHeader, principal.SessionID)
	}
	req.Header.Set(api.DelegationHeader, delegation)
	req.Header.Set(api.RequestIDHeader, reqID)
	req.Header.Set("Accept", "application/json")
	// Deliberately no approval credential on the read: the client cannot mint
	// one and the gateway is only fetching the binding here.

	resp, err := h.client.Do(req)
	if err != nil {
		return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("approval introspection request: %w", err)}
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxIntrospectionBodyBytes+1))
		if readErr != nil {
			return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("read approval binding: %w", readErr)}
		}
		if len(body) > maxIntrospectionBodyBytes {
			return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: errors.New("approval binding response is too large")}
		}
		binding, decodeErr := decodeApprovalBinding(body)
		if decodeErr != nil {
			return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("decode approval binding: %w", decodeErr)}
		}
		return binding, nil
	case http.StatusNotFound:
		return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusNotFound, reason: "approval_decision_failed", cause: errors.New("approval not found")}
	case http.StatusConflict:
		return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusConflict, reason: "approval_decision_failed", cause: errors.New("approval is not decidable")}
	default:
		return api.ApprovalBinding{}, &gatewayFailure{status: http.StatusServiceUnavailable, reason: "agent_unavailable", cause: fmt.Errorf("approval introspection returned status %d", resp.StatusCode)}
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
func (h *Handler) serveApprovalDecide(w http.ResponseWriter, r *http.Request, principal identity.Principal, reqID, delegation, approvalID string) {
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

	binding, failure := h.fetchApprovalBinding(r.Context(), approvalID, principal, reqID, delegation)
	if failure != nil {
		if r.Context().Err() != nil {
			return
		}
		if failure.status >= http.StatusInternalServerError {
			h.log("agentgateway: approval introspection for %s failed: %v", approvalID, failure.cause)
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
		h.log("agentgateway: approval introspection returned a different approval id")
		writePublicError(w, http.StatusServiceUnavailable, "agent_unavailable")
		return
	}

	credential := ""
	if wire.Decision == "approve" {
		switch binding.Status {
		case "pending":
			// The module owns the eligibility rule and the credential lifetime:
			// a stale/expired or incomplete pending row never gets a credential
			// and is not forwarded as an approve decision.
			signed, ok, err := h.module.ApprovalCredential(binding)
			if err != nil {
				h.log("agentgateway: approval credential signing failed: %v", err)
				writePublicError(w, http.StatusInternalServerError, "internal")
				return
			}
			if !ok {
				writePublicError(w, http.StatusConflict, "approval_decision_failed")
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

	h.forward(w, r, principal, reqID, delegation, bytes.NewReader(body), int64(len(body)), credential)
}
