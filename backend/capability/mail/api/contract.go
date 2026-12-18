// Package api is the public contract surface of the mail capability: one
// outbound delivery axis, one admission policy axis and the delivery-log DTO.
package api

import (
	"context"
	"time"

	mailmodel "bashart/backend/foundation/mail"
)

// Delivery is one outbound message handed to the mail capability. It is the
// business-neutral envelope aliased from foundation/mail so a consumer's api/
// contract can name the same type without importing this package (G2).
type Delivery = mailmodel.Delivery

// EmailLog is one row of the delivery log. Status is "sent" or "failed";
// Error keeps the transport error text of a failed send.
type EmailLog struct {
	ID        string
	UserID    string
	ToAddress string
	Template  string
	Subject   string
	Status    string
	Error     string
	CreatedAt time.Time
}

// Mail is the capability's public contract: the single way a message leaves
// the process, plus the email-domain admission policy. capability/mail.Module
// satisfies it; a consumer's narrow port with the same method shapes is
// satisfied by it with zero adapter (identity is the first consumer).
type Mail interface {
	Deliver(ctx context.Context, delivery Delivery) error
	EmailAllowed(ctx context.Context, email string) (bool, error)
}