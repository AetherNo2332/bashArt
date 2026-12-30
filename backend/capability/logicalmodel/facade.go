// Package logicalmodel owns the public model catalog, immutable revisions,
// group-scoped routing and the durable route-attempt dispatch journal.
package logicalmodel

import "bashart/backend/capability/logicalmodel/api"

type (
	Directory            = api.Directory
	Admin                = api.Admin
	Router               = api.Router
	Groups               = api.Groups
	GroupRules           = api.GroupRules
	Attempts             = api.Attempts
	Defaults             = api.Defaults
	LogicalModel         = api.LogicalModel
	ModelDefault         = api.ModelDefault
	ModelDefaultRow      = api.ModelDefaultRow
	ModelDefaultResolve  = api.ModelDefaultResolve
	ModelNameProjection  = api.ModelNameProjection
	FrontendModelSummary = api.FrontendModelSummary
	Revision             = api.Revision
	Route                = api.Route
	PriceSKU             = api.PriceSKU
	RouteAttempt         = api.RouteAttempt
	RouteCandidate       = api.RouteCandidate
	ResolvedRoute        = api.ResolvedRoute
	GroupOverride        = api.GroupOverride
	UserGroup            = api.UserGroup
	GroupPolicy          = api.GroupPolicy
	DispatchState        = api.DispatchState
	AdminModelView       = api.AdminModelView
	AdminModelDetail     = api.AdminModelDetail
	AdminRouteView       = api.AdminRouteView
	RouteEvaluation      = api.RouteEvaluation
	SimulationIntent     = api.SimulationIntent
	SimulationResult     = api.SimulationResult
	SimulationCandidate  = api.SimulationCandidate
	ActionStatusResult   = api.ActionStatusResult
	FrontendModelDetail  = api.FrontendModelDetail
	RevisionPublishInput = api.RevisionPublishInput
	GroupChannelGrantInput  = api.GroupChannelGrantInput
	GroupChannelGrantResult = api.GroupChannelGrantResult
	UserModelDefaultInput   = api.UserModelDefaultInput
	AdminModelDefaultInput  = api.AdminModelDefaultInput
	Simulator            = api.Simulator
)

const (
	MaxUserGroupRatioBPS = api.MaxUserGroupRatioBPS
	MaxMultiplierBPS     = api.MaxMultiplierBPS
	CurrencyCredits      = api.CurrencyCredits
	CurrencyUSD          = api.CurrencyUSD
	CurrencyCNY          = api.CurrencyCNY

	ScopeSystem = api.ScopeSystem
	ScopeUser   = api.ScopeUser

	CapabilityText  = api.CapabilityText
	CapabilityImage = api.CapabilityImage
	CapabilityVideo = api.CapabilityVideo
	CapabilityAudio = api.CapabilityAudio

	DispatchNotSent           = api.DispatchNotSent
	DispatchSubmissionUnknown = api.DispatchSubmissionUnknown
	DispatchAccepted          = api.DispatchAccepted
	DispatchRejectedNoJob     = api.DispatchRejectedNoJob

	AvailabilityNoRoute            = api.AvailabilityNoRoute
	AvailabilityCapabilityConflict = api.AvailabilityCapabilityConflict
	AvailabilityNoRevision         = api.AvailabilityNoRevision
	AvailabilityModelDisabled      = api.AvailabilityModelDisabled
	AvailabilityChannelReadFailed  = api.AvailabilityChannelReadFailed
	AvailabilityGroupUnavailable   = api.AvailabilityGroupUnavailable
	AvailabilityIntentUnsupported  = api.AvailabilityIntentUnsupported
)
