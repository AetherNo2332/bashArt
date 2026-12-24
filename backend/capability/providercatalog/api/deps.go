// axis: none
package api

import (
	"context"
	"time"
)

// CatalogFetcher is the outbound catalog source port. The injected
// implementation owns https-only enforcement, body size caps (MaxCatalogBytes)
// and request timeouts; a nil port fails closed.
type CatalogFetcher interface {
	Fetch(ctx context.Context, req CatalogRequest) (CatalogResponse, error)
}

// UpstreamValidator checks an administrator API key against a provider's
// BaseURL and returns the upstream model keys. It returns ErrInvalidCredentials
// on upstream auth failure and ErrUpstreamUnavailable on transport/server
// failure; a nil port fails closed.
type UpstreamValidator interface {
	ValidateKey(ctx context.Context, baseURL, apiKey string) ([]string, error)
}

// ChannelInstaller is the narrow write port into capability/channeladmin's api
// write surface. assembly/ adapts it to channeladminapi.Admin; this capability
// never imports channeladmin implementations or reads its tables.
type ChannelInstaller interface {
	Install(ctx context.Context, req ChannelInstallRequest) (ChannelInstallResult, error)
}

// ProtocolSupport decides whether a catalog model's protocol/capability pair
// is supported by the current build. A nil port fails closed.
type ProtocolSupport interface {
	Supported(protocol, capability string) bool
}

// InstalledCounter reads the number of installed channels per catalog provider.
// A nil port fails closed.
type InstalledCounter interface {
	Counts(ctx context.Context, providerIDs []string) (map[string]int, error)
}

// Deps is the complete dependency statement of capability/providercatalog.
// Every port may be nil; nil ports fail closed with ErrUnavailable (503) and
// never synthesize a live catalog or a successful install.
type Deps struct {
	// CatalogURL is the remote static JSON catalog URL, injected by assembly.
	CatalogURL string
	// Disabled turns the catalog off without contacting the remote source.
	Disabled bool
	Catalog  CatalogFetcher
	Upstream UpstreamValidator
	Installer ChannelInstaller
	Protocols ProtocolSupport
	Installed InstalledCounter
	Now       func() time.Time
}
