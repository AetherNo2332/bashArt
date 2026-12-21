// Package channeladmin owns the system-channel catalog and its redacted call
// log. Custom relay channels and online probing are intentionally outside W1.
package channeladmin

import "bashart/backend/capability/channeladmin/api"

type (
	Directory          = api.Directory
	Admin              = api.Admin
	CallLogger         = api.CallLogger
	CredentialReader   = api.CredentialReader
	Channel            = api.Channel
	ChannelSnapshot    = api.ChannelSnapshot
	ChannelWrite       = api.ChannelWrite
	ChannelCredentials = api.ChannelCredentials
	ChannelModel       = api.ChannelModel
	ChannelModelRow    = api.ChannelModelRow
	ChannelHealthSnapshot = api.ChannelHealthSnapshot
	ChannelModelHealthSnapshot = api.ChannelModelHealthSnapshot
	UpstreamModelCandidate = api.UpstreamModelCandidate
	ProbeResult        = api.ProbeResult
	PriceTier          = api.PriceTier
	PriceTierSelector  = api.PriceTierSelector
	ApiCallLog         = api.ApiCallLog
)

const ScopeSystem = api.ScopeSystem
