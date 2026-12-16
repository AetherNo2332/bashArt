// Package logicalmodel owns the public model catalog, immutable revisions,
// group-scoped routing and the durable route-attempt dispatch journal.
package logicalmodel

import "bashart/backend/capability/logicalmodel/api"

type (
	Directory      = api.Directory
	Admin          = api.Admin
	Router         = api.Router
	Groups         = api.Groups
	Attempts       = api.Attempts
	LogicalModel   = api.LogicalModel
	Revision       = api.Revision
	Route          = api.Route
	PriceSKU       = api.PriceSKU
	RouteAttempt   = api.RouteAttempt
	RouteCandidate = api.RouteCandidate
	ResolvedRoute  = api.ResolvedRoute
	GroupOverride  = api.GroupOverride
	UserGroup      = api.UserGroup
	GroupPolicy    = api.GroupPolicy
	DispatchState  = api.DispatchState
)

const (
	MaxUserGroupRatioBPS = api.MaxUserGroupRatioBPS
	MaxMultiplierBPS     = api.MaxMultiplierBPS
	CurrencyCredits      = api.CurrencyCredits
	CurrencyUSD          = api.CurrencyUSD
	CurrencyCNY          = api.CurrencyCNY

	DispatchNotSent           = api.DispatchNotSent
	DispatchSubmissionUnknown = api.DispatchSubmissionUnknown
	DispatchAccepted          = api.DispatchAccepted
	DispatchRejectedNoJob     = api.DispatchRejectedNoJob
)
