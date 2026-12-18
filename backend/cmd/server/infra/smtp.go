package infra

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Environment variable names of the outbound mail transport. They are read only
// by LoadConfig; everything below the composition root receives values.
const (
	envSMTPHost     = "BASHART_SMTP_HOST"
	envSMTPPort     = "BASHART_SMTP_PORT"
	envSMTPUsername = "BASHART_SMTP_USERNAME"
	envSMTPPassword = "BASHART_SMTP_PASSWORD"
	envSMTPFrom     = "BASHART_SMTP_FROM"
)

// SMTPConfig describes the outbound mail transport. The block is all-or-nothing:
// Host, Port and From enable mail delivery; Username and Password are an optional
// pair (both empty means an unauthenticated relay). An entirely empty block
// means "mail is not configured" and disables the transport instead of pretending
// a code was sent.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// empty reports whether no SMTP setting was supplied at all. Whitespace-only
// values count as unset: a blank line in a deployment secret is not a server.
func (c SMTPConfig) empty() bool {
	return strings.TrimSpace(c.Host) == "" &&
		c.Port == 0 &&
		strings.TrimSpace(c.Username) == "" &&
		strings.TrimSpace(c.Password) == "" &&
		strings.TrimSpace(c.From) == ""
}

// validateSMTPConfig accepts the zero value (mail disabled) and rejects every
// half-configured shape. Port bounds are part of the check so a hand-built
// Config cannot skip what LoadConfig enforces.
func validateSMTPConfig(c SMTPConfig) error {
	if c.empty() {
		return nil
	}
	host := strings.TrimSpace(c.Host)
	from := strings.TrimSpace(c.From)
	username := strings.TrimSpace(c.Username)
	hasUsername := username != ""
	hasPassword := strings.TrimSpace(c.Password) != ""
	switch {
	case host == "":
		return fmt.Errorf("%w: SMTP.Host is required when any SMTP setting is set", ErrInvalidConfig)
	case strings.ContainsAny(host, " \t\r\n"):
		return fmt.Errorf("%w: SMTP.Host must not contain whitespace", ErrInvalidConfig)
	case c.Port < 1 || c.Port > 65535:
		return fmt.Errorf("%w: SMTP.Port must be between 1 and 65535", ErrInvalidConfig)
	case from == "":
		return fmt.Errorf("%w: SMTP.From is required when any SMTP setting is set", ErrInvalidConfig)
	case hasUsername != hasPassword:
		return fmt.Errorf("%w: SMTP.Username and SMTP.Password must be set together", ErrInvalidConfig)
	}
	if strings.ContainsAny(from, "\r\n") {
		return fmt.Errorf("%w: SMTP.From must not contain line breaks", ErrInvalidConfig)
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return fmt.Errorf("%w: SMTP.From is not a valid email address", ErrInvalidConfig)
	}
	if strings.ContainsAny(username, "\r\n") {
		return fmt.Errorf("%w: SMTP.Username must not contain line breaks", ErrInvalidConfig)
	}
	return nil
}

// normalizedSMTPConfig trims the fields that are identifiers; the password is
// kept verbatim because leading/trailing characters can be meaningful secrets.
func normalizedSMTPConfig(c SMTPConfig) SMTPConfig {
	c.Host = strings.TrimSpace(c.Host)
	c.Username = strings.TrimSpace(c.Username)
	c.From = strings.TrimSpace(c.From)
	return c
}

// smtpDialTimeout bounds one connection attempt. A caller context with an
// earlier deadline still wins (net.Dialer.DialContext honours ctx).
const smtpDialTimeout = 10 * time.Second

// SMTPMailer is the process-level mail transport: a thin adapter over net/smtp
// that turns one Send call into one RFC 5322 text/plain message. It holds only
// immutable configuration, so one instance is safe for concurrent use.
type SMTPMailer struct {
	cfg  SMTPConfig
	from string
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	// tlsConfig overrides the STARTTLS client configuration. Nil means "verify
	// the server certificate against the system roots for cfg.Host". Tests set
	// it to trust a local self-signed certificate; production never does.
	tlsConfig *tls.Config
}

// NewSMTPMailer builds the outbound mail adapter.
//
// An entirely empty config means mail is intentionally disabled and returns
// (nil, nil): the composition root then leaves capability/mail's Sender nil and
// the capability keeps failing closed (503) without writing a delivery-log row.
// Any partial block is an error, so a deployment cannot start half-configured
// and fail only at the first code send.
func NewSMTPMailer(cfg SMTPConfig) (*SMTPMailer, error) {
	if cfg.empty() {
		return nil, nil
	}
	if err := validateSMTPConfig(cfg); err != nil {
		return nil, err
	}
	cfg = normalizedSMTPConfig(cfg)
	parsed, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("%w: SMTP.From is not a valid email address", ErrInvalidConfig)
	}
	return &SMTPMailer{
		cfg:  cfg,
		from: parsed.Address,
		dial: (&net.Dialer{Timeout: smtpDialTimeout}).DialContext,
	}, nil
}

