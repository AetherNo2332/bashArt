// Package delivery owns one invariant: every Deliver call sends through the
// configured transport and appends exactly one delivery-log row recording the
// outcome (status sent/failed plus the transport error text). A failing log
// write after a successful send is reported, never hidden.
package delivery

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/mail/api"
)

// Ports is the ONE port surface of delivery: the delivery-log table and the
// outbound transport. Both are IO, both are faked in tests.
type Ports interface {
	LogDelivery(ctx context.Context, entry api.EmailLog) error
	Send(ctx context.Context, to, subject, body string) error
}

// Deps is the delivery invariant's dependency statement.
type Deps struct {
	Ports Ports
	Now   func() time.Time
	NewID func() (string, error)
}

// T is the delivery facade. It holds no state beyond the immutable Deps.
type T struct {
	ports Ports
	now   func() time.Time
	newID func() (string, error)
}

// New validates the ports.
func New(deps Deps) (*T, error) {
	if deps.Ports == nil || deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: delivery.Deps.Ports, Now and NewID are required", api.ErrInvalid)
	}
	return &T{ports: deps.Ports, now: deps.Now, newID: deps.NewID}, nil
}

// Deliver sends one message and records the outcome. A send failure is still
// logged (status "failed" with the error text) before the error is returned,
// so the delivery log is the complete audit trail of every attempt.
func (t *T) Deliver(ctx context.Context, delivery api.Delivery) error {
	status := "sent"
	sendErr := t.ports.Send(ctx, delivery.To, delivery.Subject, delivery.Body)
	if sendErr != nil {
		status = "failed"
	}
	id, idErr := t.newID()
	if idErr != nil {
		return fmt.Errorf("%w: delivery log id: %v", api.ErrUnavailable, idErr)
	}
	logErr := t.ports.LogDelivery(ctx, api.EmailLog{
		ID:         id,
		UserID:     delivery.UserID,
		ToAddress:  delivery.To,
		Template:   delivery.Template,
		Purpose:    delivery.Template,
		Subject:    delivery.Subject,
		Status:     status,
		Error:      errorText(sendErr),
		Reason:     errorText(sendErr),
		CreatedAt:  t.now(),
	})
	if sendErr != nil {
		return fmt.Errorf("%w: mail delivery failed: %v", api.ErrUnavailable, sendErr)
	}
	if logErr != nil {
		return fmt.Errorf("%w: delivery log write failed: %v", api.ErrUnavailable, logErr)
	}
	return nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}