package channels

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// memConfigs is a zero-IO in-memory ChannelConfigs fake: it keeps one record
// per channel (the newest version) and records every audited then callback.
type memConfigs struct {
	records  map[string]api.ChannelConfigRecord
	settings api.PaymentSettings
	audits   int
}

func newMemConfigs() *memConfigs {
	return &memConfigs{records: map[string]api.ChannelConfigRecord{}}
}

func (m *memConfigs) List(context.Context) ([]api.ChannelConfigRecord, error) {
	out := make([]api.ChannelConfigRecord, 0, len(m.records))
	for _, r := range m.records {
		out = append(out, r)
	}
	return out, nil
}

func (m *memConfigs) Get(_ context.Context, channelID string) (api.ChannelConfigRecord, error) {
	return m.records[channelID], nil
}

func runThen(then func(tx.Tx) error) error {
	if then == nil {
		return nil
	}
	return then(memoryTx{})
}

func (m *memConfigs) Save(_ context.Context, record api.ChannelConfigRecord) (api.ChannelConfigRecord, error) {
	return m.SaveThen(context.Background(), record, nil)
}

func (m *memConfigs) SaveThen(_ context.Context, record api.ChannelConfigRecord, then func(tx.Tx) error) (api.ChannelConfigRecord, error) {
	m.records[record.ChannelID] = record
	if err := runThen(then); err != nil {
		delete(m.records, record.ChannelID)
		return api.ChannelConfigRecord{}, err
	}
	m.audits++
	return record, nil
}

func (m *memConfigs) GetSettings(context.Context) (api.PaymentSettings, error) {
	return m.settings, nil
}

func (m *memConfigs) SaveSettings(_ context.Context, settings api.PaymentSettings) (api.PaymentSettings, error) {
	return m.SaveSettingsThen(context.Background(), settings, nil)
}

func (m *memConfigs) SaveSettingsThen(_ context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error) {
	m.settings = settings
	if err := runThen(then); err != nil {
		return api.PaymentSettings{}, err
	}
	return settings, nil
}

type memShop struct {
	products map[string]api.Product
}

func (m *memShop) CreateProduct(_ context.Context, p api.Product, then func(tx.Tx) error) (api.Product, error) {
	if m.products == nil {
		m.products = map[string]api.Product{}
	}
	m.products[p.ID] = p
	if err := runThen(then); err != nil {
		delete(m.products, p.ID)
		return api.Product{}, err
	}
	return p, nil
}

func (m *memShop) UpdateProduct(_ context.Context, p api.Product, then func(tx.Tx) error) (api.Product, error) {
	if _, ok := m.products[p.ID]; !ok {
		return api.Product{}, api.ErrNotFound
	}
	m.products[p.ID] = p
	if err := runThen(then); err != nil {
		return api.Product{}, err
	}
	return p, nil
}

func (m *memShop) ActivateProduct(_ context.Context, id string, active bool, then func(tx.Tx) error) (api.Product, error) {
	p, ok := m.products[id]
	if !ok {
		return api.Product{}, api.ErrNotFound
	}
	p.Active = active
	m.products[id] = p
	if err := runThen(then); err != nil {
		return api.Product{}, err
	}
	return p, nil
}

type memAudit struct {
	entries []auditmodel.Entry
	err     error
}

func (a *memAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, entry)
	return nil
}

type memProber struct {
	gotConfig map[string]string
	result    api.ChannelProbeResult
	err       error
	calls     int
}

func (p *memProber) Probe(_ context.Context, _ string, config map[string]string) (api.ChannelProbeResult, error) {
	p.calls++
	p.gotConfig = config
	return p.result, p.err
}

type memoryTx struct{}

func (memoryTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (memoryTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return emptyRows{}, nil
}

type emptyRows struct{}

func (emptyRows) Next() bool        { return false }
func (emptyRows) Scan(...any) error { return nil }
func (emptyRows) Err() error        { return nil }
func (emptyRows) Close() error      { return nil }

func testCatalog() []api.ChannelCatalogView {
	return []api.ChannelCatalogView{{
		ID:           "alipay-page-pay",
		ExpiryPolicy: api.ChannelExpiryPolicy{DefaultMinutes: 30, MinMinutes: 5, MaxMinutes: 1440},
		Fields: []api.ChannelConfigField{
			{Name: "appId", Type: "text", Required: true},
			{Name: "merchantPrivateKey", Type: "textarea", Secret: true, Required: true},
			{Name: "mode", Type: "select", Options: []string{"live", "sandbox"}},
		},
	}}
}

func fixedNow() time.Time { return time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) }

