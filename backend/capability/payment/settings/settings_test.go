package settings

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

type memStore struct {
	settings api.PaymentSettings
	audits   int
}

func (m *memStore) GetSettings(context.Context) (api.PaymentSettings, error) { return m.settings, nil }

func (m *memStore) SaveSettingsThen(_ context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error) {
	previous := m.settings
	m.settings = settings
	if then != nil {
		if err := then(memoryTx{}); err != nil {
			m.settings = previous
			return api.PaymentSettings{}, err
		}
	}
	m.audits++
	return settings, nil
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

func newTestT(t *testing.T) (*T, *memStore, *memAudit) {
	t.Helper()
	store := &memStore{}
	audit := &memAudit{}
	seq := 0
	svc, err := New(Deps{
		Store: store, Audit: audit,
		Now: func() time.Time { return time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			seq++
			return "req-" + string(rune('a'+seq)), nil
		},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return svc, store, audit
}

func TestNew_RequiresDeps(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("empty deps err = %v, want ErrInvalidRequest", err)
	}
}

func TestUpdatePaymentSettings_Validates(t *testing.T) {
	svc, _, _ := newTestT(t)
	ctx := context.Background()
	if _, err := svc.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
		DefaultCurrency: "EUR", USDCNYRateMicros: 1000000,
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("bad currency err = %v, want ErrConfigInvalid", err)
	}
	if _, err := svc.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
		DefaultCurrency: "CNY", USDCNYRateMicros: 0,
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("zero rate err = %v, want ErrConfigInvalid", err)
	}
	if _, err := svc.UpdatePaymentSettings(ctx, "", api.PaymentSettingsWrite{
		DefaultCurrency: "CNY", USDCNYRateMicros: 7000000,
	}); !errors.Is(err, api.ErrConfigInvalid) {
		t.Fatalf("empty actor err = %v, want ErrConfigInvalid", err)
	}
}

func TestUpdatePaymentSettings_StoresAndAudits(t *testing.T) {
	svc, store, audit := newTestT(t)
	ctx := context.Background()
	stored, err := svc.UpdatePaymentSettings(ctx, "admin-1", api.PaymentSettingsWrite{
		DefaultCurrency: "CNY", USDCNYRateMicros: 7000000,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if stored.DefaultCurrency != "CNY" || stored.USDCNYRateMicros != 7000000 || stored.UpdatedBy != "admin-1" {
		t.Fatalf("stored = %+v", stored)
	}
	got, err := svc.GetPaymentSettings(ctx)
	if err != nil || got.USDCNYRateMicros != 7000000 {
		t.Fatalf("get = %+v, err %v", got, err)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "payment.settings_update" ||
		audit.entries[0].Metadata["usd_cny_rate"] != "7000000" {
		t.Fatalf("audit = %+v", audit.entries)
	}
	if store.audits != 1 {
		t.Fatalf("then callbacks = %d, want 1", store.audits)
	}
}

func TestUpdatePaymentSettings_AuditFailureRollsBack(t *testing.T) {
	svc, store, audit := newTestT(t)
	audit.err = errors.New("audit journal down")
	if _, err := svc.UpdatePaymentSettings(context.Background(), "admin-1", api.PaymentSettingsWrite{
		DefaultCurrency: "USD", USDCNYRateMicros: 1,
	}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if strings.TrimSpace(store.settings.DefaultCurrency) != "" {
		t.Fatalf("settings left behind after rollback: %+v", store.settings)
	}
}
