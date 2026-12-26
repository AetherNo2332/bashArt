package manifest

import (
	"testing"

	"bashart/backend/capability/payment/manifests"
)

func TestAllShippedChannelDeclarationsParse(t *testing.T) {
	documents := manifests.Documents()
	if len(documents) != 5 {
		t.Fatalf("Documents count = %d, want 5", len(documents))
	}
	seen := map[string]bool{}
	for i, document := range documents {
		parsed, err := New(Deps{Data: document})
		if err != nil {
			t.Fatalf("Documents[%d]: %v", i, err)
		}
		id := parsed.ID()
		if id == "" || seen[id] {
			t.Fatalf("Documents[%d] id = %q, unique=%v", i, id, !seen[id])
		}
		seen[id] = true
		if len(parsed.Fields()) == 0 || len(parsed.IdentityFields()) == 0 {
			t.Fatalf("%s has no fields or identity fields", id)
		}
		if len(parsed.Notification().SuccessValues) == 0 {
			t.Fatalf("%s has no notification success values", id)
		}
	}
}

func TestVersionSpecificCapabilitiesAndMethodsAreExposed(t *testing.T) {
	byID := map[string]*T{}
	for _, document := range manifests.Documents() {
		parsed, err := New(Deps{Data: document})
		if err != nil {
			t.Fatal(err)
		}
		byID[parsed.ID()] = parsed
	}

	epay := byID["epay"]
	if epay == nil {
		t.Fatal("epay declaration missing")
	}
	overrides := epay.CapabilitiesByVersion()
	if len(overrides) != 2 || !overrides["0"].QueryOrder || overrides["1"].QueryOrder {
		t.Fatalf("epay capabilities_by_version = %+v", overrides)
	}
	// epay has no upstream cancel endpoint in either shipped version: the local
	// administrator close still proceeds, it just cannot invalidate the channel
	// checkout upstream.
	if epay.Capabilities().CloseOrder || overrides["0"].CloseOrder || overrides["1"].CloseOrder {
		t.Fatalf("epay capabilities = %+v, by version = %+v: close_order must be unsupported in every version",
			epay.Capabilities(), overrides)
	}
	if epay.MethodsField() != "payTypes" || epay.PaymentMethods()["usdt"] != "USDT" {
		t.Fatalf("epay methods = %q, %+v", epay.MethodsField(), epay.PaymentMethods())
	}
	if !epay.Notification().ConstantTimeCompare || epay.Notification().SignatureAlgorithmsByVersion["1"] != "RSA2" {
		t.Fatalf("epay notification = %+v", epay.Notification())
	}

	wechat := byID["wechat-native"]
	if wechat == nil || wechat.Notification().TimestampTolerance != 300 || wechat.CheckoutMode() != "qr_code" {
		t.Fatalf("wechat declaration = %+v", wechat)
	}

	xunhupay := byID["xunhupay-aggregate"]
	if xunhupay == nil || xunhupay.Capabilities().CloseOrder || len(xunhupay.Notification().ClosedValues) != 1 {
		t.Fatalf("xunhupay declaration = %+v", xunhupay)
	}
}

func TestFacadeAccessorsReturnCopies(t *testing.T) {
	parsed, err := New(Deps{Data: manifests.Documents()[0]})
	if err != nil {
		t.Fatal(err)
	}
	options := parsed.CheckoutModeOptions()
	options[0] = "mutated"
	if parsed.CheckoutModeOptions()[0] == "mutated" {
		t.Fatal("CheckoutModeOptions leaked internal slice")
	}
	methods := parsed.PaymentMethods()
	methods["mutated"] = "x"
	if _, exists := parsed.PaymentMethods()["mutated"]; exists {
		t.Fatal("PaymentMethods leaked internal map")
	}
}