func newTestT(t *testing.T, prober prober) (*T, *memConfigs, *memShop, *memAudit) {
	t.Helper()
	configs := newMemConfigs()
	shop := &memShop{}
	audit := &memAudit{}
	seq := 0
	svc, err := New(Deps{
		Catalog: testCatalog(), Configs: configs, Prober: prober, Shop: shop, Audit: audit,
		Now: fixedNow, NewID: func() (string, error) {
			seq++
			return strings.Repeat("0", 8) + "-req-" + string(rune('a'+seq)), nil
		},
		CredentialKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return svc, configs, shop, audit
}

func TestNew_FailsClosedOnMissingDepsAndWeakKey(t *testing.T) {
	good := Deps{
		Catalog: testCatalog(), Configs: newMemConfigs(), Shop: &memShop{}, Audit: &memAudit{},
		Now: fixedNow, NewID: func() (string, error) { return "id", nil },
		CredentialKey: []byte("0123456789abcdef0123456789abcdef"),
	}
	if _, err := New(good); err != nil {
		t.Fatalf("good deps: %v", err)
	}
	bad := good
	bad.CredentialKey = nil
	if _, err := New(bad); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("nil key err = %v, want ErrInvalidRequest", err)
	}
	bad = good
	bad.CredentialKey = []byte("short")
	if _, err := New(bad); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("short key err = %v, want ErrInvalidRequest", err)
	}
	bad = good
	bad.Configs = nil
	if _, err := New(bad); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("nil configs err = %v, want ErrInvalidRequest", err)
	}
}

func TestSaveChannelConfig_VersionsAndMasksSecret(t *testing.T) {
	svc, configs, _, audit := newTestT(t, nil)
	ctx := context.Background()

	view, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", Enabled: false,
		Values: map[string]string{
			"appId": "app-1", "merchantPrivateKey": "super-secret", "mode": "live",
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if view.Version != 1 || view.Status != "disabled" {
		t.Fatalf("view = %+v, want version 1 disabled", view)
	}
	for _, field := range view.Fields {
		if field.Name == "merchantPrivateKey" {
			if field.Value != "" || !field.Configured {
				t.Fatalf("secret field leaked or unmarked: %+v", field)
			}
		}
		if field.Name == "appId" && field.Value != "app-1" {
			t.Fatalf("non-secret field = %+v", field)
		}
	}
	stored := configs.records["alipay-page-pay"]
	if strings.Contains(stored.ConfigCipher, "super-secret") {
		t.Fatalf("plaintext secret stored: %q", stored.ConfigCipher)
	}
	if stored.ConfigDigest == "" {
		t.Fatal("empty config digest")
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "payment.channel_config_save" {
		t.Fatalf("audit = %+v", audit.entries)
	}

	// A second save with an empty secret keeps the previous sealed value and
	// appends a new version; the digest stays stable because plaintext is equal.
	second, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", Enabled: true,
		Values: map[string]string{"appId": "app-1", "merchantPrivateKey": "", "mode": "live"},
	})
	if err != nil {
		t.Fatalf("second save: %v", err)
	}
	if second.Version != 2 || second.Status != "available" {
		t.Fatalf("second view = %+v, want version 2 available", second)
	}
	if configs.records["alipay-page-pay"].ConfigDigest != stored.ConfigDigest {
		t.Fatal("secret keep-old changed the plaintext digest")
	}
}

