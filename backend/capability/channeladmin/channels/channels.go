// axis: channeladmin.channels | root: T

package channels

import (
	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/channels/internal"
)

// Deps configures URL validation. The zero value is the production policy:
// HTTPS only and no proxy host allowlist (any syntactically safe proxy host).
type Deps struct {
	AllowInsecure     bool
	AllowedProxyHosts []string
}

// T validates channel writes and produces redacted display snapshots.
type T struct {
	inner *internal.T
}

// New freezes the URL policy.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{AllowInsecure: deps.AllowInsecure, AllowedProxyHosts: deps.AllowedProxyHosts})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Validate rejects anything outside the system scope, unsafe URLs and bad names.
func (t *T) Validate(channel api.ChannelWrite) error { return t.inner.Validate(channel) }

// ValidateProxy enforces the explicit proxy whitelist.
func (t *T) ValidateProxy(raw string) error { return t.inner.ValidateProxy(raw) }

// Display projects a write row onto the secret-free display DTO.
func (t *T) Display(channel api.ChannelWrite) api.Channel { return t.inner.Display(channel) }
