package internal

import (
	"math/big"
	"testing"

	"bashart/backend/capability/payment/api"
)

// TestValidateProduct_DurationModeRules pins the P7 storage entitlement rules:
// "days" needs positive bytes and positive days, "permanent" needs positive
// bytes and zero days; an empty mode falls back to the legacy "days" shape.
func TestValidateProduct_DurationModeRules(t *testing.T) {
	credits := api.Product{
		ID:           "p-1",
		Name:         "credits",
		Microcredits: *big.NewInt(1_000_000),
		PriceCents:  100,
		Stock:        5,
		Kind:         "credits",
	}

	// A credits product validates without storage fields.
	if err := ValidateProduct(credits, true); err != nil {
		t.Fatalf("credits product: %v", err)
	}

	storageDays := api.Product{
		ID:           "p-2",
		Name:         "30 days",
		Microcredits: *big.NewInt(0),
		PriceCents:   100,
		Stock:        5,
		Kind:         "storage",
		DurationMode: api.DurationModeDays,
		StorageBytes: 100 << 30,
		StorageDays:  30,
	}
	if err := ValidateProduct(storageDays, true); err != nil {
		t.Fatalf("days storage product: %v", err)
	}

	// Empty mode falls back to the legacy days shape.
	legacy := storageDays
	legacy.DurationMode = ""
	if err := ValidateProduct(legacy, true); err != nil {
		t.Fatalf("legacy empty-mode storage product: %v", err)
	}

	storagePermanent := api.Product{
		ID:           "p-3",
		Name:         "permanent",
		Microcredits: *big.NewInt(0),
		PriceCents:   100,
		Stock:        5,
		Kind:         "storage",
		DurationMode: api.DurationModePermanent,
		StorageBytes: 100 << 30,
	}
	if err := ValidateProduct(storagePermanent, true); err != nil {
		t.Fatalf("permanent storage product: %v", err)
	}

	cases := []struct {
		name    string
		product api.Product
	}{
		{
			name: "days storage without positive days",
			product: api.Product{
				Name: "days", Kind: "storage", DurationMode: api.DurationModeDays,
				StorageBytes: 100 << 30,
			},
		},
		{
			name: "permanent storage carrying expiry days",
			product: api.Product{
				Name: "permanent", Kind: "storage", DurationMode: api.DurationModePermanent,
				StorageBytes: 100 << 30, StorageDays: 30,
			},
		},
		{
			name: "storage product without bytes",
			product: api.Product{
				Name: "no bytes", Kind: "storage", DurationMode: api.DurationModeDays,
				StorageDays: 30,
			},
		},
		{
			name: "unknown duration mode",
			product: api.Product{
				Name: "bogus", Kind: "storage", DurationMode: "bogus",
				StorageBytes: 100 << 30, StorageDays: 30,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.product.ID = "p-9"
			if err := ValidateProduct(tc.product, true); err == nil {
				t.Fatalf("expected invalid product, got nil: %+v", tc.product)
			}
		})
	}
}
