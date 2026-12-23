// axis: identity.api.code | root: Code

package api

import (
	"time"
)

// The stored row and its caller-facing projection are one invariant: a challenge
// never carries the secret.

// Code is one verification-code row. CodeHash never leaves the process.
type Code struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id,omitempty"`
	SessionID      string    `json:"session_id,omitempty"`
	Target         string    `json:"target"`
	Channel        string    `json:"channel"`
	Purpose        string    `json:"purpose"`
	CodeHash       string    `json:"-"`
	CredentialHash string    `json:"-"`
	Attempts       int       `json:"attempts"`
	ExpiresAt      time.Time `json:"expires_at"`
	UsedAt         time.Time `json:"used_at,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Challenge is the caller-facing projection of an issued code: never the secret.
type Challenge struct {
	ID        string    `json:"id"`
	Target    string    `json:"target"`
	Channel   string    `json:"channel"`
	Purpose   string    `json:"purpose"`
	ExpiresAt time.Time `json:"expires_at"`
}
