package app

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestProviderBalanceErchun(t *testing.T) {
	s, err := parseErchunBalance(balanceFixture(t, `{"object":"account","currency":"credits","balances":{"normal":"3","member":"2","total":"5"},"quota":{"remaining":999}}`))
	if err != nil || s.Amount == nil || *s.Amount != 5 || s.Unit != "积分" {
		t.Fatalf("invalid balance: %#v %v", s, err)
	}
	for _, raw := range []string{`{"object":"account","currency":"USD","balances":{"total":5}}`, `{"object":"account","currency":"credits","balances":{}}`, `{"object":"account","currency":"credits","balances":{"total":"NaN"}}`} {
		if _, err := parseErchunBalance(balanceFixture(t, raw)); err == nil {
			t.Fatal("invalid balance accepted")
		}
	}
}

func balanceFixture(t *testing.T, raw string) map[string]any {
	t.Helper()
	var v map[string]any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestProviderBalanceDoesNotConfuseTokenAndWallet(t *testing.T) {
	status := balanceFixture(t, `{"data":{"quota_per_unit":500000,"quota_display_type":"CUSTOM","custom_currency_symbol":"KFC","custom_currency_exchange_rate":1}}`)
	unlimited := balanceFixture(t, `{"code":true,"data":{"total_available":-5102961,"unlimited_quota":true}}`)
	s, err := parseNewAPIKeyBalance(unlimited, status)
	if err != nil || s.Amount != nil || s.KeyRemaining != nil || !s.KeyUnlimited || s.Scope != "key" {
		t.Fatalf("unlimited key mistaken for funds: %#v %v", s, err)
	}
	limited := balanceFixture(t, `{"data":{"total_available":250000,"unlimited_quota":false}}`)
	s, err = parseNewAPIKeyBalance(limited, status)
	if err != nil || s.Amount != nil || s.KeyRemaining == nil || *s.KeyRemaining != 0.5 || s.Unit != "KFC" {
		t.Fatalf("key limit wrong: %#v %v", s, err)
	}
	account := balanceFixture(t, `{"success":true,"data":{"quota":2000000}}`)
	s, err = parseNewAPIAccountBalance(account, status)
	if err != nil || s.Amount == nil || *s.Amount != 4 || s.Scope != "account" {
		t.Fatalf("wallet wrong: %#v %v", s, err)
	}
	if _, err = parseNewAPIAccountBalance(account, map[string]any{}); err == nil {
		t.Fatal("missing conversion accepted")
	}
	if _, err = parseNewAPIAccountBalance(balanceFixture(t, `{"success":true,"data":{}}`), status); err == nil {
		t.Fatal("missing quota became zero")
	}
}

func TestProviderBalanceMetasoH3Credits(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want float64
	}{
		{"H3 not lecture", `{"errCode":0,"data":{"balance":54,"lectureBalance":6400,"total":200,"consumed":146}}`, 54},
		{"zero is real", `{"errCode":0,"data":{"balance":0,"lectureBalance":6400}}`, 0},
		{"fractional credits", `{"errCode":0,"data":{"balance":"0.00341652"}}`, 0.00341652},
		{"negative credits", `{"errCode":0,"data":{"balance":-0.5}}`, -0.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot, err := parseMetasoBalance(balanceFixture(t, tc.raw))
			if err != nil || snapshot == nil || snapshot.Amount == nil || *snapshot.Amount != tc.want || snapshot.Unit != "积分" || snapshot.Scope != "account" || snapshot.KeyRemaining != nil || snapshot.CheckedAt == nil {
				t.Fatalf("H3 balance not preserved: %#v %v", snapshot, err)
			}
		})
	}
	for _, raw := range []string{
		`{"data":{"balance":54}}`,
		`{"errCode":1,"errMsg":"sensitive upstream message","data":{"balance":54}}`,
		`{"errCode":0,"data":{"lectureBalance":6400}}`,
		`{"errCode":0,"data":{"balance":null}}`,
		`{"errCode":0,"data":{"balance":"NaN"}}`,
		`{"errCode":0,"data":{"balance":"Infinity"}}`,
		`{"errCode":0,"data":{"balance":1000000001}}`,
		`{"errCode":0,"data":[]}`,
	} {
		snapshot, err := parseMetasoBalance(balanceFixture(t, raw))
		if err == nil || snapshot != nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("invalid H3 result accepted or upstream message exposed")
		}
	}
}

