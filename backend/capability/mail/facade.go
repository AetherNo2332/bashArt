// Package mail is the outbound mail capability: one delivery axis with a
// durable delivery log, recipient domain admission, and log retention.
// identity is the first consumer.
package mail

import "bashart/backend/capability/mail/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Mail     = api.Mail
	Delivery = api.Delivery
	EmailLog = api.EmailLog
)