package internal

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/outbound"
)

// Deps is the immutable URL policy.
type Deps struct {
	AllowInsecure     bool
	AllowPrivate      bool
	AllowedProxyHosts []string
}

// T validates and projects system channels.
type T struct {
	allowInsecure bool
	allowPrivate  bool
	proxyHosts    map[string]bool
}

// New freezes the policy.
func New(deps Deps) (*T, error) {
	t := &T{allowInsecure: deps.AllowInsecure, allowPrivate: deps.AllowPrivate, proxyHosts: map[string]bool{}}
	for _, raw := range deps.AllowedProxyHosts {
		host := strings.ToLower(strings.TrimSpace(raw))
		if host != "" {
			t.proxyHosts[host] = true
		}
	}
	return t, nil
}

// Validate checks the channel write.
func (t *T) Validate(channel api.ChannelWrite) error {
	if strings.TrimSpace(channel.Scope) != api.ScopeSystem {
		return fmt.Errorf("%w: scope must be %q", api.ErrScopeForbidden, api.ScopeSystem)
	}
	name := strings.TrimSpace(channel.Name)
	if name == "" || utf8.RuneCountInString(name) > 160 {
		return fmt.Errorf("%w: name is required and must be at most 160 characters", api.ErrInvalidChannel)
	}
	if channel.ConcurrencyLimit < 0 {
		return fmt.Errorf("%w: concurrency limit cannot be negative", api.ErrInvalidChannel)
	}
	if err := validateBaseURL(channel.BaseURL, t.allowInsecure, t.allowPrivate); err != nil {
		return err
	}
	return t.ValidateProxy(channel.ProxyURL)
}

func validateBaseURL(raw string, allowInsecure, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("%w: base URL is required", api.ErrUnsafeURL)
	}
	u, err := outbound.CheckURL(raw, outbound.Policy{AllowInsecure: allowInsecure, AllowPrivate: allowPrivate})
	if err != nil {
		if allowPrivate {
			return fmt.Errorf("%w: base URL must be an allowed http(s) URL", api.ErrUnsafeURL)
		}
		return fmt.Errorf("%w: base URL must be an allowed http(s) URL with a public host", api.ErrUnsafeURL)
	}
	if u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("%w: base URL must have a host and no userinfo, query or fragment", api.ErrUnsafeURL)
	}
	return nil
}

// ValidateProxy checks syntax and the optional explicit host allowlist.
func (t *T) ValidateProxy(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	// Proxies are explicit operator wiring; http proxies stay allowed, but the
	// shared outbound guard still refuses credentials and non-public literal IPs.
	u, err := outbound.CheckURL(raw, outbound.Policy{AllowInsecure: true})
	if err != nil {
		return fmt.Errorf("%w: malformed proxy URL", api.ErrUnsafeProxy)
	}
	if u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("%w: malformed proxy URL", api.ErrUnsafeProxy)
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("%w: proxy URL cannot carry a path", api.ErrUnsafeProxy)
	}
	if u.Port() == "" {
		return fmt.Errorf("%w: proxy URL needs an explicit port", api.ErrUnsafeProxy)
	}
	if len(t.proxyHosts) > 0 && !t.proxyHosts[strings.ToLower(u.Hostname())] {
		return fmt.Errorf("%w: proxy host %q is not whitelisted", api.ErrUnsafeProxy, u.Hostname())
	}
	return nil
}

// Display destroys secrets and free-form headers.
func (t *T) Display(channel api.ChannelWrite) api.Channel {
	return api.Channel{
		ID: channel.ID, UserID: channel.UserID, Scope: channel.Scope, Enabled: channel.Enabled,
		Name: channel.Name, SortOrder: channel.SortOrder, BaseURL: channel.BaseURL,
		APIFormat: channel.APIFormat, ConcurrencyLimit: channel.ConcurrencyLimit,
		ProxyURL: channel.ProxyURL, ModelsJSON: channel.ModelsJSON,
		RetiredModelsJSON: channel.RetiredModelsJSON, CatalogProviderID: channel.CatalogProviderID,
		CreatedAt: channel.CreatedAt, UpdatedAt: channel.UpdatedAt,
	}
}