func TestProviderBalanceMetasoBindingAndCache(t *testing.T) {
	s, db := newResourceFallbackTestService(t)
	if err := db.AutoMigrate(&model.ModelChannel{}); err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{ID: "metaso-wallet", Name: "Metaso", Scope: model.ChannelScopeSystem, BaseURL: "https://metaso.cn", Enabled: false, APIKey: "test-metaso-credential"}
	if err := s.encryptSystemChannelSecrets(&channel); err != nil {
		t.Fatal(err)
	}
	if channel.APIKey == "test-metaso-credential" {
		t.Fatal("channel secret not encrypted")
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	_, provider, _ := balanceProviderByID("metaso")
	req := ProviderBalanceRequest{ChannelID: channel.ID, Mode: "auto", Threshold: 20, ThresholdUnit: "积分"}
	view, err := s.AdminSaveProviderBalance(admin, "metaso", req)
	if err != nil || !view.AutoSupported || view.AccountTokenSupported || len(view.Channels) != 1 || !view.Channels[0].HasKey {
		t.Fatalf("disabled wallet channel not usable: %#v %v", view, err)
	}
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "test-metaso-credential") || strings.Contains(string(raw), channel.APIKey) {
		t.Fatal("channel secret exposed in balance view")
	}
	if _, ok := balanceOrigin(provider, "https://metaso.cn.attacker.test"); ok {
		t.Fatal("Metaso origin escaped allowlist")
	}
	if _, err = s.AdminSaveProviderBalance(&model.User{Role: model.UserRole("user")}, "metaso", req); err == nil {
		t.Fatal("non-admin configured Metaso balance")
	}
	if _, err = s.AdminRefreshProviderBalance(context.Background(), &model.User{Role: model.UserRole("user")}, "metaso"); err == nil {
		t.Fatal("non-admin refreshed Metaso balance")
	}
	stored, err := s.loadProviderBalance(provider)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	amount := 19.5
	stored.Snapshot = ProviderBalanceSnapshot{Amount: &amount, Unit: "积分", Scope: "account", CheckedAt: &now}
	stored.LastAttemptAt, stored.Status = &now, "ok"
	if err = s.persistProviderBalance(provider, stored, admin.ID); err != nil {
		t.Fatal(err)
	}
	// A fresh snapshot must avoid another upstream request even for this provider.
	view, err = s.AdminRefreshProviderBalance(context.Background(), admin, "metaso")
	if err != nil || view.Snapshot.Amount == nil || *view.Snapshot.Amount != amount || !view.LowBalance || view.Stale {
		t.Fatalf("Metaso cache/threshold incorrect: %#v %v", view, err)
	}
}

func TestProviderBalanceLxmoneUnitsAndPrecision(t *testing.T) {
	s, err := parseLxmoneBalance(balanceFixture(t, `{"balance":0.00341652,"remaining":0.00341652,"unit":"USD","isValid":true}`))
	if err != nil || s.Amount == nil || *s.Amount != 0.00341652 || s.Unit != "USD" {
		t.Fatalf("small balance lost: %#v %v", s, err)
	}
	s, err = parseLxmoneBalance(balanceFixture(t, `{"remaining":5,"unit":"CNY"}`))
	if err != nil || s.Amount != nil || s.Scope != "key" {
		t.Fatalf("remaining mistaken for wallet: %#v %v", s, err)
	}
	for _, raw := range []string{`{"balance":1}`, `{"balance":"NaN","unit":"USD"}`, `{"balance":1,"unit":"USD","isValid":false}`} {
		if _, err := parseLxmoneBalance(balanceFixture(t, raw)); err == nil {
			t.Fatal("ambiguous/invalid response accepted")
		}
	}
}

func TestProviderBalanceXCQuotaKeepsUpstreamUnit(t *testing.T) {
	status := balanceFixture(t, `{"data":{"quota_per_unit":500000,"quota_display_type":"CUSTOM","custom_currency_symbol":"¥","custom_currency_exchange_rate":1}}`)
	key := balanceFixture(t, `{"code":true,"data":{"total_available":8050000,"unlimited_quota":false}}`)
	snapshot, err := parseNewAPIKeyBalance(key, status)
	if err != nil || snapshot.Amount != nil || snapshot.KeyRemaining == nil || math.Abs(*snapshot.KeyRemaining-16.1) > 1e-9 || snapshot.Unit != "¥" || snapshot.Scope != "key" {
		t.Fatalf("XC key quota misrepresented: %#v %v", snapshot, err)
	}
	wallet := balanceFixture(t, `{"success":true,"data":{"quota":12500000}}`)
	snapshot, err = parseNewAPIAccountBalance(wallet, status)
	if err != nil || snapshot.Amount == nil || *snapshot.Amount != 25 || snapshot.Unit != "¥" || snapshot.Scope != "account" {
		t.Fatalf("XC account unit lost: %#v %v", snapshot, err)
	}
}

