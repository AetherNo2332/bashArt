// Package payment is the top-up checkout, provider callback accounting and
// T+1 reconciliation capability. Module holds one immutable checkout facade and
// implements api.Pay and api.Maintenance by forwarding, so a use case never
// reaches an internal subpackage directly.
package payment

import (
	"context"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/channels"
	"bashart/backend/capability/payment/checkout"
	"bashart/backend/capability/payment/manifest"
	"bashart/backend/capability/payment/manifests"
	records "bashart/backend/capability/payment/records"
	"bashart/backend/capability/payment/refund"
	"bashart/backend/capability/payment/settings"
)

// Module is the payment aggregate. It implements api.Pay, api.Maintenance,
// api.PaymentAdminRead, api.AdminWrite, api.AdminExport and the channel management
// contracts; the write/accounting path (including the audited administrator
// writes) is the checkout facade, the administrator read path is the records
// facade, and the configuration plane is the channels + settings facades.
type Module struct {
	checkout *checkout.T
	records  *records.T
	channels *channels.T
	settings *settings.T
	refund   *refund.T
}

// Compile-time alignment: the module root is the single implementation of the
// public contracts.
var (
	_ api.Pay               = (*Module)(nil)
	_ api.Maintenance       = (*Module)(nil)
	_ api.PaymentAdminRead  = (*Module)(nil)
	_ api.AdminWrite        = (*Module)(nil)
	_ api.AdminExport       = (*Module)(nil)
	_ api.AdminChannelRead  = (*Module)(nil)
	_ api.AdminChannelWrite = (*Module)(nil)
	_ api.AdminProductWrite = (*Module)(nil)
	_ api.PrincipalReader   = (*Module)(nil)
)

// New is the only constructor of the payment capability. It wires the api.Deps
// ports onto the checkout, records, channels and settings facades' local narrow
// interfaces, and derives the channel catalog from the installed manifests.
func New(deps api.Deps) (*Module, error) {
	catalog, err := channelCatalog()
	if err != nil {
		return nil, err
	}
	ch, err := channels.New(channels.Deps{
		Catalog:       catalog,
		Configs:       deps.ChannelConfigs,
		Prober:        deps.Prober,
		Shop:          deps.ShopProductWrite,
		Audit:         deps.Audit,
		Now:           deps.Now,
		NewID:         deps.NewID,
		CredentialKey: deps.CredentialKey,
	})
	if err != nil {
		return nil, err
	}
	set, err := settings.New(settings.Deps{
		Store: deps.ChannelConfigs,
		Audit: deps.Audit,
		Now:   deps.Now,
		NewID: deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	t, err := checkout.New(checkout.Deps{
		Payments:     deps.Payments,
		Shop:         deps.Shop,
		Gateway:      deps.Gateway,
		Patrol:       deps.Patrol,
		Creditor:     deps.Creditor,
		Commissions:  deps.Commissions,
		StorageGrant: deps.StorageGrant,
		Audit:        deps.Audit,
		Now:          deps.Now,
		NewID:        deps.NewID,
		Provider:     deps.Provider,
	})
	if err != nil {
		return nil, err
	}
	rf, err := refund.New(refund.Deps{
		Orders:    deps.Payments,
		Shop:      deps.Shop,
		Reclaimer: deps.StorageGrantReclaimer,
		Reverser:  deps.Reverser,
		Audit:     deps.Audit,
		Now:       deps.Now,
		NewID:     deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	reads, err := records.New(records.Deps{Queries: deps.Payments, Products: deps.Shop})
	if err != nil {
		return nil, err
	}
	return &Module{checkout: t, records: reads, channels: ch, settings: set, refund: rf}, nil
}

// channelCatalog is the single derivation of channel metadata: it parses the
// installed manifests (the generated Documents set) into the catalog DTOs the
// capability consumes. Field declarations, payment methods and capabilities
// all come from the manifests, never a hand-written second list.
func channelCatalog() ([]api.ChannelCatalogView, error) {
	docs := manifests.Documents()
	out := make([]api.ChannelCatalogView, 0, len(docs))
	for _, doc := range docs {
		parsed, err := manifest.New(manifest.Deps{Data: doc})
		if err != nil {
			return nil, api.ErrInvalidRequest
		}
		out = append(out, projectCatalog(parsed))
	}
	return out, nil
}

func projectCatalog(parsed *manifest.T) api.ChannelCatalogView {
	fields := make([]api.ChannelConfigField, 0, len(parsed.Fields()))
	for _, f := range parsed.Fields() {
		fields = append(fields, api.ChannelConfigField{
			Name: f.Name, Type: f.Type, Secret: f.Secret, Required: f.Required,
			Default: f.Default, Options: append([]string(nil), f.Options...),
		})
	}
	byVersion := make(map[string]api.ChannelCapabilities, len(parsed.CapabilitiesByVersion()))
	for version, caps := range parsed.CapabilitiesByVersion() {
		byVersion[version] = api.ChannelCapabilities{
			QueryOrder: caps.QueryOrder, CloseOrder: caps.CloseOrder, TradeBill: caps.TradeBill,
		}
	}
	base := parsed.Capabilities()
	policy := parsed.ExpiryPolicy()
	return api.ChannelCatalogView{
		ID: parsed.ID(), Label: parsed.Label(), Icon: parsed.Icon(),
		CheckoutMode: parsed.CheckoutMode(), CheckoutModeOptions: parsed.CheckoutModeOptions(),
		Capabilities: api.ChannelCapabilities{
			QueryOrder: base.QueryOrder, CloseOrder: base.CloseOrder, TradeBill: base.TradeBill,
		},
		CapabilitiesByVersion: byVersion,
		SettlementCurrencies:  parsed.SettlementCurrencies(),
		IdentityFields:        parsed.IdentityFields(),
		ExpiryPolicy: api.ChannelExpiryPolicy{
			DefaultMinutes: policy.DefaultMinutes, MinMinutes: policy.MinMinutes, MaxMinutes: policy.MaxMinutes,
		},
		Fields: fields, PaymentMethods: parsed.PaymentMethods(), MethodsField: parsed.MethodsField(),
	}
}

// CreateOrder starts one top-up checkout.
func (m *Module) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	return m.checkout.CreateOrder(ctx, userID, productID, idempotencyKey)
}

// HandleNotify credits a paid top-up exactly once. A retryable failure is also
// recorded in the durable notification inbox (or the existing row for the
// same event is updated), so the maintenance retry can replay the callback
// without the provider sending it again.
func (m *Module) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	return m.checkout.HandleNotify(ctx, notification)
}

// Reconcile runs the T+1 comparison of one day.
func (m *Module) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	return m.checkout.Reconcile(ctx, day)
}

// RetryPaymentNotifications replays the failed provider callbacks that are due
// at now, at most limit rows.
func (m *Module) RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error) {
	return m.checkout.RetryPaymentNotifications(ctx, now, limit)
}

