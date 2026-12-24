// axis: none
// Package providercatalog is the admin provider directory wizard capability.
// It parses a remote static JSON catalog, refreshes it on explicit request,
// validates administrator API keys against upstream providers and installs
// selected models through the channeladmin api write port.
//
// The contract lives in api/, parsing and pricing in source/, and the HTTP
// adapter in surface/http/. The domain root is a thin aggregate of aliases
// and constants; no module-level mutable state is kept.
package providercatalog

import "bashart/backend/capability/providercatalog/api"

// Public aliases only; the rules stay in the capability's own subpackages.
type (
	CatalogView             = api.CatalogView
	CatalogSnapshot         = api.CatalogSnapshot
	Tag                     = api.Tag
	Provider                = api.Provider
	KeyGuide                = api.KeyGuide
	Model                   = api.Model
	PriceTier               = api.PriceTier
	CostMicrocredits        = api.CostMicrocredits
	VerifyRequest           = api.VerifyRequest
	VerifyResult            = api.VerifyResult
	InstallRequest          = api.InstallRequest
	InstallModel            = api.InstallModel
	InstallResult           = api.InstallResult
	ChannelInstallRequest   = api.ChannelInstallRequest
	ChannelInstallResult    = api.ChannelInstallResult
)

const (
	SourceLive              = api.SourceLive
	SourceCache             = api.SourceCache
	SourceUnavailable       = api.SourceUnavailable
	SourceDisabled          = api.SourceDisabled
	SchemaVersion           = api.SchemaVersion
	MaxRecommendedModels    = api.MaxRecommendedModels
	MaxProviders            = api.MaxProviders
	MaxCatalogBytes         = api.MaxCatalogBytes
	MicrocreditsPerYuan     = api.MicrocreditsPerYuan
	MaxMarkupPercent        = api.MaxMarkupPercent
	CatalogTTL              = api.CatalogTTL
	UnsupportedProtocolReason = api.UnsupportedProtocolReason
)
