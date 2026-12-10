// Package taskprincipal mints task-owner identities from persisted account facts.
package taskprincipal

import (
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

type AccountReader func(string) (*model.User, error)

// Resolve preserves the task entry point's error identities and capability
// defaults. Lookup failures intentionally have the same identity as no account.
func Resolve(read AccountReader, userID string) (identity.Principal, error) {
	if read == nil {
		return identity.Principal{}, identity.ErrTaskPrincipalUnavailable
	}
	user, err := read(userID)
	if err != nil || user == nil {
		return identity.Principal{}, identity.ErrTaskPrincipalAccount
	}
	facts, err := modelaccess.AccountFacts(user, modelaccess.DefaultCapabilities())
	if err != nil {
		return identity.Principal{}, err
	}
	return authz.NewFactory().User(facts)
}