// CloseExpiredOrders closes unpaid top-up checkouts older than the payment
// window and returns their reserved stock. It returns the number closed.
func (m *Module) CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error) {
	return m.checkout.CloseExpiredOrders(ctx, now, limit)
}

// ListOrders returns one page of payment orders for the administrator read.
func (m *Module) ListOrders(ctx context.Context, query api.PaymentOrderQuery) (api.PaymentOrderPage, error) {
	return m.records.ListOrders(ctx, query)
}

// ListReconciliations returns one page of reconciliation runs.
func (m *Module) ListReconciliations(ctx context.Context, query api.ReconciliationQuery) (api.ReconciliationPage, error) {
	return m.records.ListReconciliations(ctx, query)
}

// ListReconciliationItems returns one page of the item rows of one run.
func (m *Module) ListReconciliationItems(ctx context.Context, query api.ReconciliationItemQuery) (api.ReconciliationItemPage, error) {
	return m.records.ListReconciliationItems(ctx, query)
}

// ListProducts returns one page of the stored top-up product catalogue.
func (m *Module) ListProducts(ctx context.Context, query api.ProductQuery) (api.ProductPage, error) {
	return m.records.ListProducts(ctx, query)
}

// ExportOrdersCSV renders the matching payment orders as CSV for export.
func (m *Module) ExportOrdersCSV(ctx context.Context, query api.PaymentOrderQuery) ([]byte, error) {
	return m.records.ExportOrdersCSV(ctx, query)
}

// ExportReconciliationsCSV renders the matching reconciliation runs as CSV.
func (m *Module) ExportReconciliationsCSV(ctx context.Context, query api.ReconciliationQuery) ([]byte, error) {
	return m.records.ExportReconciliationsCSV(ctx, query)
}

// ExportReconciliationItemsCSV renders the matching reconciliation item rows as CSV.
func (m *Module) ExportReconciliationItemsCSV(ctx context.Context, query api.ReconciliationItemQuery) ([]byte, error) {
	return m.records.ExportReconciliationItemsCSV(ctx, query)
}