func TestProviderBalanceNewProvidersAndPermissions(t *testing.T) {
	s, db := newResourceFallbackTestService(t)
	if err := db.AutoMigrate(&model.ModelChannel{}); err != nil {
		t.Fatal(err)
	}
	channels := []model.ModelChannel{
		{ID: "xc", Name: "XC", Scope: model.ChannelScopeSystem, BaseURL: "https://api.xctokens.com/v1"},
		{ID: "ark", Name: "Ark", Scope: model.ChannelScopeSystem, BaseURL: "https://ark.cn-beijing.volces.com/api/v3"},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	rows, err := s.AdminProviderBalances(admin)
	if err != nil {
		t.Fatal(err)
	}
	indexed := make(map[string]ProviderBalanceView)
	for _, row := range rows {
		indexed[row.ID] = row
	}
	if len(indexed) != 7 || indexed["xctokens"].ChannelID != "xc" || !indexed["xctokens"].AccountTokenSupported || !indexed["xctokens"].AutoSupported {
		t.Fatal("new channel not discoverable")
	}
	if indexed["volcengine"].ChannelID != "ark" || indexed["volcengine"].AutoSupported || indexed["volcengine"].Mode != "manual" || indexed["volcengine"].SetupHint == "" {
		t.Fatal("Ark model key advertised as wallet credential")
	}
	_, xc, _ := balanceProviderByID("xctokens")
	for _, origin := range []string{"https://api.xctokens.com.attacker.test", "http://api.xctokens.com", "https://api.xctokens.com:444", "https://api.xctokens.com@attacker.test"} {
		if _, ok := balanceOrigin(xc, origin); ok {
			t.Fatal("unsafe XC origin accepted")
		}
	}
	req := ProviderBalanceRequest{ChannelID: "xc", Mode: "auto", Threshold: 20, ThresholdUnit: "¥", AccountToken: "xc-test-secret", AccountUserID: "42"}
	view, err := s.AdminSaveProviderBalance(admin, "xctokens", req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	saved, err := s.loadProviderBalance(xc)
	if err != nil || !view.HasAccountToken || saved.AccountTokenCipher == "" || saved.AccountTokenCipher == req.AccountToken || strings.Contains(string(raw), req.AccountToken) || strings.Contains(string(raw), "Cipher") {
		t.Fatal("XC query credential not protected")
	}
	secret, err := s.decryptSettingSecret(saved.AccountTokenCipher)
	if err != nil || secret != req.AccountToken {
		t.Fatal("XC credential not recoverable")
	}
	req.AccountToken = ""
	req.ClearAccountToken = true
	view, err = s.AdminSaveProviderBalance(admin, "xctokens", req)
	if err != nil || view.HasAccountToken {
		t.Fatal("XC credential removal failed")
	}
	// The new provider indices must both have locks; these paths do no HTTP calls.
	saved, err = s.loadProviderBalance(xc)
	if err != nil {
		t.Fatal(err)
	}
	saved.ChannelID = "missing"
	saved.ChannelVersion = "missing"
	if err = s.persistProviderBalance(xc, saved, admin.ID); err != nil {
		t.Fatal(err)
	}
	view, err = s.AdminRefreshProviderBalance(context.Background(), admin, "xctokens")
	if err != nil || view.Snapshot.Amount != nil {
		t.Fatal("missing model key fabricated wallet")
	}
	view, err = s.AdminRefreshProviderBalance(context.Background(), admin, "volcengine")
	if err != nil || view.Mode != "manual" || view.Snapshot.Amount != nil {
		t.Fatal("unconfigured Ark wallet not manual")
	}
	if _, err = s.AdminSaveProviderBalance(admin, "volcengine", ProviderBalanceRequest{ChannelID: "ark", Mode: "auto", ThresholdUnit: "CNY"}); err == nil {
		t.Fatal("Ark automatic balance enabled without financial integration")
	}
	for _, id := range []string{"xctokens", "volcengine"} {
		for _, tier := range []string{"standard", "special_invited"} {
			user := &model.User{ID: tier, Role: model.UserRole("user")}
			if _, err := s.AdminRefreshProviderBalance(context.Background(), user, id); err == nil {
				t.Fatal("non-admin refresh permitted")
			}
			if _, err := s.AdminSaveProviderBalance(user, id, req); err == nil {
				t.Fatal("non-admin save permitted")
			}
		}
	}
}

func TestProviderBalanceOriginAllowlist(t *testing.T) {
	_, p, _ := balanceProviderByID("lxmone")
	for _, raw := range []string{"http://lxmone.xyz", "https://lxmone.xyz.attacker.test", "https://lxmone.xyz@attacker.test", "https://127.0.0.1", "https://lxmone.xyz:8080", "https://lxmone.xyz?redirect=evil"} {
		if _, ok := balanceOrigin(p, raw); ok {
			t.Fatalf("unsafe origin accepted %s", raw)
		}
	}
	if v, ok := balanceOrigin(p, "https://lxmone.xyz/v1"); !ok || v != "https://lxmone.xyz" {
		t.Fatal("valid provider rejected")
	}
}

func TestProviderBalanceAdminOnly(t *testing.T) {
	s := &Service{}
	for _, actor := range []*model.User{nil, {ID: "normal", Role: model.UserRole("user")}, {ID: "special", Role: model.UserRole("special")}} {
		if _, err := s.AdminProviderBalances(actor); err == nil {
			t.Fatal("non-admin list allowed")
		}
		if _, err := s.AdminSaveProviderBalance(actor, "yuxi", ProviderBalanceRequest{}); err == nil {
			t.Fatal("non-admin config allowed")
		}
		if _, err := s.AdminRefreshProviderBalance(context.Background(), actor, "yuxi"); err == nil {
			t.Fatal("non-admin refresh allowed")
		}
	}
}

func TestProviderBalanceSecretAndCacheLifecycle(t *testing.T) {
	s, db := newResourceFallbackTestService(t)
	if err := db.AutoMigrate(&model.ModelChannel{}); err != nil {
		t.Fatal(err)
	}
	channel := model.ModelChannel{ID: "c1", Name: "Yuxi", Scope: model.ChannelScopeSystem, BaseURL: "https://yuxibox.xyz"}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	req := ProviderBalanceRequest{ChannelID: channel.ID, Mode: "auto", Threshold: 20, ThresholdUnit: "CNY", AccountToken: "test-account-secret", AccountUserID: "123"}
	view, err := s.AdminSaveProviderBalance(actor, "yuxi", req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(view)
	if strings.Contains(string(b), req.AccountToken) || strings.Contains(string(b), "Cipher") {
		t.Fatal("secret exposed")
	}
	_, p, _ := balanceProviderByID("yuxi")
	saved, err := s.loadProviderBalance(p)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AccountTokenCipher == req.AccountToken || !view.HasAccountToken {
		t.Fatal("secret not encrypted")
	}
	secret, err := s.decryptSettingSecret(saved.AccountTokenCipher)
	if err != nil || secret != req.AccountToken {
		t.Fatal("encrypted token cannot be recovered")
	}
	now := time.Now().UTC()
	value := 17.125
	saved.Snapshot = ProviderBalanceSnapshot{Amount: &value, Unit: "CNY", Scope: "account", CheckedAt: &now}
	saved.LastAttemptAt = &now
	saved.Status = "ok"
	if err = s.persistProviderBalance(p, saved, actor.ID); err != nil {
		t.Fatal(err)
	}
	view, err = s.AdminRefreshProviderBalance(context.Background(), actor, "yuxi")
	if err != nil || view.Snapshot.Amount == nil || *view.Snapshot.Amount != value || view.Status != "ok" {
		t.Fatalf("cached snapshot not respected: %v", err)
	}
	// Missing credentials after a previous successful query keep the last funds
	// visible but explicitly stale, rather than becoming a fabricated zero.
	old := now.Add(-2 * time.Minute)
	saved.LastAttemptAt = &old
	saved.AccountTokenCipher = ""
	saved.ChannelID = "missing"
	saved.ChannelVersion = "missing"
	if err = s.persistProviderBalance(p, saved, actor.ID); err != nil {
		t.Fatal(err)
	}
	view, err = s.AdminRefreshProviderBalance(context.Background(), actor, "yuxi")
	if err != nil || view.Snapshot.Amount == nil || *view.Snapshot.Amount != value || !view.Stale {
		t.Fatalf("failed refresh destroyed snapshot: %#v %v", view, err)
	}
	// Binding changes must not leak the previous account's balance.
	req.AccountToken = ""
	req.ClearAccountToken = true
	view, err = s.AdminSaveProviderBalance(actor, "yuxi", req)
	if err != nil || view.Snapshot.Amount != nil || view.HasAccountToken {
		t.Fatal("changed binding retained old account")
	}
	if err = db.Model(&channel).Updates(map[string]any{"updated_at": now.Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	changed, err := s.loadProviderBalance(p)
	if err != nil || changed.LastAttemptAt != nil || changed.Snapshot.Amount != nil {
		t.Fatal("channel rotation did not invalidate cache")
	}
}