// Send delivers one plain-text message. It dials with the caller's context,
// honours its deadline (the connection deadline and a cancel hook both follow
// ctx), upgrades with STARTTLS when the server advertises it, authenticates with
// PLAIN when credentials are configured, then runs MAIL FROM / RCPT TO / DATA.
// No email address or subject is ever allowed to smuggle a header line.
func (m *SMTPMailer) Send(ctx context.Context, to, subject, body string) error {
	if m == nil || m.dial == nil {
		return fmt.Errorf("infra.smtp: mail transport is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("infra.smtp: send: %w", err)
	}
	toAddr, err := parseSMTPAddress("to", to)
	if err != nil {
		return err
	}
	if strings.ContainsAny(subject, "\r\n") {
		return fmt.Errorf("infra.smtp: subject must not contain line breaks")
	}
	message := m.message(toAddr, mime.QEncoding.Encode("utf-8", subject), body)

	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	conn, err := m.dial(ctx, "tcp", addr)
	if err != nil {
		return smtpSendError(ctx, "dial "+addr, err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// A cancelled context cannot interrupt a blocking read by itself; moving the
	// connection deadline to now makes the in-flight SMTP exchange return.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		return smtpSendError(ctx, "greeting", err)
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(m.startTLSConfig()); err != nil {
			return smtpSendError(ctx, "STARTTLS", err)
		}
	}
	if m.cfg.Username != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return fmt.Errorf("infra.smtp: %s does not advertise AUTH", addr)
		}
		auth := smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return smtpSendError(ctx, "AUTH", err)
		}
	}
	if err := client.Mail(m.from); err != nil {
		return smtpSendError(ctx, "MAIL FROM", err)
	}
	if err := client.Rcpt(toAddr); err != nil {
		return smtpSendError(ctx, "RCPT TO", err)
	}
	writer, err := client.Data()
	if err != nil {
		return smtpSendError(ctx, "DATA", err)
	}
	if _, err := io.WriteString(writer, message); err != nil {
		_ = writer.Close()
		return smtpSendError(ctx, "write message", err)
	}
	if err := writer.Close(); err != nil {
		return smtpSendError(ctx, "finish message", err)
	}
	if err := client.Quit(); err != nil {
		return smtpSendError(ctx, "QUIT", err)
	}
	return nil
}

// message renders the RFC 5322 message. The header block is fixed (no caller
// controlled header may be added) and the body is normalized to CRLF so the
// wire form is the same on every platform.
func (m *SMTPMailer) message(to, subjectHeader, body string) string {
	var b strings.Builder
	b.WriteString("From: " + m.from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + subjectHeader + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(normalizeCRLF(body))
	return b.String()
}

// startTLSConfig returns the TLS client settings for STARTTLS: system roots and
// SNI/hostname verification for the configured host unless a test injected its
// own trust anchors.
func (m *SMTPMailer) startTLSConfig() *tls.Config {
	if m.tlsConfig != nil {
		return m.tlsConfig.Clone()
	}
	return &tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}
}

// parseSMTPAddress turns a caller address into the bare addr-spec used for both
// the header and the SMTP envelope. Line breaks are rejected before parsing so
// nothing can append a second header or command.
func parseSMTPAddress(field, raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("infra.smtp: %s address must not contain line breaks", field)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("infra.smtp: %s address is required", field)
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil {
		return "", fmt.Errorf("infra.smtp: %s address is not valid", field)
	}
	return parsed.Address, nil
}

// smtpSendError classifies a failure. When the caller's context ended, the
// context error is the cause worth preserving: errors.Is(err,
// context.DeadlineExceeded) / context.Canceled keeps working for the caller even
// though the connection deadline is what unblocked the read. The connection
// deadline and the context timer can race by a few microseconds at the same
// instant, so a timeout observed at or after the context deadline is reported
// as context.DeadlineExceeded even if ctx.Err() has not been stamped yet.
func smtpSendError(ctx context.Context, stage string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("infra.smtp: %s: %w", stage, ctxErr)
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return fmt.Errorf("infra.smtp: %s: %w", stage, context.DeadlineExceeded)
	}
	return fmt.Errorf("infra.smtp: %s: %w", stage, err)
}

// normalizeCRLF canonicalises every line ending to CRLF, which is what RFC 5322
// and the SMTP DATA phase require. textproto's DotWriter adds the final CRLF and
// dot-stuffing, so the body here is not terminated.
func normalizeCRLF(text string) string {
	var b strings.Builder
	b.Grow(len(text) + 16)
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\r':
			b.WriteString("\r\n")
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
		case '\n':
			b.WriteString("\r\n")
		default:
			b.WriteByte(text[i])
		}
	}
	return b.String()
}
