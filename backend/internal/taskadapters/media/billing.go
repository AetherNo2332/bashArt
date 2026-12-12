package media

import (
	"errors"

	"yingce/backend/internal/model"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

// BillingHost is the billing coordinator capability set used by media
// settlement. *taskruntime.BillingCoordinator satisfies it directly.
type BillingHost interface {
	CheckRetryEligibility(string) error
	BillingOrder(string) (*model.BillingOrder, error)
	RestoreRefundedBilling(string, string) error
	SettleBilling(string, string) error
	MarkBillingUncertain(string, string) error
}

// Billing adapts the billing coordinator to the media billing port.
type Billing struct{ host BillingHost }

var _ taskapp.MediaBillingPort = Billing{}

// NewBilling rejects a missing coordinator instead of degrading settlement.
func NewBilling(host BillingHost) (taskapp.MediaBillingPort, error) {
	if host == nil {
		return nil, taskapp.ErrMediaUnavailable
	}
	return Billing{host: host}, nil
}

func (b Billing) CheckRetryEligibility(id string) error {
	err := b.host.CheckRetryEligibility(id)
	// Preserve the underlying identity and expose the media semantic sentinel.
	if errors.Is(err, taskruntime.ErrBillingReview) {
		return wrapError(err, taskapp.ErrMediaBillingReview)
	}
	return err
}
func (b Billing) BillingOrder(id string) (*model.BillingOrder, error) {
	return b.host.BillingOrder(id)
}
func (b Billing) RestoreRefundedBilling(id, request string) error {
	return b.host.RestoreRefundedBilling(id, request)
}
func (b Billing) SettleBilling(id, request string) error {
	return b.host.SettleBilling(id, request)
}
func (b Billing) MarkBillingUncertain(id, reason string) error {
	return b.host.MarkBillingUncertain(id, reason)
}

// errorTarget keeps cause reachable through errors.Unwrap while reporting the
// media sentinel from errors.Is. It mirrors the task store identity wrapper
// without importing the persistence package.
type errorTarget struct{ cause, target error }

func (e *errorTarget) Error() string        { return e.cause.Error() }
func (e *errorTarget) Unwrap() error        { return e.cause }
func (e *errorTarget) Is(target error) bool { return target == e.target }

// wrapError keeps cause reachable while reporting target from errors.Is.
func wrapError(err, target error) error {
	if err == nil {
		return nil
	}
	return &errorTarget{cause: err, target: target}
}
