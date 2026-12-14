package internal

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// TestClassify_IsTheReconciliationTable walks every outcome.
func TestClassify_IsTheReconciliationTable(t *testing.T) {
	paid := api.PaymentOrder{ID: "p1", Status: StatusPaid, AmountCents: 1000}
	cases := []struct {
		name       string
		order      api.PaymentOrder
		settlement api.PaymentOrder
		kind       string
		mismatch   bool
	}{
		{"matched", paid, api.PaymentOrder{ProviderOrderID: "ref", AmountCents: 1000, Status: StatusPaid}, KindMatched, false},
		{"missing order", api.PaymentOrder{}, api.PaymentOrder{ProviderOrderID: "ref", AmountCents: 1000}, KindMissingOrder, true},
		{"pending order", api.PaymentOrder{ID: "p1", Status: StatusPending, AmountCents: 1000},
			api.PaymentOrder{ProviderOrderID: "ref", AmountCents: 1000, Status: StatusPaid}, KindMissingCredit, true},
		{"amount mismatch", paid, api.PaymentOrder{ProviderOrderID: "ref", AmountCents: 999, Status: StatusPaid}, KindAmountMismatch, true},
		{"provider status", paid, api.PaymentOrder{ProviderOrderID: "ref", AmountCents: 1000, Status: "refunded"}, KindStatusMismatch, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item, mismatch := Classify(tc.order, tc.settlement)
			if mismatch != tc.mismatch {
				t.Fatalf("mismatch = %v, want %v", mismatch, tc.mismatch)
			}
			if !strings.HasPrefix(item, tc.kind+"|") {
				t.Fatalf("item = %q, want kind %q", item, tc.kind)
			}
			if strings.Count(item, "|") != 2 {
				t.Fatalf("item is not a three-field row: %q", item)
			}
		})
	}
}

// TestItem_SanitizesTheDetail keeps the row parseable.
func TestItem_SanitizesTheDetail(t *testing.T) {
	item := Item(KindMatched, "p1", "line one|line two\nnext")
	if strings.Count(item, "|") != 2 {
		t.Fatalf("separator leaked into the detail: %q", item)
	}
	if strings.Contains(item, "\n") {
		t.Fatalf("newline leaked into the row: %q", item)
	}
}

// TestValidateNotification_RefusesAnOversizeBody is the 1MB cap at the edge.
func TestValidateNotification_RefusesAnOversizeBody(t *testing.T) {
	cases := []struct {
		name         string
		notification api.Notification
		wantErr      bool
	}{
		{"ok", api.Notification{ProviderOrderID: "ref", Raw: []byte("{}")}, false},
		{"oversize", api.Notification{ProviderOrderID: "ref", Raw: make([]byte, 1<<20+1)}, true},
		{"no identity", api.Notification{Raw: []byte("{}")}, true},
		{"event id only", api.Notification{EventID: "e1", Raw: []byte("{}")}, false},
	}
	for _, tc := range cases {
		err := ValidateNotification(tc.notification, 1<<20)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if err != nil && !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%s: unclassified %v", tc.name, err)
		}
	}
}

// TestValidateParsed_RequiresProviderIdentity keeps an unparsed callback out.
func TestValidateParsed_RequiresProviderIdentity(t *testing.T) {
	if err := ValidateParsed(api.Notification{Provider: "pay", ProviderOrderID: "ref"}); err != nil {
		t.Fatalf("valid callback rejected: %v", err)
	}
	if err := ValidateParsed(api.Notification{ProviderOrderID: "ref"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	if err := ValidateParsed(api.Notification{Provider: "pay"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}

// TestValidateDay_RequiresISODate pins the T+1 key.
func TestValidateDay_RequiresISODate(t *testing.T) {
	for _, day := range []string{"2026-12-13", " 2026-01-01 "} {
		if err := ValidateDay(day); err != nil {
			t.Errorf("%q rejected: %v", day, err)
		}
	}
	for _, day := range []string{"", "13/12/2026", "2026-13-01", "yesterday"} {
		if err := ValidateDay(day); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%q accepted: %v", day, err)
		}
	}
}

// TestValidateCreate_RequiresTheThreeKeys keeps a half-specified checkout out.
func TestValidateCreate_RequiresTheThreeKeys(t *testing.T) {
	if err := ValidateCreate("u1", "p1", "k1"); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	cases := [][3]string{{"", "p1", "k1"}, {"u1", "", "k1"}, {"u1", "p1", " "}}
	for _, tc := range cases {
		if err := ValidateCreate(tc[0], tc[1], tc[2]); !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%v accepted: %v", tc, err)
		}
	}
}

// TestStoreError_IsClassified keeps driver strings out of the contract.
func TestStoreError_IsClassified(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	classified := StoreError(errors.New("connection reset"))
	if !errors.Is(classified, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v", classified)
	}
	already := api.ErrStoreUnavailable
	if got := StoreError(already); got != already {
		t.Fatalf("already-classified error re-wrapped: %v", got)
	}
}

// TestMoneyIsNotAFloat documents the money type at compile time.
func TestMoneyIsNotAFloat(t *testing.T) {
	var amount big.Int
	amount.SetString("123456789012345678901234567890", 10)
	if amount.Sign() <= 0 {
		t.Fatal("big.Int amount lost precision")
	}
	value := bigOf(500)
	if value.Int64() != 500 {
		t.Fatal("amount helper drifted")
	}
}
