// axis: payment.channels | root: T

// Package channels manages the channel-configuration management plane: the
// manifest-derived catalog, immutable masked configuration versions, enable
// flips, connection probes and the administrator product writes. It declares
// its own narrow ports; the module root wires the api.Deps ports onto them and
// derives the catalog from the installed manifests (sibling packages stay out
// of this facade and its internal/ tree per G5).
package channels

import (
	"context"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/channels/internal"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/tx"
)

// configs is the channel-configuration persistence seam. Methods mirror the
// api.ChannelConfigs port without naming it; the module root wires the store
// onto this local interface.
type configs interface {
	List(ctx context.Context) ([]api.ChannelConfigRecord, error)
	Get(ctx context.Context, channelID string) (api.ChannelConfigRecord, error)
	Save(ctx context.Context, record api.ChannelConfigRecord) (api.ChannelConfigRecord, error)
	SaveThen(ctx context.Context, record api.ChannelConfigRecord, then func(tx.Tx) error) (api.ChannelConfigRecord, error)
	GetSettings(ctx context.Context) (api.PaymentSettings, error)
	SaveSettings(ctx context.Context, settings api.PaymentSettings) (api.PaymentSettings, error)
	SaveSettingsThen(ctx context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error)
}

// prober is the connection-test seam. A nil port fails closed in ProbeChannel.
type prober interface {
	Probe(ctx context.Context, channelID string, config map[string]string) (api.ChannelProbeResult, error)
}

// shopWrite is the administrator product-write seam. Methods mirror the
// api.ShopProductWrite port without naming it.
type shopWrite interface {
	CreateProduct(ctx context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error)
	UpdateProduct(ctx context.Context, product api.Product, then func(tx.Tx) error) (api.Product, error)
	ActivateProduct(ctx context.Context, id string, active bool, then func(tx.Tx) error) (api.Product, error)
}

// Deps is the channels facade's dependency statement. Catalog is derived from
// the installed manifests by the module root; the facade keeps no second,
// hand-written channel list. CredentialKey is the 32-byte AES-256 key used for
// secret fields.
type Deps struct {
	Catalog       []api.ChannelCatalogView
	Configs       configs
	Prober        prober
	Shop          shopWrite
	Audit         auditmodel.Sink
	Now           func() time.Time
	NewID         func() (string, error)
	CredentialKey []byte
}

// T is the channels facade. It holds no state beyond the immutable Deps.
type T struct {
	catalog       []api.ChannelCatalogView
	configs       configs
	prober        prober
	shop          shopWrite
	audit         auditmodel.Sink
	now           func() time.Time
	newID         func() (string, error)
	credentialKey []byte
}

// New validates the ports and freezes them. It fails closed on a missing
// store, audit sink, clock, id generator, catalog or a wrong-sized key rather
// than storing a channel secret under a weak key or leaving a write unaudited.
func New(deps Deps) (*T, error) {
	if deps.Configs == nil || deps.Shop == nil || deps.Audit == nil || deps.Now == nil || deps.NewID == nil {
		return nil, api.ErrInvalidRequest
	}
	if len(deps.CredentialKey) != credential.KeySize {
		return nil, api.ErrInvalidRequest
	}
	if len(deps.Catalog) == 0 {
		return nil, api.ErrInvalidRequest
	}
	return &T{
		catalog:       cloneCatalog(deps.Catalog),
		configs:       deps.Configs,
		prober:        deps.Prober,
		shop:          deps.Shop,
		audit:         deps.Audit,
		now:           deps.Now,
		newID:         deps.NewID,
		credentialKey: deps.CredentialKey,
	}, nil
}

func cloneCatalog(catalog []api.ChannelCatalogView) []api.ChannelCatalogView {
	out := make([]api.ChannelCatalogView, len(catalog))
	copy(out, catalog)
	return out
}

// ListChannelCatalog returns a copy of the manifest-derived catalog.
func (t *T) ListChannelCatalog(ctx context.Context) ([]api.ChannelCatalogView, error) {
	return cloneCatalog(t.catalog), nil
}

// ListChannelConfigs returns the masked current configuration of every channel
// that has a persisted version. A stored channel absent from the catalog is
// skipped: the catalog is the only source of field declarations.
func (t *T) ListChannelConfigs(ctx context.Context) ([]api.ChannelConfigView, error) {
	records, err := t.configs.List(ctx)
	if err != nil {
		return nil, internal.StoreError(err)
	}
	views := make([]api.ChannelConfigView, 0, len(records))
	for _, record := range records {
		entry, ok := t.catalogByID(record.ChannelID)
		if !ok {
			continue
		}
		cipherValues, err := internal.DecodeCipher(record.ConfigCipher)
		if err != nil {
			return nil, err
		}
		views = append(views, internal.MaskView(entry, record, cipherValues))
	}
	return views, nil
}

