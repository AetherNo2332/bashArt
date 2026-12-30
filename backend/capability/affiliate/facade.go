// Package affiliate exposes only aliases and constants at the domain root; all
// logic lives in the invariant subpackages (binding, commission).
package affiliate

import "bashart/backend/capability/affiliate/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Binder              = api.Binder
	Commissioner        = api.Commissioner
	SettingsReader      = api.SettingsReader
	CommissionReader    = api.CommissionReader
	OverviewReader      = api.OverviewReader
	AdminPromoterReader = api.AdminPromoterReader
	EligibilityReader   = api.EligibilityReader
	BonusReader         = api.BonusReader
	BonusAdmin          = api.BonusAdmin

	Settings                  = api.Settings
	BindRequest               = api.BindRequest
	CommissionRequest         = api.CommissionRequest
	CommissionForOrderRequest = api.CommissionForOrderRequest
	CommissionAmount          = api.CommissionAmount
	CommissionRecord          = api.CommissionRecord
	CommissionQuery           = api.CommissionQuery
	CommissionPage            = api.CommissionPage
	ReferralStats             = api.ReferralStats
	ReferralOverview          = api.ReferralOverview
	ReferralInvitee           = api.ReferralInvitee
	ReferralInviteeQuery      = api.ReferralInviteeQuery
	ReferralInviteePage       = api.ReferralInviteePage
	AdminPromoterSummary      = api.AdminPromoterSummary

	EligibilityView   = api.EligibilityView
	BonusPolicy       = api.BonusPolicy
	BonusStatus       = api.BonusStatus
	CheckinGrant      = api.CheckinGrant
	BonusCreditRequest = api.BonusCreditRequest
	BonusGrantRecord  = api.BonusGrantRecord
)

const (
	SettingKeyEnabled = api.SettingKeyEnabled
	SettingKeyMode    = api.SettingKeyMode
	SettingKeyRateBPS = api.SettingKeyRateBPS
	ModeAll           = api.ModeAll
	ModeAssigned      = api.ModeAssigned
	DefaultRateBPS    = api.DefaultRateBPS
	MaxRateBPS        = api.MaxRateBPS
	DefaultPageSize   = api.DefaultPageSize
	MaxPageSize       = api.MaxPageSize
	ReferencePrefix   = api.ReferencePrefix

	SettingKeySignupBonus  = api.SettingKeySignupBonus
	SettingKeyCheckinBonus = api.SettingKeyCheckinBonus
	DefaultSignupBonusMicrocredits  = api.DefaultSignupBonusMicrocredits
	DefaultCheckinBonusMicrocredits = api.DefaultCheckinBonusMicrocredits
	MaxBonusMicrocredits            = api.MaxBonusMicrocredits

	GrantTypeSignup    = api.GrantTypeSignup
	GrantTypeCheckin   = api.GrantTypeCheckin
	TargetTypeAffiliateBonus = api.TargetTypeAffiliateBonus

	CodeCharset   = api.CodeCharset
	CodeLength     = api.CodeLength
	MaxCodeRetries = api.MaxCodeRetries
)
