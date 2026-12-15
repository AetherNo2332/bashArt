package assembly

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	policysettings "bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
)

type noopAuditSink struct{}

func (noopAuditSink) AppendTx(context.Context, tx.Tx, auditmodel.Entry) error { return nil }

// memoryValues is the policysettings persistence port in memory: a same-package
// test may name api ports (G3 allows assembly/), which is exactly how the
// composition root's own glue is unit-tested without a database.
type memoryValues struct {
	rows map[string]policysettingsapi.Setting
}

func (m *memoryValues) Get(_ context.Context, key string) (policysettingsapi.Setting, bool, error) {
	setting, ok := m.rows[key]
	return setting, ok, nil
}

func (m *memoryValues) Set(_ context.Context, setting policysettingsapi.Setting, expectedRevision int64, _ func(tx.Tx) error) (policysettingsapi.Setting, error) {
	setting.Revision = expectedRevision + 1
	m.rows[setting.Key] = setting
	return setting, nil
}

func (m *memoryValues) Seed(_ context.Context, setting policysettingsapi.Setting) (bool, error) {
	if _, ok := m.rows[setting.Key]; ok {
		return false, nil
	}
	setting.Revision = 1
	m.rows[setting.Key] = setting
	return true, nil
}

func (m *memoryValues) Snapshot(_ context.Context, keys []string) (map[string]policysettingsapi.Setting, error) {
	out := map[string]policysettingsapi.Setting{}
	for _, key := range keys {
		if setting, ok := m.rows[key]; ok {
			out[key] = setting
		}
	}
	return out, nil
}

func newPolicyModule(t *testing.T, rows map[string]string) *policysettings.Module {
	t.Helper()
	values := &memoryValues{rows: map[string]policysettingsapi.Setting{}}
	for key, body := range rows {
		values.rows[key] = policysettingsapi.Setting{Key: key, Value: json.RawMessage(body)}
	}
	now := func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) }
	module, err := policysettings.New(policysettingsapi.Deps{Values: values, Now: now, Audit: noopAuditSink{}})
	if err != nil {
		t.Fatalf("policy module: %v", err)
	}
	return module
}

func TestSystemLookup_ReadsTheExactStorageSystemKey(t *testing.T) {
	policy := newPolicyModule(t, map[string]string{
		"storage.system": `{"bucket":"system-bucket","endpoint":"https://s3.example.com","cdn_base_url":"https://cdn.example.com"}`,
	})
	bucket, endpoint, cdn, ok, err := systemLookup(policy)(context.Background())
	if err != nil || !ok {
		t.Fatalf("system lookup = %q %q %q %v %v", bucket, endpoint, cdn, ok, err)
	}
	if bucket != "system-bucket" || endpoint != "https://s3.example.com" || cdn != "https://cdn.example.com" {
		t.Fatalf("decoded = %q %q %q", bucket, endpoint, cdn)
	}
}

func TestSystemLookup_AbsentKeyIsNotConfigured(t *testing.T) {
	policy := newPolicyModule(t, nil)
	if _, _, _, ok, err := systemLookup(policy)(context.Background()); err != nil || ok {
		t.Fatalf("absent key = ok:%v err:%v", ok, err)
	}
	if _, _, _, ok, err := systemLookup(nil)(context.Background()); err != nil || ok {
		t.Fatalf("nil module = ok:%v err:%v", ok, err)
	}
}

func TestLookupFromPolicy_ReadsPrefixedKeysAndRejectsAnEmptyID(t *testing.T) {
	policy := newPolicyModule(t, map[string]string{
		"storage.setting.avatar": `{"bucket":"avatar-bucket"}`,
	})
	lookup := lookupFromPolicy(policy, "storage.setting.")
	bucket, _, _, ok, err := lookup(context.Background(), "avatar")
	if err != nil || !ok || bucket != "avatar-bucket" {
		t.Fatalf("prefixed lookup = %q ok:%v err:%v", bucket, ok, err)
	}
	if _, _, _, ok, err := lookup(context.Background(), ""); err != nil || ok {
		t.Fatalf("empty id = ok:%v err:%v", ok, err)
	}
	if _, _, _, ok, err := lookup(context.Background(), "missing"); err != nil || ok {
		t.Fatalf("missing id = ok:%v err:%v", ok, err)
	}
}

func TestStorageSettingByKey_InvalidJSONIsClassified(t *testing.T) {
	policy := newPolicyModule(t, map[string]string{"storage.system": `{"bucket":`})
	_, _, _, ok, err := storageSettingByKey(context.Background(), policy, "storage.system")
	if ok || err == nil {
		t.Fatalf("invalid JSON accepted: ok:%v err:%v", ok, err)
	}
	if errclass.ClassOf(err) != errclass.ClassInternal {
		t.Fatalf("class = %s", errclass.ClassOf(err))
	}
}

// TestIdentityFetch_AdaptsTheNeutralRequestOntoTheHardenedClient covers the
// adapter the reviewer flagged: identity never builds an *http.Request itself.
func TestIdentityFetch_AdaptsTheNeutralRequestOntoTheHardenedClient(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("header lost: %v", r.Header)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	client, err := outbound.New(outbound.Deps{Policy: outbound.Policy{AllowPrivate: true, AllowInsecure: true}})
	if err != nil {
		t.Fatalf("outbound: %v", err)
	}
	fetch := identityFetch(client)
	response, err := fetch(context.Background(), identityapi.OutboundRequest{
		Method: http.MethodGet,
		URL:    upstream.URL,
		Header: map[string]string{"Accept": "application/json"},
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), "ok") {
		t.Fatalf("response = %d %q", response.Status, response.Body)
	}
}

func TestIdentityFetch_RefusesWithoutAClient(t *testing.T) {
	if _, err := identityFetch(nil)(context.Background(), identityapi.OutboundRequest{}); err == nil {
		t.Fatal("nil client accepted")
	}
}
