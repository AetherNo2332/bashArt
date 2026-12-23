package api

import "errors"

// The frozen platform v1 status vocabulary the credential rules produce. The
// error envelope is the wire shape of every platform failure, so the statuses
// travel with it instead of being spelled out per call site.
const (
	StatusUnauthorized    = 401
	StatusForbidden       = 403
	StatusUpgradeRequired = 426
)

// ErrApprovalExpired classifies an AgentApproval credential whose signed
// expiry is in the past (or absent). Other verification failures such as a
// forged signature, wrong token type or invalid claims never match it.
var ErrApprovalExpired = errors.New("agentgateway: approval credential has expired")
