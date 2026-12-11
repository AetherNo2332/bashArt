package channeladmin

import (
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestChannelModelStateCodecKeepsHiddenFields(t *testing.T) {
	deletedAt := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	rows := []model.ChannelModel{{
		ID: "model-1", ChannelID: "channel-1", CapabilityConfigJSON: `{"kind":"video"}`,
		DeletedAt: gorm.DeletedAt{Time: deletedAt, Valid: true},
		PriceTiers: []model.ChannelModelPriceTier{{
			ID: "tier-1", SelectorJSON: `{"duration":"5"}`,
			CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 9},
			DeletedAt:   gorm.DeletedAt{Time: deletedAt, Valid: true},
		}},
	}}
	raw, err := EncodeCatalogModels(rows)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := DecodeChannelModels(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != 1 || restored[0].CapabilityConfigJSON != rows[0].CapabilityConfigJSON || !restored[0].DeletedAt.Valid {
		t.Fatalf("hidden model state lost: %+v", restored)
	}
	if len(restored[0].PriceTiers) != 1 || restored[0].PriceTiers[0].SelectorJSON != `{"duration":"5"}` || restored[0].PriceTiers[0].CostPricing.UnitPriceMicrocredits != 9 {
		t.Fatalf("hidden tier state lost: %+v", restored[0].PriceTiers)
	}
}

func TestChannelStateCodecKeepsCredentials(t *testing.T) {
	row := model.ModelChannel{ID: "channel-1", APIKey: "api-key", SecretKey: "secret-key", HeadersJSON: `{"x":"y"}`, RetiredModelsJSON: `["old"]`, PublicAlias: "alias"}
	raw, err := EncodeChannelState(row)
	if err != nil {
		t.Fatal(err)
	}
	var wire *channelSnapshot
	if err := DecodeSnapshot(raw, &wire); err != nil {
		t.Fatal(err)
	}
	restored := wire.record()
	if restored.APIKey != row.APIKey || restored.SecretKey != row.SecretKey || restored.HeadersJSON != row.HeadersJSON || restored.RetiredModelsJSON != row.RetiredModelsJSON || restored.PublicAlias != row.PublicAlias {
		t.Fatalf("hidden channel state lost: %+v", restored)
	}

	rowsRaw, err := EncodeChannelStates([]model.ModelChannel{row})
	if err != nil {
		t.Fatal(err)
	}
	var rows []channelSnapshot
	if err := DecodeSnapshot(rowsRaw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].record().SecretKey != row.SecretKey {
		t.Fatalf("channel list state lost: %+v", rows)
	}
}
