package verification

import "bashart/backend/capability/identity/verification/internal"

// Channels and purposes are the closed sets a code may be issued for. Only the
// ones the module (and therefore the surface) names are exported; the email
// verification purpose and the numeric code policy stay in internal/, which
// aliases the one definition in foundation/verification (10m TTL, 5 attempts,
// 60s cooldown, 5/hour and 20/day), so the subpackage export budget carries no
// dead vocabulary.
const (
	ChannelEmail = internal.ChannelEmail
	ChannelSMS   = internal.ChannelSMS

	PurposeLogin         = internal.PurposeLogin
	PurposeChangeEmail   = internal.PurposeChangeEmail
	PurposeResetPassword = internal.PurposeResetPassword
)
