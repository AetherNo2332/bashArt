package app

import (
	"math"
	"testing"
)

func TestProviderBalanceLxmoneCNYConversion(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		rate           float64
	}{
		{"console default", `{"code":0,"data":{"usd_to_cny_rate":0}}`, 6.8},
		{"configured rate", `{"code":0,"data":{"usd_to_cny_rate":7.2}}`, 7.2},
		{"missing rate", `{"code":0,"data":{}}`, 6.8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, value := range []float64{14.75331876, 0, -0.5, 0.000001} {
				input := &ProviderBalanceSnapshot{Amount: &value, Unit: "USD", Scope: "account"}
				got, err := lxmoneBalanceCNY(input, balanceFixture(t, tc.settings))
				if err != nil || got.Unit != "CNY" || got.Amount == nil || math.Abs(*got.Amount-value*tc.rate) > 1e-10 || input.Unit != "USD" || *input.Amount != value {
					t.Fatalf("wrong conversion or mutated source: %#v %v", got, err)
				}
				again, err := lxmoneBalanceCNY(got, nil)
				if err != nil || *again.Amount != *got.Amount {
					t.Fatal("CNY converted twice")
				}
			}
		})
	}
	key := 5.0
	got, err := lxmoneBalanceCNY(&ProviderBalanceSnapshot{KeyRemaining: &key, Unit: "USD", Scope: "key"}, balanceFixture(t, `{"code":0,"data":{"usd_to_cny_rate":6.8}}`))
	if err != nil || got.Amount != nil || got.Scope != "key" || got.KeyRemaining == nil || *got.KeyRemaining != 34 {
		t.Fatal("key quota mistaken for wallet")
	}
	for _, raw := range []string{`{}`, `{"code":1,"data":{}}`, `{"code":0,"data":null}`, `{"code":0,"data":{"usd_to_cny_rate":1000000000000000000}}`} {
		if _, err := lxmoneBalanceCNY(&ProviderBalanceSnapshot{Amount: &key, Unit: "USD"}, balanceFixture(t, raw)); err == nil {
			t.Fatal("invalid settings or overflow accepted")
		}
	}
}
