// axis: mail.delivery | root: T

// Package delivery enforces one invariant: every Deliver call sends through the
// transport resolved for that attempt and appends exactly one delivery-log row
// recording the outcome (status sent/failed, the failing/success stage, the
// round-trip duration, the SMTP host and the transport error text). A failing
// log write after a successful send is reported, never hidden.
package delivery

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/mail/api"
	mailmodel "bashart/backend/foundation/mail"
)

// Ports is the ONE port surface of delivery: the delivery-log table. The
// outbound transport is handed in per call by the module, after it resolved the
// persisted mail_config row, so the transport choice and the attempt are one
// consistent snapshot.
type Ports interface {
	LogDelivery(ctx context.Context, entry api.EmailLog) error
}

// Sender is the per-attempt outbound transport delivery needs: one Send call
// delivers one plain-text message and may return a *foundation/mail.SendError
// carrying the failed stage. The module resolves the persisted config and
// supplies an implementation; delivery never names the capability's Deps ports.
type Sender interface {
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

// Deliver sends one message through the supplied sender and records the
// outcome: status, the stage the attempt completed or failed at, the elapsed
// time and the SMTP host that was targeted. A send failure is still logged
// (status "failed" with the error text) before the error is returned, so the
// delivery log is the complete audit trail of every attempt.
func (t *T) Deliver(ctx context.Context, sender Sender, smtpHost string, delivery api.Delivery) error {
	if sender == nil {
		return fmt.Errorf("%w: mail transport is not configured", api.ErrUnavailable)
	}
	started := t.now()
	sendErr := sender.Send(ctx, delivery.To, delivery.Subject, delivery.Body)
	elapsed := t.now().Sub(started)
	if elapsed < 0 {
		elapsed = 0
	}
	status := api.StatusSent
	stage := mailmodel.StageComplete
	if sendErr != nil {
		status = api.StatusFailed
		stage = mailmodel.StageOf(sendErr)
		if stage == "" {
			stage = mailmodel.StageSend
		}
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
		Stage:      stage,
		DurationMS: elapsed.Milliseconds(),
		SMTPHost:   smtpHost,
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
