package internal

import (
	"errors"
	"strings"
	"testing"
)

const validManifest = `{
  "api_version": "bashart.payment.channel/v1",
  "id": "test-channel",
  "label": "Test Channel",
  "icon": "test",
  "checkout_mode": "redirect",
  "checkout_mode_options": ["redirect", "qr_code"],
  "capabilities": {"query_order": true, "close_order": false, "trade_bill": false},
  "capabilities_by_version": {"0": {"query_order": true, "close_order": true, "trade_bill": false}},
  "settlement_currencies": ["CNY", "USD"],
  "identity_fields": ["appId"],
  "expiry_policy": {"min_minutes": 5, "default_minutes": 10, "max_minutes": 100},
  "configuration": {"fields": [
    {"name": "appId", "type": "text", "secret": false, "required": true},
    {"name": "apiKey", "type": "password", "secret": true, "required": true},
    {"name": "mode", "type": "select", "secret": false, "required": false, "default": "a", "options": ["a", "b"]}
  ]},
  "payment_methods": {"a": "A", "b": "B"},
  "methods_field": "mode",
  "notification": {
    "success_values": ["OK"],
    "closed_values": ["CD"],
    "signature_algorithm": "MD5",
    "signature_algorithms_by_version": {"0": "MD5"},
    "encryption_algorithm": "",
    "constant_time_compare": true,
    "timestamp_tolerance": 300,
    "success_response": {"status_code": 200, "content_type": "text/plain; charset=utf-8", "body": "success"},
    "failure_response": {"status_code": 400, "content_type": "text/plain; charset=utf-8", "body": "failure"}
  }
}`

func TestNewParsesValidManifest(t *testing.T) {
	parsed, err := New(Deps{Data: []byte(validManifest)})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	doc := parsed.Document
	if doc.APIVersion != APIVersion || doc.ID != "test-channel" || doc.Label != "Test Channel" {
		t.Fatalf("identity = %+v", doc)
	}
	if !doc.Capabilities.QueryOrder || doc.Capabilities.CloseOrder {
		t.Fatalf("capabilities = %+v", doc.Capabilities)
	}
	if overrides := doc.CapabilitiesByVersion["0"]; !overrides.CloseOrder || overrides.TradeBill {
		t.Fatalf("capabilities_by_version = %+v", overrides)
	}
	if len(doc.Configuration.Fields) != 3 || doc.Configuration.Fields[1].Type != "password" || !doc.Configuration.Fields[1].Secret {
		t.Fatalf("fields = %+v", doc.Configuration.Fields)
	}
	if doc.Notification.SuccessResponse.Body != "success" || doc.Notification.FailureResponse.StatusCode != 400 {
		t.Fatalf("notification = %+v", doc.Notification)
	}
}

func TestNewRejectsInvalidManifest(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{"not json", `{`},
		{"wrong api version", strings.Replace(validManifest, "bashart.payment.channel/v1", "bashart.protocol/v1", 1)},
		{"missing api version", strings.Replace(validManifest, `"api_version": "bashart.payment.channel/v1",`, "", 1)},
		{"empty id", strings.Replace(validManifest, `"id": "test-channel"`, `"id": ""`, 1)},
		{"unsupported field type", strings.Replace(validManifest, `"type": "text"`, `"type": "magic"`, 1)},
		{"secret on text field", strings.Replace(validManifest, `{"name": "appId", "type": "text", "secret": false`, `{"name": "appId", "type": "text", "secret": true`, 1)},
		{"select without options", strings.Replace(validManifest, `"default": "a", "options": ["a", "b"]`, `"default": "a"`, 1)},
		{"expiry min above default", strings.Replace(validManifest, `"min_minutes": 5`, `"min_minutes": 50`, 1)},
		{"expiry over max", strings.Replace(validManifest, `"max_minutes": 100`, `"max_minutes": 8`, 1)},
		{"empty success values", strings.Replace(validManifest, `"success_values": ["OK"]`, `"success_values": []`, 1)},
		{"unknown identity field", strings.Replace(validManifest, `"identity_fields": ["appId"]`, `"identity_fields": ["missing"]`, 1)},
		{"duplicate field name", strings.Replace(validManifest, `{"name": "apiKey", "type": "password", "secret": true, "required": true},`, `{"name": "appId", "type": "password", "secret": true, "required": true},`, 1)},
		{"unknown methods field", strings.Replace(validManifest, `"methods_field": "mode"`, `"methods_field": "missing"`, 1)},
		{"unknown payment method", strings.Replace(validManifest, `"a": "A", "b": "B"`, `"a": "A", "zz": "Z"`, 1)},
		{"checkout mode not in options", strings.Replace(validManifest, `"checkout_mode": "redirect"`, `"checkout_mode": "weird"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(Deps{Data: []byte(tc.payload)}); !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("err = %v, want ErrInvalidManifest", err)
			}
		})
	}
}
