package main

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
)

func TestFinanceRepriceDecodePreservesBadRequestCause(t *testing.T) {
	for _, raw := range []string{`{"unitPriceMicrocredits":1.5}`, `{"unitPriceMicrocredits":"1"}`, `{"unitPriceMicrocredits":9223372036854775808}`} {
		_, err := financeRepriceRequests([]handler.FinanceModelReprice{{PriceTiers: []handler.FinanceTierReprice{{Prices: json.RawMessage(raw)}}}})
		var public *kernel.AppError
		var decode *json.UnmarshalTypeError
		if !errors.As(err, &public) || public.Status != 400 || !errors.As(err, &decode) {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"unitPriceMicrocredits":0}`, `{"unitPriceMicrocredits":null}`, `{"unitPriceMicrocredits":-1}`} {
		if _, err := financeRepriceRequests([]handler.FinanceModelReprice{{PriceTiers: []handler.FinanceTierReprice{{Prices: json.RawMessage(raw)}}}}); err != nil {
			t.Fatalf("owner validation input rejected by decoder %s: %v", raw, err)
		}
	}
}
