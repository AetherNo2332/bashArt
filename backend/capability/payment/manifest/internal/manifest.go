// Package internal holds the parsed model and the fail-closed validation for
// one payment channel declaration. It is pure: no IO, no net/http, no database.
package internal

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidManifest is returned for any declaration that fails validation.
var ErrInvalidManifest = errors.New("invalid payment channel manifest")

// APIVersion is the only accepted declaration version.
const APIVersion = "bashart.payment.channel/v1"

// Deps is the raw manifest document.
type Deps struct {
	Data []byte
}

// T is a parsed and validated payment channel declaration.
type T struct {
	Document Document
}

// Document is the full typed declaration of one payment channel.
type Document struct {
	APIVersion            string                  `json:"api_version"`
	ID                    string                  `json:"id"`
	Label                 string                  `json:"label"`
	Icon                  string                  `json:"icon"`
	CheckoutMode          string                  `json:"checkout_mode"`
	CheckoutModeOptions   []string                `json:"checkout_mode_options"`
	Capabilities          Capabilities            `json:"capabilities"`
	CapabilitiesByVersion map[string]Capabilities `json:"capabilities_by_version"`
	SettlementCurrencies  []string                `json:"settlement_currencies"`
	IdentityFields        []string                `json:"identity_fields"`
	ExpiryPolicy          ExpiryPolicy            `json:"expiry_policy"`
	Configuration         Configuration           `json:"configuration"`
	PaymentMethods        map[string]string       `json:"payment_methods"`
	MethodsField          string                  `json:"methods_field"`
	Notification          Notification            `json:"notification"`
}

// Capabilities is the order-operation support of a channel.
type Capabilities struct {
	QueryOrder bool `json:"query_order"`
	CloseOrder bool `json:"close_order"`
	TradeBill  bool `json:"trade_bill"`
}

// Configuration declares the admin form fields of a channel.
type Configuration struct {
	Fields []Field `json:"fields"`
}

// Field is one configuration field. Name stays camelCase because it is the
// persisted configuration storage key.
type Field struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Secret   bool     `json:"secret"`
	Required bool     `json:"required"`
	Default  string   `json:"default,omitempty"`
	Options  []string `json:"options,omitempty"`
}

// ExpiryPolicy bounds the auto-close minutes of an order.
type ExpiryPolicy struct {
	MinMinutes     int `json:"min_minutes"`
	DefaultMinutes int `json:"default_minutes"`
	MaxMinutes     int `json:"max_minutes"`
}

// Notification is the callback vocabulary and response contract.
type Notification struct {
	SuccessValues                []string          `json:"success_values"`
	ClosedValues                 []string          `json:"closed_values"`
	SignatureAlgorithm           string            `json:"signature_algorithm"`
	SignatureAlgorithmsByVersion map[string]string `json:"signature_algorithms_by_version"`
	EncryptionAlgorithm          string            `json:"encryption_algorithm"`
	ConstantTimeCompare          bool              `json:"constant_time_compare"`
	TimestampTolerance           int               `json:"timestamp_tolerance"`
	SuccessResponse              Response          `json:"success_response"`
	FailureResponse              Response          `json:"failure_response"`
}

