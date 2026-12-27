package storagequota

import "bashart/backend/capability/storagequota/api"

// Facade aliases: the capability root re-exports the api contract surface so
// consumers depend on one entry point. The facade holds no logic, state or
// branching; every method lives on Module in module.go.

type QuotaReader = api.QuotaReader
type GrantReader = api.GrantReader
type GrantAdmin = api.GrantAdmin
type ReservationBooker = api.ReservationBooker
type StorageQuotaPolicyAdmin = api.StorageQuotaPolicyAdmin

type QuotaStatus = api.QuotaStatus
type StorageGrant = api.StorageGrant
type IssueGrantRequest = api.IssueGrantRequest
type AdminStorageOverview = api.AdminStorageOverview
type Reservation = api.Reservation
type UploadReserveRequest = api.UploadReserveRequest
type StorageQuotaPolicy = api.StorageQuotaPolicy
type PlanCapacity = api.PlanCapacity
type UserCapacityOverride = api.UserCapacityOverride

const (
	StorageOverLimitGracePeriod = api.StorageOverLimitGracePeriod
	DefaultBaseBytes            = api.DefaultBaseBytes
	DailyUploadBudgetBytes      = api.DailyUploadBudgetBytes
	ReservationTTL              = api.ReservationTTL
	MaxGrantDays                = api.MaxGrantDays

	GrantSourceAdmin   = api.GrantSourceAdmin
	GrantSourcePayment = api.GrantSourcePayment
)
