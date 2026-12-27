package api

import "time"

// This file holds the payment-owned DTOs of the channel configuration
// management plane: the manifest-derived catalog, the masked current config,
// the administrator write shape, the connection probe and the singleton
// currency/rate settings. They are plain value types (no ORM tags, no IO) so
// the HTTP surface and the P2 frontend can consume them through api/ only.
//
// Secret discipline: a ChannelConfigField with Secret=true never carries a
// plaintext value on a read. Its Value is always empty and Configured reports
// whether a sealed token is stored. On a write an empty secret value means
// "keep the previously sealed value"; the capability seals it with a
// per-(channel, field) association before anything reaches the store.

// ChannelConfigField is one configuration field declaration plus, on a
// current-config view, its masked value. Type is the manifest field type:
// text, password, textarea, select or tags-multiselect.
type ChannelConfigField struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Secret     bool     `json:"secret"`
	Required   bool     `json:"required"`
	Default    string   `json:"default,omitempty"`
	Options    []string `json:"options,omitempty"`
	Value      string   `json:"value,omitempty"`
	Configured bool     `json:"configured"`
}

// ChannelCapabilities is the order-operation support of a channel.
type ChannelCapabilities struct {
	QueryOrder bool `json:"query_order"`
	CloseOrder bool `json:"close_order"`
	TradeBill  bool `json:"trade_bill"`
}

// ChannelExpiryPolicy bounds the auto-close minutes of an order on a channel.
type ChannelExpiryPolicy struct {
	DefaultMinutes int `json:"default_minutes"`
	MinMinutes     int `json:"min_minutes"`
	MaxMinutes     int `json:"max_minutes"`
}

// ChannelCatalogView is one channel's declaration metadata, derived from its
// manifest. Fields carry declarations only (Value/Configured are empty); the
// capability never keeps a second hand-written channel list.
type ChannelCatalogView struct {
	ID                    string                         `json:"id"`
	Label                 string                         `json:"label"`
	Icon                  string                         `json:"icon"`
	CheckoutMode          string                         `json:"checkout_mode"`
	CheckoutModeOptions   []string                       `json:"checkout_mode_options"`
	Capabilities          ChannelCapabilities            `json:"capabilities"`
	CapabilitiesByVersion map[string]ChannelCapabilities `json:"capabilities_by_version"`
	SettlementCurrencies  []string                       `json:"settlement_currencies"`
	IdentityFields        []string                       `json:"identity_fields"`
	ExpiryPolicy          ChannelExpiryPolicy            `json:"expiry_policy"`
	Fields                []ChannelConfigField           `json:"fields"`
	PaymentMethods        map[string]string              `json:"payment_methods"`
	MethodsField          string                         `json:"methods_field"`
}

// ChannelConfigView is one channel's persisted configuration, masked for
// administrator display. Status is "available" (fully configured and enabled),
// "disabled" (fully configured but off) or "unconfigured" (a required field is
// missing). UpdatedAt/UpdatedBy are the last persisted version's stamp.
type ChannelConfigView struct {
	ChannelID         string               `json:"channel_id"`
	Enabled           bool                 `json:"enabled"`
	Version           int                  `json:"version"`
	CloseAfterMinutes int                  `json:"close_after_minutes"`
	Fields            []ChannelConfigField `json:"fields"`
	Status            string               `json:"status"`
	UpdatedAt         time.Time            `json:"updated_at"`
	UpdatedBy         string               `json:"updated_by"`
}

// ChannelConfigWrite is an administrator's configuration write. Values is the
// field-name -> value map; a secret field with an empty string keeps its
// previously sealed value. CloseAfterMinutes<=0 takes the manifest default.
// ChannelID is sourced from the route path segment by the HTTP surface, not
// from the request body; it rides along only on the in-process seam, so the
// tag "-" keeps it off the wire DTO and the generated frontend shape.
type ChannelConfigWrite struct {
	ChannelID         string            `json:"-"`
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"close_after_minutes"`
	Values            map[string]string `json:"values"`
}

// ChannelProbeResult is the outcome of testing one channel's wiring. Message
// carries the provider's human-readable detail; it is never a secret.
type ChannelProbeResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// PaymentSettings is the singleton currency/rate setting. USDCNYRateMicros is
// fixed-point: 1_000_000 means 1 USD = 1 CNY.
type PaymentSettings struct {
	DefaultCurrency  string    `json:"default_currency"`
	USDCNYRateMicros int64     `json:"usd_cny_rate_micros"`
	UpdatedAt        time.Time `json:"updated_at"`
	UpdatedBy        string    `json:"updated_by"`
}

// PaymentSettingsWrite is the administrator write shape for PaymentSettings.
type PaymentSettingsWrite struct {
	DefaultCurrency  string `json:"default_currency"`
	USDCNYRateMicros int64  `json:"usd_cny_rate_micros"`
}

// ChannelConfigRecord is the payment-owned persistence row of one immutable
// channel configuration version. ConfigCipher is JSON of field-name -> either
// plaintext (non-secret) or a credential.Seal token for secrets; only the
// store sees it. ConfigDigest is the digest of the canonical plaintext JSON,
// so a version can be proven unchanged without opening the cipher.
//
// It is a DTO (declared here rather than api/deps.go) so the store adapter can
// name it without violating G3; the ChannelConfigs port in deps.go references
// it by this package-local name.
type ChannelConfigRecord struct {
	ChannelID         string
	Version           int
	Enabled           bool
	CloseAfterMinutes int
	ConfigCipher      string
	ConfigDigest      string
	UpdatedAt         time.Time
	UpdatedBy         string
}