// Response is the HTTP response a callback must return.
type Response struct {
	StatusCode  int    `json:"status_code"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

// New parses and validates one manifest document.
func New(deps Deps) (*T, error) {
	var doc Document
	if err := json.Unmarshal(deps.Data, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode: %v", ErrInvalidManifest, err)
	}
	if err := validate(&doc); err != nil {
		return nil, err
	}
	return &T{Document: doc}, nil
}

func validate(doc *Document) error {
	if doc.APIVersion != APIVersion {
		return fmt.Errorf("%w: api_version must be %q, got %q", ErrInvalidManifest, APIVersion, doc.APIVersion)
	}
	if strings.TrimSpace(doc.ID) == "" {
		return fmt.Errorf("%w: id is required", ErrInvalidManifest)
	}
	if strings.TrimSpace(doc.Label) == "" {
		return fmt.Errorf("%w: label is required", ErrInvalidManifest)
	}
	if len(doc.CheckoutModeOptions) == 0 {
		return fmt.Errorf("%w: checkout_mode_options is required", ErrInvalidManifest)
	}
	if !contains(doc.CheckoutModeOptions, doc.CheckoutMode) {
		return fmt.Errorf("%w: checkout_mode %q is not in checkout_mode_options", ErrInvalidManifest, doc.CheckoutMode)
	}
	if len(doc.SettlementCurrencies) == 0 {
		return fmt.Errorf("%w: settlement_currencies is required", ErrInvalidManifest)
	}
	if len(doc.IdentityFields) == 0 {
		return fmt.Errorf("%w: identity_fields is required", ErrInvalidManifest)
	}
	for version := range doc.CapabilitiesByVersion {
		if strings.TrimSpace(version) == "" {
			return fmt.Errorf("%w: capabilities_by_version has an empty version key", ErrInvalidManifest)
		}
	}

	expiry := doc.ExpiryPolicy
	if expiry.MinMinutes < 0 || expiry.MaxMinutes <= 0 ||
		expiry.MinMinutes > expiry.DefaultMinutes || expiry.DefaultMinutes > expiry.MaxMinutes {
		return fmt.Errorf("%w: expiry_policy must satisfy 0 <= min <= default <= max with max > 0", ErrInvalidManifest)
	}

	if len(doc.Configuration.Fields) == 0 {
		return fmt.Errorf("%w: configuration.fields is required", ErrInvalidManifest)
	}
	fieldNames := make(map[string]bool, len(doc.Configuration.Fields))
	for i := range doc.Configuration.Fields {
		field := &doc.Configuration.Fields[i]
		if strings.TrimSpace(field.Name) == "" {
			return fmt.Errorf("%w: field %d has empty name", ErrInvalidManifest, i)
		}
		if fieldNames[field.Name] {
			return fmt.Errorf("%w: duplicate field %q", ErrInvalidManifest, field.Name)
		}
		fieldNames[field.Name] = true
		switch field.Type {
		case "text", "password", "textarea", "select", "tags-multiselect":
		default:
			return fmt.Errorf("%w: field %q has unsupported type %q", ErrInvalidManifest, field.Name, field.Type)
		}
		if field.Secret && field.Type != "password" && field.Type != "textarea" {
			return fmt.Errorf("%w: secret field %q must use password or textarea", ErrInvalidManifest, field.Name)
		}
		if (field.Type == "select" || field.Type == "tags-multiselect") && len(field.Options) == 0 {
			return fmt.Errorf("%w: field %q of type %s requires options", ErrInvalidManifest, field.Name, field.Type)
		}
	}
	for _, identity := range doc.IdentityFields {
		if !fieldNames[identity] {
			return fmt.Errorf("%w: identity field %q is not declared in configuration.fields", ErrInvalidManifest, identity)
		}
	}

	if doc.MethodsField != "" {
		field, ok := findField(doc.Configuration.Fields, doc.MethodsField)
		if !ok || (field.Type != "select" && field.Type != "tags-multiselect") {
			return fmt.Errorf("%w: methods_field %q must reference a select or tags-multiselect field", ErrInvalidManifest, doc.MethodsField)
		}
		for method := range doc.PaymentMethods {
			if !contains(field.Options, method) {
				return fmt.Errorf("%w: payment method %q is not in methods_field options", ErrInvalidManifest, method)
			}
		}
	}

	notification := doc.Notification
	if len(notification.SuccessValues) == 0 {
		return fmt.Errorf("%w: notification.success_values is required", ErrInvalidManifest)
	}
	if strings.TrimSpace(notification.SignatureAlgorithm) == "" {
		return fmt.Errorf("%w: notification.signature_algorithm is required", ErrInvalidManifest)
	}
	if notification.SuccessResponse.StatusCode <= 0 || notification.FailureResponse.StatusCode <= 0 {
		return fmt.Errorf("%w: notification responses require a positive status_code", ErrInvalidManifest)
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func findField(fields []Field, name string) (Field, bool) {
	for _, field := range fields {
		if field.Name == name {
			return field, true
		}
	}
	return Field{}, false
}
