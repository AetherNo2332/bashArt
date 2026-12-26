// Package common holds protocol-neutral primitives shared by the five channel
// adapters: integer money conversion, RSA/MD5 signing, body parsing, bounded
// HTTP I/O and SSRF-safe download redirects.
package common

import (
	"errors"
	"fmt"

	"bashart/backend/capability/payment/api"
)

// ErrUnsupported marks an operation that a channel protocol does not provide.
var ErrUnsupported = errors.New("payment gateway operation unsupported")

// Unsupported fails closed with an error classified as api.ErrGatewayUnavailable
// so the capability never mistakes a missing channel capability for "paid" or
// "closed".
func Unsupported(detail string) error {
	return fmt.Errorf("%w: %s: %w", api.ErrGatewayUnavailable, detail, ErrUnsupported)
}

// UnsupportedOperation marks an operation the channel protocol does not
// provide (for example a close on a channel without a cancel endpoint). It is
// classified as api.ErrUnsupportedOperation so the capability proceeds past
// the unsupported upstream stage instead of failing closed; it keeps the
// ErrUnsupported marker alongside the api sentinel.
func UnsupportedOperation(detail string) error {
	return fmt.Errorf("%w: %s: %w", api.ErrUnsupportedOperation, detail, ErrUnsupported)
}

// SignatureInvalid wraps api.ErrSignatureInvalid with a diagnostic detail.
func SignatureInvalid(detail string) error {
	return fmt.Errorf("%w: %s", api.ErrSignatureInvalid, detail)
}

// GatewayUnavailable wraps api.ErrGatewayUnavailable with a cause.
func GatewayUnavailable(detail string, cause error) error {
	if cause == nil {
		return fmt.Errorf("%w: %s", api.ErrGatewayUnavailable, detail)
	}
	return fmt.Errorf("%w: %s: %w", api.ErrGatewayUnavailable, detail, cause)
}
