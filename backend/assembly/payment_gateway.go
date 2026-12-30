package assembly

// This file is the integration edge between the payment capability's
// Gateway/ChannelProber ports and the five in-process provider adapters under
// assembly/paymentproviders/. Every channel id and every secret field name is
// derived from the installed manifests at construction time; the only
// hand-written channel identifiers are the adapter packages' own Provider
// constants used as compile-time dispatch keys. No package-level mutable
// state: the catalog, the factories and the decrypt key are all struct fields
// injected through NewPaymentRouting (G4).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"bashart/backend/assembly/paymentproviders/alipay"
	"bashart/backend/assembly/paymentproviders/common"
	providerconfig "bashart/backend/assembly/paymentproviders/config"
	"bashart/backend/assembly/paymentproviders/epay"
	"bashart/backend/assembly/paymentproviders/wechat"
	"bashart/backend/assembly/paymentproviders/xunhupay"
	"bashart/backend/assembly/paymentproviders/zhifufm"
	paymentapi "bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/manifest"
	"bashart/backend/capability/payment/manifests"
	"bashart/backend/foundation/credential"
)

// gatewayFactory mints one channel adapter from its decrypted credentials.
type gatewayFactory func(providerconfig.Deps) (paymentapi.Gateway, error)

// channelMeta is one manifest-derived channel declaration: the set of secret
// field names (whose stored values are sealed tokens) and the adapter factory.
type channelMeta struct {
	secret  map[string]bool
	factory gatewayFactory
}

// RoutingDeps is the complete dependency statement of the payment routing
// gateway and its connection prober. Configs and a 32-byte CredentialKey are
// required; Now and HTTPClient are optional (adapters fall back to their own
// defaults).
type RoutingDeps struct {
	Configs       paymentapi.ChannelConfigs
	CredentialKey []byte
	Now           func() time.Time
	HTTPClient    *http.Client
}

// routingGateway dispatches Open/Parse/Query by the Provider carried on the
// order or notification, and aggregates Settlements across all configured
// channels. Any unknown channel, missing configuration, decryption failure or
// adapter construction failure fails closed with api.ErrGatewayUnavailable;
// no sealed token and no invented "paid"/"closed" state ever reaches a caller.
type routingGateway struct {
	configs       paymentapi.ChannelConfigs
	credentialKey []byte
	now           func() time.Time
	httpClient    *http.Client
	catalog       map[string]channelMeta
	order         []string
}

// routingProber validates credentials by constructing the channel adapter: a
// successful New means the required fields, key formats and gateway allowlist
// were accepted. It never opens a network connection and never reports a real
// upstream health check.
type routingProber struct {
	catalog    map[string]channelMeta
	now        func() time.Time
	httpClient *http.Client
}

var _ paymentapi.Gateway = (*routingGateway)(nil)
var _ paymentapi.ChannelProber = (*routingProber)(nil)

// NewPaymentRouting builds the routing gateway and the connection prober from
// one injected dependency statement. Both share the same manifest-derived
// catalog and adapter factory table, so the secret-field set and the channel
// list have exactly one derivation point.
func NewPaymentRouting(deps RoutingDeps) (paymentapi.Gateway, paymentapi.ChannelProber, error) {
	if deps.Configs == nil {
		return nil, nil, fmt.Errorf("assembly.payment.routing: ChannelConfigs is required")
	}
	if len(deps.CredentialKey) != credential.KeySize {
		return nil, nil, fmt.Errorf("assembly.payment.routing: CredentialKey must be %d bytes", credential.KeySize)
	}
	catalog, order, err := loadChannelCatalog()
	if err != nil {
		return nil, nil, err
	}
	gateway := &routingGateway{
		configs:       deps.Configs,
		credentialKey: deps.CredentialKey,
		now:           deps.Now,
		httpClient:    deps.HTTPClient,
		catalog:       catalog,
		order:         order,
	}
	prober := &routingProber{
		catalog:    catalog,
		now:        deps.Now,
		httpClient: deps.HTTPClient,
	}
	return gateway, prober, nil
}

// loadChannelCatalog parses the generated manifests into the channel-id ->
// metadata map. The secret field set comes from manifest.Fields(); the factory
// is selected by the adapter's own Provider constant. The returned order is
// the manifests' byte-stable order so Settlements aggregation is deterministic.
func loadChannelCatalog() (map[string]channelMeta, []string, error) {
	docs := manifests.Documents()
	factories := map[string]gatewayFactory{
		alipay.Provider:   alipay.New,
		wechat.Provider:   wechat.New,
		xunhupay.Provider: xunhupay.New,
		zhifufm.Provider:  zhifufm.New,
		epay.Provider:     epay.New,
	}
	catalog := make(map[string]channelMeta, len(docs))
	order := make([]string, 0, len(docs))
	for _, doc := range docs {
		parsed, err := manifest.New(manifest.Deps{Data: doc})
		if err != nil {
			return nil, nil, fmt.Errorf("assembly.payment.routing: parse manifest: %w", err)
		}
		id := parsed.ID()
		factory, ok := factories[id]
		if !ok {
			return nil, nil, fmt.Errorf("assembly.payment.routing: no adapter for channel %q", id)
		}
		if _, duplicate := catalog[id]; duplicate {
			return nil, nil, fmt.Errorf("assembly.payment.routing: duplicate channel %q", id)
		}
		secret := make(map[string]bool)
		for _, field := range parsed.Fields() {
			if field.Secret {
				secret[field.Name] = true
			}
		}
		catalog[id] = channelMeta{secret: secret, factory: factory}
		order = append(order, id)
	}
	return catalog, order, nil
}