func TestSaveChannelConfig_RejectsInvalidValuesAndExpiry(t *testing.T) {
	svc, _, _, _ := newTestT(t, nil)
	ctx := context.Background()
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", Values: map[string]string{"unknown": "x"},
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("unknown field err = %v, want ErrConfigInvalid", err)
	}
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", Values: map[string]string{"mode": "bogus"},
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("bad select value err = %v, want ErrConfigInvalid", err)
	}
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", CloseAfterMinutes: 99999,
		Values: map[string]string{"appId": "a", "merchantPrivateKey": "k"},
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("expiry err = %v, want ErrConfigInvalid", err)
	}
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "missing", Values: map[string]string{},
	}); !errors.Is(err, api.ErrChannelNotFound) {
		t.Fatalf("unknown channel err = %v, want ErrChannelNotFound", err)
	}
}

func TestEnableChannel_RequiresConfiguredAndActor(t *testing.T) {
	svc, _, _, _ := newTestT(t, nil)
	ctx := context.Background()
	if _, err := svc.EnableChannel(ctx, "admin-1", "alipay-page-pay", true); !errors.Is(err, api.ErrChannelNotFound) {
		t.Fatalf("enable missing config err = %v, want ErrChannelNotFound", err)
	}
	if _, err := svc.EnableChannel(ctx, "", "alipay-page-pay", true); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("empty actor err = %v, want ErrConfigInvalid", err)
	}
	// Persist only one required field: enabling must fail closed.
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay", Values: map[string]string{"appId": "app-1"},
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("partial save err = %v, want ErrConfigInvalid", err)
	}
}

func TestProbeChannel_FailsClosedWithoutProberAndPassesDecryptedConfig(t *testing.T) {
	svc, _, _, _ := newTestT(t, nil)
	ctx := context.Background()
	if _, err := svc.ProbeChannel(ctx, "admin-1", "alipay-page-pay"); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("nil prober err = %v, want ErrGatewayUnavailable", err)
	}

	prober := &memProber{result: api.ChannelProbeResult{OK: true, Message: "reachable"}}
	svc2, _, _, _ := newTestT(t, prober)
	if _, err := svc2.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay",
		Values:    map[string]string{"appId": "app-1", "merchantPrivateKey": "secret-x"},
	}); err != nil {
		t.Fatalf("save: %v", err)
	}
	result, err := svc2.ProbeChannel(ctx, "admin-1", "alipay-page-pay")
	if err != nil || !result.OK {
		t.Fatalf("probe = %+v, err %v", result, err)
	}
	if prober.gotConfig["merchantPrivateKey"] != "secret-x" {
		t.Fatalf("prober got config = %+v, want decrypted secret", prober.gotConfig)
	}
}

func TestProductWrites_ValidateAndAudit(t *testing.T) {
	svc, _, shop, audit := newTestT(t, nil)
	ctx := context.Background()
	if _, err := svc.CreateProduct(ctx, "admin-1", api.Product{Name: ""}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("empty name err = %v, want ErrConfigInvalid", err)
	}
	created, err := svc.CreateProduct(ctx, "admin-1", api.Product{Name: "100 credits", PriceCents: 100, Stock: 5})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == "" || shop.products[created.ID].Name != "100 credits" {
		t.Fatalf("created = %+v", created)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "payment.product_create" {
		t.Fatalf("audit = %+v", audit.entries)
	}
	if _, err := svc.ActivateProduct(ctx, "admin-1", created.ID, false); err != nil {
		t.Fatalf("set active: %v", err)
	}
	if shop.products[created.ID].Active {
		t.Fatal("product still active")
	}
	if _, err := svc.UpdateProduct(ctx, "admin-1", api.Product{Name: "renamed"}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("update without id err = %v, want ErrConfigInvalid", err)
	}
}

func TestManagementWrite_AuditFailureRollsBack(t *testing.T) {
	svc, configs, _, audit := newTestT(t, nil)
	audit.err = errors.New("audit journal down")
	ctx := context.Background()
	if _, err := svc.SaveChannelConfig(ctx, "admin-1", api.ChannelConfigWrite{
		ChannelID: "alipay-page-pay",
		Values:    map[string]string{"appId": "app-1", "merchantPrivateKey": "k"},
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("save with failing audit err = %v, want ErrStoreUnavailable", err)
	}
	if len(configs.records) != 0 {
		t.Fatalf("config row left behind after rollback: %+v", configs.records)
	}
}
