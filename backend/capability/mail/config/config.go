// Package config owns the admin mail-transport configuration invariant:
// normalize and validate one saved request, keep the credential when the
// request leaves it empty, and project the secret-free display shape. It holds
// no IO: persistence and the clock are handed in by the module.
package config

import (
	"fmt"
	"net/mail"
	"strings"
	"time"

	"bashart/backend/capability/mail/api"
)

// Encryption modes accepted on the admin config.
const (
	EncryptionNone     = "none"
	EncryptionStartTLS = "starttls"
	EncryptionTLS      = "tls"
)

// Deps is the config invariant's dependency statement. It is a pure value
// package: there is no external IO capability to inject.
type Deps struct{}

// T is the config facade. It holds no state beyond the immutable Deps.
type T struct{}

// New validates the dependency statement and returns the config facade.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Merge applies req onto the persisted row: an empty password keeps the stored
// credential; the rest is normalized, the resulting config validated, and the
// audit timestamps are stamped with now. A validation failure returns an
// api.ErrInvalid-wrapped error and leaves no row written.
func (t *T) Merge(current api.ConfigRow, req api.AdminConfigRequest, actor string, now time.Time) (api.ConfigRow, error) {
	row := api.ConfigRow{
		Enabled:    req.Enabled,
		Host:       strings.TrimSpace(req.Host),
		Port:       req.Port,
		Username:   strings.TrimSpace(req.Username),
		Password:   req.Password,
		Encryption: normalizeEncryption(req.Encryption),
		FromEmail:  strings.TrimSpace(req.FromEmail),
		FromName:   strings.TrimSpace(req.FromName),
		UpdatedBy:  actor,
		CreatedAt:  current.CreatedAt,
		UpdatedAt:  now,
	}
	if row.Password == "" {
		row.Password = current.Password
	}
	if err := validate(row); err != nil {
		return api.ConfigRow{}, err
	}
	return row, nil
}

// Project strips the credential and returns the public display shape. The
// password never leaves the store port; the projection only reports presence.
func (t *T) Project(row api.ConfigRow) api.AdminConfig {
	return api.AdminConfig{
		Enabled:     row.Enabled,
		Host:        row.Host,
		Port:        row.Port,
		Username:    row.Username,
		Encryption:  row.Encryption,
		FromEmail:   row.FromEmail,
		FromName:    row.FromName,
		HasPassword: row.Password != "",
		UpdatedBy:   row.UpdatedBy,
		Revision:    row.Revision,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func normalizeEncryption(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case EncryptionStartTLS:
		return EncryptionStartTLS
	case EncryptionTLS:
		return EncryptionTLS
	default:
		return EncryptionNone
	}
}

func validate(row api.ConfigRow) error {
	if !row.Enabled {
		return nil
	}
	if row.Host == "" {
		return fmt.Errorf("%w: host is required when mail is enabled", api.ErrInvalid)
	}
	if strings.ContainsAny(row.Host, " \t\r\n") {
		return fmt.Errorf("%w: host must not contain whitespace", api.ErrInvalid)
	}
	if row.Port < 1 || row.Port > 65535 {
		return fmt.Errorf("%w: port must be between 1 and 65535", api.ErrInvalid)
	}
	if row.FromEmail == "" {
		return fmt.Errorf("%w: from email is required when mail is enabled", api.ErrInvalid)
	}
	if _, err := mail.ParseAddress(row.FromEmail); err != nil {
		return fmt.Errorf("%w: from email is not a valid address", api.ErrInvalid)
	}
	if strings.ContainsAny(row.FromName, "\r\n") {
		return fmt.Errorf("%w: from name must not contain line breaks", api.ErrInvalid)
	}
	if (row.Username != "") != (row.Password != "") {
		return fmt.Errorf("%w: username and password must be set together", api.ErrInvalid)
	}
	return nil
}
