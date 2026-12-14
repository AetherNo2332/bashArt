// Package policysettings is the dynamic strategy and limit centre: one table of
// JSON values plus a KV version broadcast, replacing every os.Getenv switch and
// every hand-rolled feature_flags table in the old code base.
package policysettings

import "bashart/backend/capability/policysettings/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Store    = api.Store
	Setting  = api.Setting
	Snapshot = api.Snapshot
)

const (
	VersionKey              = api.VersionKey
	MaxSnapshotKeys         = api.MaxSnapshotKeys
	KeyAutoRefundEnabled    = api.KeyAutoRefundEnabled
	KeyEmailDomainWhitelist = api.KeyEmailDomainWhitelist
	KeyAllowUserS3          = api.KeyAllowUserS3
	KeySMSEmailRegistration = api.KeySMSEmailRegistration
	KeyWorkbenchEnabled     = api.KeyWorkbenchEnabled
)
