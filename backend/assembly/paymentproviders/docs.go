// Package paymentproviders holds the in-process Go implementations of the five
// payment channel protocols declared in capability/payment/manifests. Each
// subpackage exposes New(Deps) (api.Gateway, error) and never reaches a
// database, a plugin runtime, or a process environment variable: decrypted
// credentials arrive through Deps.Credentials as camelCase manifest field names.
//
// Money is carried as integer cents (api.PaymentOrder.AmountCents / PaidCents)
// and converted to yuan only where a wire protocol demands it. Every signature
// canonical is built from decoded parameter values without URL-encoding them;
// encoding happens only when a request is placed on the wire. Bad signatures
// are classified with api.ErrSignatureInvalid, unsupported operations with
// api.ErrGatewayUnavailable (wrapped with common.ErrUnsupported).
//
// WeChat V3 callbacks carry their verification headers in
// api.Notification.Signature as a JSON object:
// {"timestamp":"...","nonce":"...","signature":"...","serial":"..."}.
// The HTTP surface must forward those four Wechatpay-* headers there because
// api.Notification has no header map; an empty or malformed envelope fails
// closed with api.ErrSignatureInvalid.
package paymentproviders
