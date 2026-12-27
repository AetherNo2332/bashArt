// axis: assets.api.admin-salvage | root: SalvageRequest

package api

// Audit target_type and action tokens for the assets governance ledger. The
// target_type names the resource row; the action names the admin salvage write.
const (
	// TargetTypeAssetResource is the audit target type for one asset resource.
	TargetTypeAssetResource = "asset_resource"
	// ActionAdminSalvage records an administrator media salvage (upstream object
	// copied or re-sealed into the asset store and registered under a reference
	// key).
	ActionAdminSalvage = "assets.admin_salvage"
)

// Admin salvage caliber. SalvageMaxBytes is the ceiling on one salvaged object;
// SalvageSearchLimit caps the free-text account id list a directory search may
// return for one admin listing.
const (
	SalvageMaxBytes    int64 = 64 << 20
	SalvageSearchLimit       = 20
)

// SalvageRequest is one admin media salvage. Exactly one source is supplied:
// Bytes (server-supplied payload) or SourceURL (fetched through the injected
// outbound port). OwnerUserID is the account the salvaged resource belongs to;
// Kind is one of the closed media kinds; ReferenceKey is the idempotency key: a
// repeat salvage under the same (OwnerUserID, ReferenceKey) returns the existing
// resource without a second write.
// seam: assets/salvage / 管理员打捞端口入参（Bytes []byte），不出 wire
type SalvageRequest struct {
	SourceURL   string
	Bytes       []byte
	OwnerUserID string
	Kind        string
	ReferenceKey string
}

// SalvageResult is the outcome of an admin salvage. Existing reports whether the
// resource was already registered under the reference key (replay) or created
// by this call.
// seam: assets/salvage / 打捞端口结果，不出 wire
type SalvageResult struct {
	Resource Resource
	Existing bool
}
