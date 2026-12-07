package creationplatform

import (
	"testing"
	"time"
)

func quoteRequest() GenerationRequest {
	return GenerationRequest{
		ContractVersion: ContractVersion, Capability: CapabilityImage,
		Model:   ModelSelection{ChannelID: "channel", ModelKey: "model"},
		Prompt:  "海边日落", Business: BusinessRef{Application: "canvas", ProjectID: "project-1"},
		IdempotencyKey: "key-1", TraceID: "trace-1",
		Cost: CostAuthorization{QuoteHash: "quoted"},
	}
}

func TestNormalizeApplicationRejectsUnregisteredBusiness(t *testing.T) {
	for _, value := range []string{"canvas", " drama ", "ecommerce", "test"} {
		if _, err := NormalizeApplication(value); err != nil {
			t.Fatalf("NormalizeApplication(%q): %v", value, err)
		}
	}
	for _, value := range []string{"", "unknown"} {
		if _, err := NormalizeApplication(value); err == nil {
			t.Fatalf("NormalizeApplication(%q) should fail", value)
		}
	}
}

func TestIdempotencyReplayComparesFingerprint(t *testing.T) {
	if err := IdempotencyReplay("abc", "abc"); err != nil {
		t.Fatalf("same fingerprint should replay: %v", err)
	}
	err := IdempotencyReplay("abc", "def")
	platformErr, ok := AsError(err)
	if !ok || platformErr.Code != CodeIdempotencyConflict {
		t.Fatalf("different fingerprint = %v, want idempotency_conflict", err)
	}
}

func TestQuoteSpecFingerprintIgnoresKeyTraceCostAndBusiness(t *testing.T) {
	base := quoteRequest()
	baseline := QuoteSpecFingerprint(base)
	variants := []GenerationRequest{base, base, base, base}
	variants[0].IdempotencyKey = "another"
	variants[1].TraceID = "another-trace"
	variants[2].Cost = CostAuthorization{}
	variants[3].Business = BusinessRef{Application: "drama", ProjectID: "other"}
	for index, variant := range variants {
		if got := QuoteSpecFingerprint(variant); got != baseline {
			t.Fatalf("variant %d changed quote spec: %s != %s", index, got, baseline)
		}
	}
	changed := base
	changed.Prompt = "另一个提示词"
	if QuoteSpecFingerprint(changed) == baseline {
		t.Fatal("prompt change must change quote spec")
	}
}

func TestBuildQuoteBindsPriceSignatureAndSpec(t *testing.T) {
	req := quoteRequest()
	now := time.Unix(1_700_000_000, 0)
	pricing := PricingFacts{HasOrder: true, ModelLabel: "image-model", BillingMode: "token", Quantity: 2, AmountMicrocredits: 1200}
	quote := BuildQuote(req, "signature-a", pricing, now)
	if quote.BillingMode != "token" || quote.Quantity != 2 || quote.AmountMicrocredits != 1200 || !quote.Estimated {
		t.Fatalf("quote pricing = %+v", quote)
	}
	if !quote.ExpiresAt.Equal(now.Add(QuoteTTL)) {
		t.Fatalf("quote expiry = %v", quote.ExpiresAt)
	}
	if again := BuildQuote(req, "signature-a", pricing, now); again.QuoteHash != quote.QuoteHash {
		t.Fatal("same inputs must produce the same quote hash")
	}
	if other := BuildQuote(req, "signature-b", pricing, now); other.QuoteHash == quote.QuoteHash {
		t.Fatal("price signature must bind the quote hash")
	}
	changed := req
	changed.Prompt = "另一个提示词"
	if other := BuildQuote(changed, "signature-a", pricing, now); other.QuoteHash == quote.QuoteHash {
		t.Fatal("spec change must bind the quote hash")
	}
	if free := BuildQuote(req, "signature-a", PricingFacts{ModelLabel: "image-model"}, now); free.BillingMode != "free" || free.Quantity != 1 || free.AmountMicrocredits != 0 || free.Estimated {
		t.Fatalf("free quote = %+v", free)
	}
}

func TestWithinCostLimit(t *testing.T) {
	limit := int64(100)
	if !WithinCostLimit(100, &limit) {
		t.Fatal("amount equal to limit must pass")
	}
	if WithinCostLimit(101, &limit) {
		t.Fatal("amount above limit must fail")
	}
	if !WithinCostLimit(1<<62, nil) {
		t.Fatal("missing limit means uncapped")
	}
}
