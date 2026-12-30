// axis: identity.api.grant | root: GrantRequest

package api

import (
	"time"
)

// The request, the issued bearer token and the verified claims are one invariant:
// a grant is only meaningful as that triple.

// GrantRequest asks for one grant. For a worker grant (run lease or task grant)
// Body is the payload the grant is bound to: verifying a different body fails.
// For a control grant (Kind "control_grant") the binding fields below are
// required, Body must be empty and the lifetime is fixed at 24 hours.
// seam: identity/grant / 内部授权端口入参（Body []byte），不出 wire
type GrantRequest struct {
	Kind   string
	RunID  string
	TaskID string
	UserID string
	Body   []byte

	TargetKind   string
	TargetID     string
	OwnerUserID  string
	Epoch        int64
	Capabilities []Capability
}

// Grant is an issued bearer token. For a worker grant only Token and ExpiresAt
// are populated; a control grant additionally carries its binding: the grant
// id (ID, also the revocation-marker key), the subject and owner accounts, the
// target identity and epoch, the granted capabilities and the issue time.
type Grant struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`

	ID           string       `json:"id,omitempty"`
	Subject      string       `json:"subject,omitempty"`
	OwnerUserID  string       `json:"owner_user_id,omitempty"`
	TargetKind   string       `json:"target_kind,omitempty"`
	TargetID     string       `json:"target_id,omitempty"`
	Epoch        int64        `json:"epoch,omitempty"`
	Capabilities []Capability `json:"capabilities,omitempty"`
	IssuedAt     time.Time    `json:"issued_at,omitempty"`
}

// Claims is the verified content of a grant. Worker grants and control grants
// share the envelope: a worker grant fills RunID/TaskID/Nonce/BodyHash, while a
// control grant fills the binding fields below (GrantID, OwnerUserID,
// TargetKind, TargetID, Epoch, Capabilities) and leaves the nonce empty.
type Claims struct {
	Kind      string    `json:"kind"`
	RunID     string    `json:"run_id"`
	TaskID    string    `json:"task_id"`
	UserID    string    `json:"user_id"`
	Nonce     string    `json:"nonce"`
	BodyHash  string    `json:"body_hash"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	GrantID      string       `json:"grant_id,omitempty"`
	OwnerUserID  string       `json:"owner_user_id,omitempty"`
	TargetKind   string       `json:"target_kind,omitempty"`
	TargetID     string       `json:"target_id,omitempty"`
	Epoch        int64        `json:"epoch,omitempty"`
	Capabilities []Capability `json:"capabilities,omitempty"`
}
