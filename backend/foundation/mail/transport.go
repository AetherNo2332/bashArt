package mail

import (
	"context"
	"errors"
)

// Transport stage names recorded on a delivery attempt. The failed stage names
// mirror the legacy admin meaning (connect / greeting / starttls / auth /
// mail_from / rcpt_to / data / write_body / finish_data / quit); complete is
// the successful end state and send is the fallback for a transport error that
// did not report a stage.
const (
	StageValidate   = "validate"
	StageConnect    = "connect"
	StageConnectTLS = "connect_tls"
	StageGreeting   = "greeting"
	StageSTARTTLS   = "starttls"
	StageAuth       = "auth"
	StageMailFrom   = "mail_from"
	StageRcptTo     = "rcpt_to"
	StageData       = "data"
	StageWriteBody  = "write_body"
	StageFinishData = "finish_data"
	StageQuit       = "quit"
	StageComplete   = "complete"
	StageSend       = "send"
)

// TransportConfig is the complete SMTP transport configuration the mail
// capability resolves from the persisted admin row for one delivery attempt.
// It is business-neutral pure data so the process-level SMTP adapter can be
// built from it without importing any capability package.
type TransportConfig struct {
	Host       string
	Port       int
	Username   string
	Password   string
	Encryption string
	From       string
}

// Sender is the outbound transport port: one Send call delivers one plain-text
// message. The transport is built per delivery attempt from the persisted
// mail_config row; a nil Sender means the transport is not available and the
// caller fails closed before writing a delivery-log row.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// SenderFactory builds one outbound transport from a persisted configuration.
// The process shell implements it over the concrete SMTP adapter; the mail
// capability resolves the row and calls the factory on every attempt so an
// admin save takes effect immediately without a restart.
type SenderFactory func(cfg TransportConfig) (Sender, error)

// SendError is a transport failure tagged with the stage it failed at. The
// delivery log records Stage verbatim; Error/Unwrap keep the original cause so
// errors.Is for context cancellation/deadline keeps working.
type SendError struct {
	Stage string
	Err   error
}

func (e *SendError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return e.Stage
	}
	return e.Err.Error()
}

func (e *SendError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// StageOf extracts the transport stage carried by err, or "" when err is not a
// failed stage report.
func StageOf(err error) string {
	var sendErr *SendError
	if errors.As(err, &sendErr) {
		return sendErr.Stage
	}
	return ""
}
