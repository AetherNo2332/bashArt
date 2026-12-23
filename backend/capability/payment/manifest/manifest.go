// axis: payment.manifest | root: T

// Package manifest parses and validates one payment channel declaration.
// Parsing is pure: the document is supplied as bytes, never read from disk,
// network or database.
package manifest

import (
	"bashart/backend/capability/payment/manifest/internal"
)

// Deps is the declarative payment channel manifest document supplied by an
// installer.
type Deps struct {
	Data []byte
}

// T is a parsed and validated payment channel declaration.
type T struct {
	inner *internal.T
}

// New validates and parses one payment channel manifest document.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Data: deps.Data})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Capabilities is the order-operation support of a channel.
type Capabilities = internal.Capabilities

// Field is one configuration field; Name is the persisted storage key.
type Field = internal.Field

// ExpiryPolicy bounds the auto-close minutes of an order.
type ExpiryPolicy = internal.ExpiryPolicy

// Response is the HTTP response a callback must return.
type Response = internal.Response

// Notification is the callback vocabulary and response contract.
type Notification = internal.Notification

// APIVersion returns the declaration API version.
func (t *T) APIVersion() string { return t.inner.Document.APIVersion }

// ID returns the globally unique channel id.
func (t *T) ID() string { return t.inner.Document.ID }

// Label returns the human-readable channel label.
func (t *T) Label() string { return t.inner.Document.Label }

// Icon returns the channel icon key.
func (t *T) Icon() string { return t.inner.Document.Icon }

// CheckoutMode returns the default checkout mode.
func (t *T) CheckoutMode() string { return t.inner.Document.CheckoutMode }

// CheckoutModeOptions returns the supported checkout modes.
func (t *T) CheckoutModeOptions() []string {
	return append([]string(nil), t.inner.Document.CheckoutModeOptions...)
}

// Capabilities returns the default order-operation support.
func (t *T) Capabilities() Capabilities { return t.inner.Document.Capabilities }

// CapabilitiesByVersion returns version-specific capability overrides.
func (t *T) CapabilitiesByVersion() map[string]Capabilities {
	source := t.inner.Document.CapabilitiesByVersion
	out := make(map[string]Capabilities, len(source))
	for version, capabilities := range source {
		out[version] = capabilities
	}
	return out
}

// SettlementCurrencies returns the currencies the channel can settle in.
func (t *T) SettlementCurrencies() []string {
	return append([]string(nil), t.inner.Document.SettlementCurrencies...)
}

// IdentityFields returns the configuration fields that identify a merchant.
func (t *T) IdentityFields() []string {
	return append([]string(nil), t.inner.Document.IdentityFields...)
}

// ExpiryPolicy returns the auto-close minute bounds.
func (t *T) ExpiryPolicy() ExpiryPolicy { return t.inner.Document.ExpiryPolicy }

// Fields returns the configuration fields of the admin form.
func (t *T) Fields() []Field {
	return append([]Field(nil), t.inner.Document.Configuration.Fields...)
}

// PaymentMethods returns the payment method label map.
func (t *T) PaymentMethods() map[string]string {
	source := t.inner.Document.PaymentMethods
	out := make(map[string]string, len(source))
	for method, label := range source {
		out[method] = label
	}
	return out
}

// MethodsField returns the configuration field declaring the payment methods.
func (t *T) MethodsField() string { return t.inner.Document.MethodsField }

// Notification returns the callback vocabulary and response contract.
func (t *T) Notification() Notification {
	result := t.inner.Document.Notification
	result.SuccessValues = append([]string(nil), result.SuccessValues...)
	result.ClosedValues = append([]string(nil), result.ClosedValues...)
	result.SignatureAlgorithmsByVersion = cloneStringMap(result.SignatureAlgorithmsByVersion)
	return result
}

func cloneStringMap(source map[string]string) map[string]string {
	out := make(map[string]string, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