// decryptConfig opens the stored cipher map with the same per-(channel,field)
// association the capability uses when sealing. Non-secret values pass through
// verbatim. A malformed JSON body, a bad token or a missing key all fail closed.
func (g *routingGateway) decryptConfig(channelID string, meta channelMeta, cipher string) (map[string]string, error) {
	stored := map[string]string{}
	if cipher != "" {
		if err := json.Unmarshal([]byte(cipher), &stored); err != nil || stored == nil {
			return nil, paymentapi.ErrGatewayUnavailable
		}
	}
	values := make(map[string]string, len(stored))
	for name, value := range stored {
		values[name] = value
	}
	for field := range meta.secret {
		token := values[field]
		if token == "" {
			continue
		}
		plain, err := credential.Open(g.credentialKey, channelID+"."+field, token)
		if err != nil {
			return nil, paymentapi.ErrGatewayUnavailable
		}
		values[field] = plain
	}
	return values, nil
}

// resolve loads the newest stored configuration of one channel, decrypts its
// secrets and builds a fresh adapter. Every failure is classified as
// ErrGatewayUnavailable so callers cannot mistake an unavailable channel for
// "not paid" or a successful charge.
func (g *routingGateway) resolve(ctx context.Context, provider string) (paymentapi.Gateway, error) {
	meta, ok := g.catalog[provider]
	if !ok {
		return nil, paymentapi.ErrGatewayUnavailable
	}
	record, err := g.configs.Get(ctx, provider)
	if err != nil || record.ChannelID == "" {
		return nil, paymentapi.ErrGatewayUnavailable
	}
	credentials, err := g.decryptConfig(provider, meta, record.ConfigCipher)
	if err != nil {
		return nil, paymentapi.ErrGatewayUnavailable
	}
	adapter, err := meta.factory(providerconfig.Deps{
		Credentials: credentials,
		Now:         g.now,
		HTTPClient:  g.httpClient,
	})
	if err != nil || adapter == nil {
		return nil, paymentapi.ErrGatewayUnavailable
	}
	return adapter, nil
}

func (g *routingGateway) Open(ctx context.Context, order paymentapi.PaymentOrder) (string, string, error) {
	adapter, err := g.resolve(ctx, order.Provider)
	if err != nil {
		return "", "", err
	}
	return adapter.Open(ctx, order)
}

func (g *routingGateway) Parse(ctx context.Context, notification paymentapi.Notification) (paymentapi.Notification, error) {
	adapter, err := g.resolve(ctx, notification.Provider)
	if err != nil {
		return paymentapi.Notification{}, err
	}
	return adapter.Parse(ctx, notification)
}

func (g *routingGateway) Query(ctx context.Context, order paymentapi.PaymentOrder) (paymentapi.PaymentOrder, error) {
	adapter, err := g.resolve(ctx, order.Provider)
	if err != nil {
		return paymentapi.PaymentOrder{}, err
	}
	return adapter.Query(ctx, order)
}

// Close resolves the channel adapter and forwards the upstream cancel. An
// unknown channel, missing configuration, decryption failure or adapter
// construction failure fails closed with ErrGatewayUnavailable; unsupported
// operations and transport/upstream failures are classified by the adapter.
func (g *routingGateway) Close(ctx context.Context, order paymentapi.PaymentOrder) error {
	adapter, err := g.resolve(ctx, order.Provider)
	if err != nil {
		return err
	}
	return adapter.Close(ctx, order)
}

// Settlements pulls the trade bills of every configured channel and merges
// them in manifest order. A channel that does not offer a bill endpoint
// (common.ErrUnsupported) or that is not configured is skipped, not treated as
// a failure. Only when no channel produced a bill at all does the aggregate
// fail closed with ErrGatewayUnavailable.
func (g *routingGateway) Settlements(ctx context.Context, day string) ([]paymentapi.PaymentOrder, error) {
	var merged []paymentapi.PaymentOrder
	succeeded := false
	for _, channelID := range g.order {
		adapter, err := g.resolve(ctx, channelID)
		if err != nil {
			continue
		}
		rows, err := adapter.Settlements(ctx, day)
		if err != nil {
			// A channel without a bill endpoint (common.ErrUnsupported) and a
			// channel whose pull failed both contribute nothing; only the
			// all-failed case is an aggregate failure below.
			if errors.Is(err, common.ErrUnsupported) {
				continue
			}
			continue
		}
		succeeded = true
		merged = append(merged, rows...)
	}
	if !succeeded {
		return nil, paymentapi.ErrGatewayUnavailable
	}
	return merged, nil
}

// Probe accepts an already-decrypted config map (the capability opens the
// stored cipher before calling this port). It tests only that the adapter can
// be constructed from the credentials -- required fields, key formats and the
// gateway host allowlist are all validated by New -- and never contacts the
// provider. A rejection is reported as OK=false with a non-secret message, not
// as a transport error.
func (p *routingProber) Probe(_ context.Context, channelID string, config map[string]string) (paymentapi.ChannelProbeResult, error) {
	meta, ok := p.catalog[channelID]
	if !ok {
		return paymentapi.ChannelProbeResult{}, paymentapi.ErrGatewayUnavailable
	}
	adapter, err := meta.factory(providerconfig.Deps{
		Credentials: config,
		Now:         p.now,
		HTTPClient:  p.httpClient,
	})
	if err != nil || adapter == nil {
		message := "credentials rejected"
		if err != nil {
			message = err.Error()
		}
		return paymentapi.ChannelProbeResult{OK: false, Message: message}, nil
	}
	return paymentapi.ChannelProbeResult{OK: true, Message: "credentials accepted"}, nil
}