// RunReconciliation is the audited administrator reconciliation of one day.
func (m *Module) RunReconciliation(ctx context.Context, actorUserID, day, provider string) (api.ReconcileReport, error) {
	return m.checkout.AdminRunReconciliation(ctx, actorUserID, day, provider)
}

// QueryOrder asks the provider for one order's current state and applies the
// callback rules to what it reports.
func (m *Module) QueryOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	return m.checkout.AdminQueryOrder(ctx, actorUserID, orderID)
}

// CloseOrder closes one unpaid order after confirming its channel state.
func (m *Module) CloseOrder(ctx context.Context, actorUserID, orderID string) (api.PaymentOrder, error) {
	return m.checkout.AdminCloseOrder(ctx, actorUserID, orderID)
}

// RefundOrder reverses one fully paid order, reclaiming the storage entitlement
// of a storage product order.
func (m *Module) RefundOrder(ctx context.Context, actorUserID, orderID string, req api.RefundOrderRequest) (api.PaymentOrder, error) {
	return m.refund.RefundOrder(ctx, actorUserID, orderID, req)
}

// ListChannelCatalog returns the manifest-derived channel declarations.
func (m *Module) ListChannelCatalog(ctx context.Context) ([]api.ChannelCatalogView, error) {
	return m.channels.ListChannelCatalog(ctx)
}

// ListChannelConfigs returns every channel's masked current configuration.
func (m *Module) ListChannelConfigs(ctx context.Context) ([]api.ChannelConfigView, error) {
	return m.channels.ListChannelConfigs(ctx)
}

// GetChannelConfig returns one channel's masked configuration.
func (m *Module) GetChannelConfig(ctx context.Context, channelID string) (api.ChannelConfigView, error) {
	return m.channels.GetChannelConfig(ctx, channelID)
}

// GetPaymentSettings returns the singleton currency/rate settings.
func (m *Module) GetPaymentSettings(ctx context.Context) (api.PaymentSettings, error) {
	return m.settings.GetPaymentSettings(ctx)
}

// SaveChannelConfig persists a new immutable, masked channel configuration.
func (m *Module) SaveChannelConfig(ctx context.Context, actorUserID, channelID string, w api.ChannelConfigWrite) (api.ChannelConfigView, error) {
	return m.channels.SaveChannelConfig(ctx, actorUserID, channelID, w)
}

// EnableChannel flips a channel's enabled flag in a new version.
func (m *Module) EnableChannel(ctx context.Context, actorUserID, channelID string, enabled bool) (api.ChannelConfigView, error) {
	return m.channels.EnableChannel(ctx, actorUserID, channelID, enabled)
}

// ProbeChannel tests one channel's wiring through the injected prober.
func (m *Module) ProbeChannel(ctx context.Context, actorUserID, channelID string) (api.ChannelProbeResult, error) {
	return m.channels.ProbeChannel(ctx, actorUserID, channelID)
}

// UpdatePaymentSettings validates and stores the singleton settings.
func (m *Module) UpdatePaymentSettings(ctx context.Context, actorUserID string, w api.PaymentSettingsWrite) (api.PaymentSettings, error) {
	return m.settings.UpdatePaymentSettings(ctx, actorUserID, w)
}

// CreateProduct stores a new top-up product.
func (m *Module) CreateProduct(ctx context.Context, actorUserID string, p api.Product) (api.Product, error) {
	return m.channels.CreateProduct(ctx, actorUserID, p)
}

// UpdateProduct replaces an existing top-up product.
func (m *Module) UpdateProduct(ctx context.Context, actorUserID string, p api.Product) (api.Product, error) {
	return m.channels.UpdateProduct(ctx, actorUserID, p)
}

// ActivateProduct flips a product's on-sale flag.
func (m *Module) ActivateProduct(ctx context.Context, actorUserID, id string, active bool) (api.Product, error) {
	return m.channels.ActivateProduct(ctx, actorUserID, id, active)
}

// OrderPrincipalByUserIDs aggregates the collected principal of paid orders,
// grouped by buyer, for the affiliate marketing projection.
func (m *Module) OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error) {
	return m.records.OrderPrincipalByUserIDs(ctx, userIDs)
}

// OrderPrincipalByIDs returns the collected principal of paid orders keyed by
// order id, for the affiliate marketing projection.
func (m *Module) OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error) {
	return m.records.OrderPrincipalByIDs(ctx, orderIDs)
}
