// axis: assets.api.quota | root: QuotaStatus

package api

import (
	storagequotaapi "bashart/backend/capability/storagequota/api"
)

// The quota status read model and the reservation request are one invariant:
// both describe one account's admission against the injected storagequota port.

// QuotaStatus is the read model handed back by the injected storagequota port.
// The shape is declared once on the storagequota public contract and aliased
// here so the assets port keeps its own export name; assets keeps no second
// quota rule, grant ledger or used counter.
type QuotaStatus = storagequotaapi.QuotaStatus

// UploadReserveRequest is the identity and size of one upload being reserved.
type UploadReserveRequest = storagequotaapi.UploadReserveRequest
