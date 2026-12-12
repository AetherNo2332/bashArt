package runops

import (
	"bytes"
	"encoding/json"
	"strings"
)

// FacadePortsFactory binds a fresh session to the caller's current store
// transaction. Every returned callback must use that same transaction; the
// factory runs only after the checkpoint has been decoded and validated.
type FacadePortsFactory func(FacadeScope, *FacadeState) (FacadePorts, error)

// NewFacadeSessionFromCheckpoint decodes the command-owned facade fields from a
// runtime checkpoint and freezes one call's identity facts into a session.
//
// The checkpoint argument is authoritative: it replaces scope.Checkpoint and is
// returned unchanged as the comparison baseline for ApplyFacadeEffect. Empty or
// JSON null checkpoints are treated as unavailable, invalid JSON propagates the
// decode error, and blank owner identity fails closed because the session would
// otherwise accept matching blank user/canvas IDs at the ledger boundary.
// Ownership checks, repo access and the surrounding transaction stay with the
// caller.
func NewFacadeSessionFromCheckpoint(scope FacadeScope, checkpoint json.RawMessage, ports FacadePortsFactory) (*CommandSession, *FacadeState, json.RawMessage, error) {
	if ports == nil || len(bytes.TrimSpace(checkpoint)) == 0 ||
		strings.TrimSpace(scope.UserID) == "" || strings.TrimSpace(scope.CanvasID) == "" {
		return nil, nil, nil, ErrUnavailable
	}
	var owned *FacadeState
	if err := json.Unmarshal(checkpoint, &owned); err != nil {
		return nil, nil, nil, err
	}
	if owned == nil {
		return nil, nil, nil, ErrUnavailable
	}
	scope.Checkpoint = checkpoint
	bound, err := ports(scope, owned)
	if err != nil {
		return nil, nil, nil, err
	}
	return NewCommandSession(scope, owned, bound), owned, checkpoint, nil
}
