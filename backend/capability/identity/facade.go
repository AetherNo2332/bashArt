// Package identity is the identity capability: principals and sessions, target
// authorization, worker grants and the account workflows (local credentials,
// verification codes, federated login, profile and avatar). The domain root is a
// thin aggregate: it wires the invariant subpackages and forwards.
package identity

import (
	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/scopeauthz"
	"bashart/backend/capability/identity/session"
	"bashart/backend/capability/identity/workergrant"
)

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Authenticator      = api.Authenticator
	PrincipalIssuer    = api.PrincipalIssuer
	TargetAuthorizer   = api.TargetAuthorizer
	WorkerGrantManager = api.WorkerGrantManager

	Principal      = api.Principal
	AccessRequest  = api.AccessRequest
	Capability     = api.Capability
	User           = api.User
	Session        = api.Session
	Cookie         = api.Cookie
	Identity       = api.Identity
	Grant          = api.Grant
	GrantRequest   = api.GrantRequest
	Claims         = api.Claims
	Challenge      = api.Challenge
	OAuthBegin     = api.OAuthBegin
	OAuthComplete  = api.OAuthComplete
	AuthURL        = api.AuthURL
	PublicAuthUser = api.PublicAuthUser
	Profile        = api.Profile

	IdentityPolicyAdmin = api.IdentityPolicyAdmin
	IdentityPolicy     = api.IdentityPolicy

	ActivityMetricsReader     = api.ActivityMetricsReader
	UserActivityQuery         = api.UserActivityQuery
	UserActivityMetricsResult = api.UserActivityMetricsResult
	ActivityMetricPeriod      = api.ActivityMetricPeriod
	ActivityTrendDay          = api.ActivityTrendDay

	UserOverviewReader = api.UserOverviewReader
	UserOverviewTotals = api.UserOverviewTotals
)

// The policy constants consumers need without importing a subpackage.
const (
	MaxResolvedOwners        = scopeauthz.MaxResolvedOwners
	DecisionTTL              = scopeauthz.DecisionTTL
	SessionCookieName        = session.CookieName
	SessionCookiePath        = session.CookiePath
	RunLeaseKind             = workergrant.RunLeaseKind
	TaskGrantKind            = workergrant.TaskGrantKind
	KeyIdentityPolicy        = api.KeyIdentityPolicy
	ActivityScopeLoginActive = api.ActivityScopeLoginActive
)