// GetChannelConfig returns one channel's masked configuration. An unknown
// channel is ErrChannelNotFound, never a zero view that looks configured.
func (t *T) GetChannelConfig(ctx context.Context, channelID string) (api.ChannelConfigView, error) {
	entry, err := internal.FindCatalog(t.catalog, channelID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	record, err := t.configs.Get(ctx, entry.ID)
	if err != nil {
		return api.ChannelConfigView{}, internal.StoreError(err)
	}
	if record.ChannelID == "" {
		return api.ChannelConfigView{}, internal.ChannelNotFound("channel %s has no configuration", entry.ID)
	}
	cipherValues, err := internal.DecodeCipher(record.ConfigCipher)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	return internal.MaskView(entry, record, cipherValues), nil
}

// SaveChannelConfig persists a new immutable configuration version. The secret
// fields are sealed with a per-field association, the effective expiry is
// checked against the manifest policy, and a required field set is enforced
// before an enable can be written. The audit entry rides the same transaction
// as the new version row.
func (t *T) SaveChannelConfig(ctx context.Context, actorUserID, channelID string, w api.ChannelConfigWrite) (api.ChannelConfigView, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	entry, err := internal.FindCatalog(t.catalog, channelID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	if err := internal.ValidateValues(entry, w.Values); err != nil {
		return api.ChannelConfigView{}, err
	}
	current, err := t.configs.Get(ctx, entry.ID)
	if err != nil {
		return api.ChannelConfigView{}, internal.StoreError(err)
	}
	oldValues := map[string]string{}
	if current.ChannelID != "" {
		oldValues, err = internal.DecodeValues(t.credentialKey, entry.ID, entry.Fields, current.ConfigCipher)
		if err != nil {
			return api.ChannelConfigView{}, err
		}
	}
	merged := internal.MergeValues(entry, oldValues, w.Values)
	if err := internal.CheckRequired(entry, merged); err != nil {
		return api.ChannelConfigView{}, err
	}
	closeMinutes, err := internal.EffectiveCloseMinutes(entry.ExpiryPolicy, w.CloseAfterMinutes)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	cipher, digest, err := internal.SealValues(t.credentialKey, entry.ID, entry.Fields, merged)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	record := api.ChannelConfigRecord{
		ChannelID:         entry.ID,
		Version:           current.Version + 1,
		Enabled:           w.Enabled,
		CloseAfterMinutes: closeMinutes,
		ConfigCipher:      cipher,
		ConfigDigest:      digest,
		UpdatedAt:         t.now().UTC(),
		UpdatedBy:         actor,
	}
	auditEntry, err := internal.Entry(actor, internal.ActionChannelConfigSave, internal.TargetTypeChannelConfig,
		entry.ID, "admin saved channel config version", map[string]string{
			"channel":    entry.ID,
			"version":    strconv.Itoa(record.Version),
			"enabled":    boolText(record.Enabled),
			"close_mins": strconv.Itoa(closeMinutes),
			"digest":     digest,
		}, t.now(), t.newID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	stored, err := t.configs.SaveThen(ctx, record, t.auditThen(ctx, auditEntry))
	if err != nil {
		return api.ChannelConfigView{}, internal.StoreError(err)
	}
	cipherValues, err := internal.DecodeCipher(stored.ConfigCipher)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	return internal.MaskView(entry, stored, cipherValues), nil
}

// EnableChannel flips a channel's enabled flag in a new immutable version.
// Enabling a channel whose required fields are not configured is refused
// (fail-closed), and the expiry is re-checked against the manifest policy.
func (t *T) EnableChannel(ctx context.Context, actorUserID, channelID string, enabled bool) (api.ChannelConfigView, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	entry, err := internal.FindCatalog(t.catalog, channelID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	current, err := t.configs.Get(ctx, entry.ID)
	if err != nil {
		return api.ChannelConfigView{}, internal.StoreError(err)
	}
	if current.ChannelID == "" {
		return api.ChannelConfigView{}, internal.ChannelNotFound("channel %s has no configuration", entry.ID)
	}
	values, err := internal.DecodeValues(t.credentialKey, entry.ID, entry.Fields, current.ConfigCipher)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	if enabled {
		if err := internal.CheckRequired(entry, values); err != nil {
			return api.ChannelConfigView{}, err
		}
	}
	closeMinutes, err := internal.EffectiveCloseMinutes(entry.ExpiryPolicy, current.CloseAfterMinutes)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	next := current
	next.Version = current.Version + 1
	next.Enabled = enabled
	next.CloseAfterMinutes = closeMinutes
	next.UpdatedAt = t.now().UTC()
	next.UpdatedBy = actor
	auditEntry, err := internal.Entry(actor, internal.ActionChannelEnable, internal.TargetTypeChannelConfig,
		entry.ID, "admin flipped channel enabled flag", map[string]string{
			"channel": entry.ID,
			"version": strconv.Itoa(next.Version),
			"enabled": boolText(enabled),
		}, t.now(), t.newID)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	stored, err := t.configs.SaveThen(ctx, next, t.auditThen(ctx, auditEntry))
	if err != nil {
		return api.ChannelConfigView{}, internal.StoreError(err)
	}
	cipherValues, err := internal.DecodeCipher(stored.ConfigCipher)
	if err != nil {
		return api.ChannelConfigView{}, err
	}
	return internal.MaskView(entry, stored, cipherValues), nil
}

// ProbeChannel opens one channel's stored config and asks the injected prober
// to test the wiring. It never changes stored state. A nil prober fails closed:
// a channel is never reported healthy without a real connection test.
func (t *T) ProbeChannel(ctx context.Context, actorUserID, channelID string) (api.ChannelProbeResult, error) {
	if _, err := internal.ValidateActor(actorUserID); err != nil {
		return api.ChannelProbeResult{}, err
	}
	entry, err := internal.FindCatalog(t.catalog, channelID)
	if err != nil {
		return api.ChannelProbeResult{}, err
	}
	if t.prober == nil {
		return api.ChannelProbeResult{}, api.ErrGatewayUnavailable
	}
	current, err := t.configs.Get(ctx, entry.ID)
	if err != nil {
		return api.ChannelProbeResult{}, internal.StoreError(err)
	}
	if current.ChannelID == "" {
		return api.ChannelProbeResult{}, internal.ChannelNotFound("channel %s has no configuration", entry.ID)
	}
	values, err := internal.DecodeValues(t.credentialKey, entry.ID, entry.Fields, current.ConfigCipher)
	if err != nil {
		return api.ChannelProbeResult{}, err
	}
	result, err := t.prober.Probe(ctx, entry.ID, values)
	if err != nil {
		return api.ChannelProbeResult{}, internal.StoreError(err)
	}
	return result, nil
}

// CreateProduct validates a new product, mints its identity and stores it with
// an audited governance entry in the same transaction.
func (t *T) CreateProduct(ctx context.Context, actorUserID string, p api.Product) (api.Product, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.Product{}, err
	}
	normalizeProductDuration(&p)
	if err := internal.ValidateProduct(p, true); err != nil {
		return api.Product{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.Product{}, err
	}
	p.ID = id
	auditEntry, err := internal.Entry(actor, internal.ActionProductCreate, internal.TargetTypeProduct, id,
		"admin created a top-up product", productMetadata(p), t.now(), t.newID)
	if err != nil {
		return api.Product{}, err
	}
	stored, err := t.shop.CreateProduct(ctx, p, t.auditThen(ctx, auditEntry))
	if err != nil {
		return api.Product{}, internal.StoreError(err)
	}
	return stored, nil
}

// UpdateProduct validates and replaces an existing product, with an audited
// governance entry in the same transaction.
func (t *T) UpdateProduct(ctx context.Context, actorUserID string, p api.Product) (api.Product, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.Product{}, err
	}
	normalizeProductDuration(&p)
	if err := internal.ValidateProduct(p, false); err != nil {
		return api.Product{}, err
	}
	auditEntry, err := internal.Entry(actor, internal.ActionProductUpdate, internal.TargetTypeProduct, p.ID,
		"admin updated a top-up product", productMetadata(p), t.now(), t.newID)
	if err != nil {
		return api.Product{}, err
	}
	stored, err := t.shop.UpdateProduct(ctx, p, t.auditThen(ctx, auditEntry))
	if err != nil {
		return api.Product{}, internal.StoreError(err)
	}
	return stored, nil
}

// ActivateProduct flips only a product's on-sale flag, audited in the same
// transaction. An empty id is refused before any store call.
func (t *T) ActivateProduct(ctx context.Context, actorUserID, id string, active bool) (api.Product, error) {
	actor, err := internal.ValidateActor(actorUserID)
	if err != nil {
		return api.Product{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return api.Product{}, internal.ConfigInvalid("product id is required")
	}
	auditEntry, err := internal.Entry(actor, internal.ActionProductActive, internal.TargetTypeProduct, id,
		"admin flipped a top-up product active flag", map[string]string{
			"product_id": id,
			"active":     boolText(active),
		}, t.now(), t.newID)
	if err != nil {
		return api.Product{}, err
	}
	stored, err := t.shop.ActivateProduct(ctx, id, active, t.auditThen(ctx, auditEntry))
	if err != nil {
		return api.Product{}, internal.StoreError(err)
	}
	return stored, nil
}

func (t *T) catalogByID(channelID string) (api.ChannelCatalogView, bool) {
	for _, entry := range t.catalog {
		if entry.ID == channelID {
			return entry, true
		}
	}
	return api.ChannelCatalogView{}, false
}

func (t *T) auditThen(ctx context.Context, entry auditmodel.Entry) func(tx.Tx) error {
	return func(txn tx.Tx) error { return t.audit.AppendTx(ctx, txn, entry) }
}

func productMetadata(p api.Product) map[string]string {
	return map[string]string{
		"product_id": p.ID,
		"name":       p.Name,
		"kind":       p.Kind,
		"currency":   p.Currency,
		"price":      strconv.FormatInt(p.PriceCents, 10),
	}
}

// normalizeProductDuration fills the legacy empty duration mode with the days
// shape, so a stored row and its read DTO carry the explicit mode.
func normalizeProductDuration(p *api.Product) {
	p.DurationMode = strings.TrimSpace(p.DurationMode)
	if p.DurationMode == "" {
		p.DurationMode = api.DurationModeDays
	}
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
