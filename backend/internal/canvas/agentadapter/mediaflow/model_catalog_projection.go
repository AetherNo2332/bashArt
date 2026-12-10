package mediaflow

import (
	"encoding/json"
	"fmt"
)

type ModelGroupQuote struct {
	RowCount int               `json:"rowCount"`
	Complete bool              `json:"complete"`
	Quotes   []ModelGroupPrice `json:"quotes"`
}

type ModelGroupPrice struct {
	SelectionID        string `json:"selectionId"`
	RowCount           int    `json:"rowCount"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Estimated          bool   `json:"estimated"`
}

// GroupQuote projects candidate prices for a group of rows. Missing or
// unavailable quotes make coverage incomplete; they never become zero prices.
// Amounts decode directly into int64, without a floating-point intermediary.
func GroupQuote(catalog json.RawMessage, rowCount int) (*ModelGroupQuote, error) {
	if rowCount <= 0 {
		return nil, nil
	}
	var result *struct {
		Models []struct {
			SelectionID string `json:"selectionId"`
			Quote       *struct {
				Status             string `json:"status"`
				AmountMicrocredits int64  `json:"amountMicrocredits"`
				Estimated          bool   `json:"estimated"`
			} `json:"quote"`
		} `json:"models"`
	}
	if err := json.Unmarshal(catalog, &result); err != nil {
		return nil, err
	}
	if result == nil || len(result.Models) == 0 {
		return nil, nil
	}
	group := &ModelGroupQuote{RowCount: rowCount, Complete: true, Quotes: []ModelGroupPrice{}}
	for _, candidate := range result.Models {
		if candidate.Quote == nil || candidate.Quote.Status != "available" {
			group.Complete = false
			continue
		}
		amount, err := groupQuoteAmount(candidate.Quote.AmountMicrocredits, rowCount)
		if err != nil {
			return nil, err
		}
		group.Quotes = append(group.Quotes, ModelGroupPrice{SelectionID: candidate.SelectionID, RowCount: rowCount, AmountMicrocredits: amount, Estimated: candidate.Quote.Estimated})
	}
	if len(group.Quotes) == 0 {
		return nil, nil
	}
	return group, nil
}

func groupQuoteAmount(amount int64, rowCount int) (int64, error) {
	const maxAmount = int64(1<<63 - 1)
	if amount < 0 || amount > maxAmount/int64(rowCount) {
		return 0, fmt.Errorf("model group quote amount is out of range")
	}
	return amount * int64(rowCount), nil
}

// IntentSpecs shares the same normalization used by model_list and storyboard
// queries. Explicit false is retained; absent and nonpositive durations are omitted.
func IntentSpecs(args IntentArgs) (json.RawMessage, error) {
	return json.Marshal(cloudAgentModelIntentSpecs(args))
}
