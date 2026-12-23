package store

// Channel configuration and settings persistence. The store owns the two
// payment tables and speaks the neutral foundation/tx DB port; the capability
// owns validation, sealing and masking. A configuration version is immutable:
// Save appends a new (channel_id, version) row and never updates an old one.

import (
	"context"
	"strconv"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// configVersionID derives the primary key of an immutable config version. It
// is content-addressed by (channel, version) so a replay of the same version
// collides on the unique index rather than writing a second row.
func configVersionID(channelID string, version int) string {
	return id.HashHex("payment.channel.config.row", channelID, strconv.Itoa(version))
}

// List returns the newest version of every channel that has one, ordered by
// channel id. The correlated MAX subquery keeps only the current version of
// each channel; older versions stay in the table for callback pinning.
func (s *S) List(ctx context.Context) ([]api.ChannelConfigRecord, error) {
	rows, err := s.db.Query(ctx, s.sql(selectCurrentChannelConfigsSQL))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]api.ChannelConfigRecord, 0)
	for rows.Next() {
		record, scanErr := scanChannelConfig(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

// Get returns the newest stored version of one channel. An unknown channel is
// the zero record (ChannelID == "") so the capability can decide on a
// ErrChannelNotFound without the store inventing one.
func (s *S) Get(ctx context.Context, channelID string) (api.ChannelConfigRecord, error) {
	rows, err := s.db.Query(ctx, s.sql(selectCurrentChannelConfigSQL), channelID)
	if err != nil {
		return api.ChannelConfigRecord{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.ChannelConfigRecord{}, rows.Err()
	}
	return scanChannelConfig(rows)
}

// Save appends one immutable configuration version.
func (s *S) Save(ctx context.Context, record api.ChannelConfigRecord) (api.ChannelConfigRecord, error) {
	return s.SaveThen(ctx, record, nil)
}

// SaveThen appends one immutable configuration version and, when then is
// non-nil, runs the governance audit callback inside the same transaction. A
// callback error rolls the version row back; a duplicate version (a concurrent
// writer that won the same version number) is a version conflict.
func (s *S) SaveThen(ctx context.Context, record api.ChannelConfigRecord, then func(tx.Tx) error) (api.ChannelConfigRecord, error) {
	rowID := configVersionID(record.ChannelID, record.Version)
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		_, execErr := tx.Exec(ctx, s.sql(insertChannelConfigSQL),
			rowID, record.ChannelID, record.Version, boolToInt(record.Enabled),
			record.CloseAfterMinutes, record.ConfigCipher, record.ConfigDigest,
			sqldb.TimeText(record.UpdatedAt), record.UpdatedBy)
		if execErr != nil {
			if sqldb.IsUniqueViolation(execErr) {
				return api.ErrVersionConflict
			}
			return execErr
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.ChannelConfigRecord{}, err
	}
	return record, nil
}

// GetSettings returns the singleton settings row. An unset row is the zero
// value; the composition root supplies the application default.
func (s *S) GetSettings(ctx context.Context) (api.PaymentSettings, error) {
	rows, err := s.db.Query(ctx, s.sql(selectPaymentSettingsSQL), settingsSingletonID)
	if err != nil {
		return api.PaymentSettings{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.PaymentSettings{}, rows.Err()
	}
	var (
		settings  api.PaymentSettings
		updatedAt string
	)
	if err := rows.Scan(&settings.DefaultCurrency, &settings.USDCNYRateMicros, &updatedAt, &settings.UpdatedBy); err != nil {
		return api.PaymentSettings{}, err
	}
	settings.UpdatedAt, err = sqldb.ParseTimeText(updatedAt)
	if err != nil {
		return api.PaymentSettings{}, err
	}
	return settings, rows.Err()
}

// SaveSettings stores the singleton settings row.
func (s *S) SaveSettings(ctx context.Context, settings api.PaymentSettings) (api.PaymentSettings, error) {
	return s.SaveSettingsThen(ctx, settings, nil)
}

// SaveSettingsThen upserts the singleton settings row and runs the governance
// audit callback in the same transaction when one is supplied.
func (s *S) SaveSettingsThen(ctx context.Context, settings api.PaymentSettings, then func(tx.Tx) error) (api.PaymentSettings, error) {
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		_, execErr := tx.Exec(ctx, s.sql(upsertPaymentSettingsSQL),
			settingsSingletonID, settings.DefaultCurrency, settings.USDCNYRateMicros,
			sqldb.TimeText(settings.UpdatedAt), settings.UpdatedBy)
		if execErr != nil {
			return execErr
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.PaymentSettings{}, err
	}
	return settings, nil
}

// scanChannelConfig decodes one config row on an open cursor. The enabled
// column is INTEGER, so the 0/1 bridge stays local to this payment store.
func scanChannelConfig(rows tx.Rows) (api.ChannelConfigRecord, error) {
	var (
		record    api.ChannelConfigRecord
		enabled   int64
		updatedAt string
	)
	if err := rows.Scan(&record.ChannelID, &record.Version, &enabled, &record.CloseAfterMinutes,
		&record.ConfigCipher, &record.ConfigDigest, &updatedAt, &record.UpdatedBy); err != nil {
		return api.ChannelConfigRecord{}, err
	}
	record.Enabled = enabled != 0
	var err error
	record.UpdatedAt, err = sqldb.ParseTimeText(updatedAt)
	if err != nil {
		return api.ChannelConfigRecord{}, err
	}
	return record, nil
}

// boolToInt writes the 0/1 bridge for the INTEGER `enabled` column. The DDL
// deliberately uses INTEGER (portable across SQLite and Postgres), so a native
// bool is not bound here.
func boolToInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

const settingsSingletonID = "default"

const (
	selectCurrentChannelConfigsSQL = `SELECT channel_id, version, enabled, close_after_minutes,
	config_cipher, config_digest, updated_at, updated_by
	FROM payment_channel_configs c
	WHERE c.version = (SELECT MAX(version) FROM payment_channel_configs WHERE channel_id = c.channel_id)
	ORDER BY c.channel_id ASC`

	selectCurrentChannelConfigSQL = `SELECT channel_id, version, enabled, close_after_minutes,
	config_cipher, config_digest, updated_at, updated_by
	FROM payment_channel_configs
	WHERE channel_id = ?
	ORDER BY version DESC
	LIMIT 1`

	insertChannelConfigSQL = `INSERT INTO payment_channel_configs
	(id, channel_id, version, enabled, close_after_minutes, config_cipher, config_digest, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectPaymentSettingsSQL = `SELECT default_currency, usd_cny_rate_micros, updated_at, updated_by
	FROM payment_settings WHERE id = ?`

	upsertPaymentSettingsSQL = `INSERT INTO payment_settings
	(id, default_currency, usd_cny_rate_micros, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?)
	ON CONFLICT (id) DO UPDATE SET
	default_currency = excluded.default_currency,
	usd_cny_rate_micros = excluded.usd_cny_rate_micros,
	updated_at = excluded.updated_at,
	updated_by = excluded.updated_by`
)
