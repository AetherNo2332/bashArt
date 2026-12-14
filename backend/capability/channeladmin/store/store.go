// Package store is the SQL adapter for capability/channeladmin. It is the only
// package allowed to see the secret columns; every display read omits them.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

// Dialect selects placeholder numbering.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Deps is the store dependency statement.
type Deps struct {
	DB      *sql.DB
	Dialect Dialect
}

// S is the SQL adapter.
type S struct {
	db      *sql.DB
	dialect Dialect
}

// New validates and freezes the adapter.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("channeladmin/store: Deps.DB is required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, fmt.Errorf("channeladmin/store: unsupported dialect %q", dialect)
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

func (s *S) rebind(statement string) string {
	if s.dialect != Postgres {
		return statement
	}
	var out strings.Builder
	index := 1
	for i := 0; i < len(statement); i++ {
		if statement[i] == '?' {
			out.WriteString(fmt.Sprintf("$%d", index))
			index++
		} else {
			out.WriteByte(statement[i])
		}
	}
	return out.String()
}

func (s *S) exec(ctx context.Context, statement string, args ...any) (sql.Result, error) {
	return s.db.ExecContext(ctx, s.rebind(statement), args...)
}

func (s *S) query(ctx context.Context, statement string, args ...any) (*sql.Rows, error) {
	return s.db.QueryContext(ctx, s.rebind(statement), args...)
}

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTS(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}

func parseNullTS(raw sql.NullString) time.Time {
	if !raw.Valid {
		return time.Time{}
	}
	return parseTS(raw.String)
}

// CreateChannel inserts a system channel including its protected credentials.
func (s *S) CreateChannel(ctx context.Context, ch api.ChannelWrite) (api.Channel, error) {
	if ch.Scope != api.ScopeSystem {
		return api.Channel{}, api.ErrScopeForbidden
	}
	_, err := s.exec(ctx, `INSERT INTO model_channels
		(id, user_id, scope, enabled, name, sort_order, base_url, api_key, secret_key, api_format,
		 concurrency_limit, proxy_url, models_json, retired_models_json, headers_json, catalog_provider_id,
		 created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		ch.ID, ch.UserID, ch.Scope, ch.Enabled, ch.Name, ch.SortOrder, ch.BaseURL, ch.APIKey, ch.SecretKey,
		ch.APIFormat, ch.ConcurrencyLimit, ch.ProxyURL, ch.ModelsJSON, ch.RetiredModelsJSON, ch.HeadersJSON,
		ch.CatalogProviderID, ts(ch.CreatedAt), ts(ch.UpdatedAt))
	if err != nil {
		return api.Channel{}, err
	}
	return s.Channel(ctx, ch.ID)
}

// UpdateChannel updates a live system channel, preserving credentials when the
// write sends an empty secret (the admin edit form never renders them).
func (s *S) UpdateChannel(ctx context.Context, ch api.ChannelWrite) (api.Channel, error) {
	if ch.Scope != api.ScopeSystem {
		return api.Channel{}, api.ErrScopeForbidden
	}
	old, err := s.Channel(ctx, ch.ID)
	if err != nil {
		return api.Channel{}, err
	}
	creds, err := s.Credentials(ctx, ch.ID)
	if err != nil {
		return api.Channel{}, err
	}
	if ch.APIKey == "" {
		ch.APIKey = creds.APIKey
	}
	if ch.SecretKey == "" {
		ch.SecretKey = creds.SecretKey
	}
	if ch.HeadersJSON == "" {
		ch.HeadersJSON = creds.HeadersJSON
	}
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = old.CreatedAt
	}
	if ch.UpdatedAt.IsZero() {
		ch.UpdatedAt = time.Now().UTC()
	}
	_, err = s.exec(ctx, `UPDATE model_channels SET
		user_id=?, enabled=?, name=?, sort_order=?, base_url=?, api_key=?, secret_key=?, api_format=?,
		concurrency_limit=?, proxy_url=?, models_json=?, retired_models_json=?, headers_json=?,
		catalog_provider_id=?, created_at=?, updated_at=?
		WHERE id=? AND deleted_at IS NULL`,
		ch.UserID, ch.Enabled, ch.Name, ch.SortOrder, ch.BaseURL, ch.APIKey, ch.SecretKey, ch.APIFormat,
		ch.ConcurrencyLimit, ch.ProxyURL, ch.ModelsJSON, ch.RetiredModelsJSON, ch.HeadersJSON,
		ch.CatalogProviderID, ts(ch.CreatedAt), ts(ch.UpdatedAt), ch.ID)
	if err != nil {
		return api.Channel{}, err
	}
	return s.Channel(ctx, ch.ID)
}

// DeleteChannel soft-deletes a channel, its models and their tiers.
func (s *S) DeleteChannel(ctx context.Context, id string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stamp := ts(now)
	modelIDs, err := tx.QueryContext(ctx, s.rebind(`SELECT id FROM channel_models WHERE channel_id=? AND deleted_at IS NULL`), id)
	if err != nil {
		return err
	}
	var ids []string
	for modelIDs.Next() {
		var modelID string
		if err := modelIDs.Scan(&modelID); err != nil {
			_ = modelIDs.Close()
			return err
		}
		ids = append(ids, modelID)
	}
	if err := modelIDs.Close(); err != nil {
		return err
	}
	for _, modelID := range ids {
		if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE channel_model_price_tiers SET deleted_at=?, updated_at=? WHERE channel_model_id=? AND deleted_at IS NULL`), stamp, stamp, modelID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE channel_models SET deleted_at=?, updated_at=? WHERE channel_id=? AND deleted_at IS NULL`), stamp, stamp, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, s.rebind(`UPDATE model_channels SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`), stamp, stamp, id)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return api.ErrNotFound
	}
	return tx.Commit()
}

// Channel returns one system channel display snapshot.
func (s *S) Channel(ctx context.Context, id string) (api.Channel, error) {
	rows, err := s.query(ctx, channelSelect+` WHERE id=? AND deleted_at IS NULL`, id)
	if err != nil {
		return api.Channel{}, err
	}
	items, err := scanChannels(rows)
	if err != nil {
		return api.Channel{}, err
	}
	if len(items) == 0 {
		return api.Channel{}, api.ErrNotFound
	}
	return items[0], nil
}

const channelSelect = `SELECT id, user_id, scope, enabled, name, sort_order, base_url, api_format,
	concurrency_limit, proxy_url, models_json, retired_models_json, catalog_provider_id, created_at, updated_at
	FROM model_channels`

// Channels lists live channels in scope.
func (s *S) Channels(ctx context.Context, scope string, includeDisabled bool) ([]api.Channel, error) {
	statement := channelSelect + ` WHERE deleted_at IS NULL AND scope=?`
	if !includeDisabled {
		statement += ` AND enabled=?`
	}
	statement += ` ORDER BY sort_order, id`
	args := []any{scope}
	if !includeDisabled {
		args = append(args, true)
	}
	rows, err := s.query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	return scanChannels(rows)
}

func scanChannels(rows *sql.Rows) ([]api.Channel, error) {
	defer rows.Close()
	var out []api.Channel
	for rows.Next() {
		var (
			c            api.Channel
			created, upd string
		)
		if err := rows.Scan(&c.ID, &c.UserID, &c.Scope, &c.Enabled, &c.Name, &c.SortOrder, &c.BaseURL, &c.APIFormat,
			&c.ConcurrencyLimit, &c.ProxyURL, &c.ModelsJSON, &c.RetiredModelsJSON, &c.CatalogProviderID, &created, &upd); err != nil {
			return nil, err
		}
		c.CreatedAt, c.UpdatedAt = parseTS(created), parseTS(upd)
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateChannelEnabled toggles one channel.
func (s *S) UpdateChannelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (api.Channel, error) {
	result, err := s.exec(ctx, `UPDATE model_channels SET enabled=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, enabled, ts(now), id)
	if err != nil {
		return api.Channel{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return api.Channel{}, api.ErrNotFound
	}
	return s.Channel(ctx, id)
}

// UpdateConcurrencyLimit updates concurrency_limit.
func (s *S) UpdateConcurrencyLimit(ctx context.Context, id string, limit int, now time.Time) (api.Channel, error) {
	result, err := s.exec(ctx, `UPDATE model_channels SET concurrency_limit=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, limit, ts(now), id)
	if err != nil {
		return api.Channel{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return api.Channel{}, api.ErrNotFound
	}
	return s.Channel(ctx, id)
}

// Credentials is the protected read path. Display methods never call it.
func (s *S) Credentials(ctx context.Context, id string) (api.ChannelCredentials, error) {
	rows, err := s.query(ctx, `SELECT api_key, secret_key, base_url, api_format, proxy_url, headers_json FROM model_channels WHERE id=? AND deleted_at IS NULL`, id)
	if err != nil {
		return api.ChannelCredentials{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.ChannelCredentials{}, err
		}
		return api.ChannelCredentials{}, api.ErrNotFound
	}
	var c api.ChannelCredentials
	if err := rows.Scan(&c.APIKey, &c.SecretKey, &c.BaseURL, &c.APIFormat, &c.ProxyURL, &c.HeadersJSON); err != nil {
		return api.ChannelCredentials{}, err
	}
	return c, nil
}

const channelModelColumns = `id, channel_id, model_key, provider_model_key, display_name, channel_label, tags_json,
	description, sort_order, icon, capability, protocol, billing_mode, unit_price_microcredits,
	input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits,
	cache_write_token_price_microcredits, price_configured, enabled, price_version, price_currency,
	capability_config_json, capability_version, catalog_model_key, reference_video_billing, created_at, updated_at`

// SaveChannelModel inserts or updates the active (channel_id, model_key) row.
func (s *S) SaveChannelModel(ctx context.Context, model api.ChannelModel) (api.ChannelModel, error) {
	existing, err := s.ChannelModel(ctx, model.ChannelID, model.ModelKey)
	if err == nil {
		model.ID = existing.ID
		model.CreatedAt = existing.CreatedAt
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.ChannelModel{}, err
	}
	if model.CreatedAt.IsZero() {
		model.CreatedAt = time.Now().UTC()
	}
	if model.UpdatedAt.IsZero() {
		model.UpdatedAt = time.Now().UTC()
	}
	if existing.ID != "" {
		_, err = s.exec(ctx, `UPDATE channel_models SET
			provider_model_key=?, display_name=?, channel_label=?, tags_json=?, description=?, sort_order=?, icon=?,
			capability=?, protocol=?, billing_mode=?, unit_price_microcredits=?, input_token_price_microcredits=?,
			output_token_price_microcredits=?, cached_token_price_microcredits=?, cache_write_token_price_microcredits=?,
			price_configured=?, enabled=?, price_version=?, price_currency=?, capability_config_json=?,
			capability_version=?, catalog_model_key=?, reference_video_billing=?, updated_at=?
			WHERE id=? AND deleted_at IS NULL`,
			model.ProviderModelKey, model.DisplayName, model.ChannelLabel, model.TagsJSON, model.Description, model.SortOrder,
			model.Icon, model.Capability, model.Protocol, model.BillingMode, model.UnitPriceMicrocredits,
			model.InputTokenPriceMicrocredits, model.OutputTokenPriceMicrocredits, model.CachedTokenPriceMicrocredits,
			model.CacheWriteTokenPriceMicrocredits, model.PriceConfigured, model.Enabled, model.PriceVersion,
			model.PriceCurrency, model.CapabilityConfigJSON, model.CapabilityVersion, model.CatalogModelKey,
			model.ReferenceVideoBilling, ts(model.UpdatedAt), model.ID)
	} else {
		_, err = s.exec(ctx, `INSERT INTO channel_models
			(id, channel_id, model_key, provider_model_key, display_name, channel_label, tags_json, description, sort_order,
			 icon, capability, protocol, billing_mode, unit_price_microcredits, input_token_price_microcredits,
			 output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits,
			 price_configured, enabled, price_version, price_currency, capability_config_json, capability_version,
			 catalog_model_key, reference_video_billing, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			model.ID, model.ChannelID, model.ModelKey, model.ProviderModelKey, model.DisplayName, model.ChannelLabel,
			model.TagsJSON, model.Description, model.SortOrder, model.Icon, model.Capability, model.Protocol,
			model.BillingMode, model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits,
			model.OutputTokenPriceMicrocredits, model.CachedTokenPriceMicrocredits, model.CacheWriteTokenPriceMicrocredits,
			model.PriceConfigured, model.Enabled, model.PriceVersion, model.PriceCurrency, model.CapabilityConfigJSON,
			model.CapabilityVersion, model.CatalogModelKey, model.ReferenceVideoBilling, ts(model.CreatedAt), ts(model.UpdatedAt))
	}
	if err != nil {
		return api.ChannelModel{}, err
	}
	return s.ChannelModelByID(ctx, model.ID)
}

// ChannelModel resolves one active model by (channel_id, model_key).
func (s *S) ChannelModel(ctx context.Context, channelID, modelKey string) (api.ChannelModel, error) {
	rows, err := s.query(ctx, `SELECT `+channelModelColumns+` FROM channel_models WHERE channel_id=? AND model_key=? AND deleted_at IS NULL`, channelID, modelKey)
	if err != nil {
		return api.ChannelModel{}, err
	}
	items, err := scanChannelModels(rows)
	if err != nil {
		return api.ChannelModel{}, err
	}
	if len(items) == 0 {
		return api.ChannelModel{}, api.ErrNotFound
	}
	return items[0], nil
}

// ChannelModelByID resolves one active model by id.
func (s *S) ChannelModelByID(ctx context.Context, id string) (api.ChannelModel, error) {
	rows, err := s.query(ctx, `SELECT `+channelModelColumns+` FROM channel_models WHERE id=? AND deleted_at IS NULL`, id)
	if err != nil {
		return api.ChannelModel{}, err
	}
	items, err := scanChannelModels(rows)
	if err != nil {
		return api.ChannelModel{}, err
	}
	if len(items) == 0 {
		return api.ChannelModel{}, api.ErrNotFound
	}
	return items[0], nil
}

// ChannelModels lists models of one channel.
func (s *S) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) ([]api.ChannelModel, error) {
	statement := `SELECT ` + channelModelColumns + ` FROM channel_models WHERE channel_id=? AND deleted_at IS NULL`
	args := []any{channelID}
	if !includeDisabled {
		statement += ` AND enabled=?`
		args = append(args, true)
	}
	statement += ` ORDER BY sort_order, model_key, id`
	rows, err := s.query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	return scanChannelModels(rows)
}

func scanChannelModels(rows *sql.Rows) ([]api.ChannelModel, error) {
	defer rows.Close()
	var out []api.ChannelModel
	for rows.Next() {
		var m api.ChannelModel
		var created, updated string
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.ModelKey, &m.ProviderModelKey, &m.DisplayName, &m.ChannelLabel,
			&m.TagsJSON, &m.Description, &m.SortOrder, &m.Icon, &m.Capability, &m.Protocol, &m.BillingMode,
			&m.UnitPriceMicrocredits, &m.InputTokenPriceMicrocredits, &m.OutputTokenPriceMicrocredits,
			&m.CachedTokenPriceMicrocredits, &m.CacheWriteTokenPriceMicrocredits, &m.PriceConfigured, &m.Enabled,
			&m.PriceVersion, &m.PriceCurrency, &m.CapabilityConfigJSON, &m.CapabilityVersion,
			&m.CatalogModelKey, &m.ReferenceVideoBilling, &created, &updated); err != nil {
			return nil, err
		}
		m.CreatedAt, m.UpdatedAt = parseTS(created), parseTS(updated)
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteChannelModel soft-deletes a model and its tiers.
func (s *S) DeleteChannelModel(ctx context.Context, id string, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stamp := ts(now)
	if _, err := tx.ExecContext(ctx, s.rebind(`UPDATE channel_model_price_tiers SET deleted_at=?, updated_at=? WHERE channel_model_id=? AND deleted_at IS NULL`), stamp, stamp, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, s.rebind(`UPDATE channel_models SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`), stamp, stamp, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return api.ErrNotFound
	}
	return tx.Commit()
}

const priceTierColumns = `id, channel_model_id, selector_key, selector_json, resolution, video_seconds,
	provider_model_key, billing_mode, unit_price_microcredits, input_token_price_microcredits,
	output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits,
	token_price_rules_enabled, token_price_rules_json, reference_video_unit_price_microcredits,
	reference_video_output_token_price_microcredits, price_configured, enabled, price_version, created_at, updated_at`

// SavePriceTier inserts or updates the active (channel_model_id, selector_key)
// row. The expiry and replacement happen through the soft-deleted row path.
func (s *S) SavePriceTier(ctx context.Context, tier api.PriceTier) (api.PriceTier, error) {
	rows, err := s.query(ctx, `SELECT id, created_at FROM channel_model_price_tiers WHERE channel_model_id=? AND selector_key=? AND deleted_at IS NULL`, tier.ChannelModelID, tier.SelectorKey)
	if err != nil {
		return api.PriceTier{}, err
	}
	var existingID string
	if rows.Next() {
		var created string
		if err := rows.Scan(&existingID, &created); err != nil {
			_ = rows.Close()
			return api.PriceTier{}, err
		}
		tier.CreatedAt = parseTS(created)
	}
	if err := rows.Close(); err != nil {
		return api.PriceTier{}, err
	}
	if existingID != "" {
		tier.ID = existingID
	} else if tier.CreatedAt.IsZero() {
		tier.CreatedAt = time.Now().UTC()
	}
	if tier.UpdatedAt.IsZero() {
		tier.UpdatedAt = time.Now().UTC()
	}
	if existingID != "" {
		_, err = s.exec(ctx, `UPDATE channel_model_price_tiers SET
			selector_json=?, resolution=?, video_seconds=?, provider_model_key=?, billing_mode=?,
			unit_price_microcredits=?, input_token_price_microcredits=?, output_token_price_microcredits=?,
			cached_token_price_microcredits=?, cache_write_token_price_microcredits=?, token_price_rules_enabled=?,
			token_price_rules_json=?, reference_video_unit_price_microcredits=?,
			reference_video_output_token_price_microcredits=?, price_configured=?, enabled=?, price_version=?, updated_at=?
			WHERE id=? AND deleted_at IS NULL`,
			tier.SelectorJSON, tier.Resolution, tier.VideoSeconds, tier.ProviderModelKey, tier.BillingMode,
			tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits,
			tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits, tier.TokenPriceRulesEnabled,
			tier.TokenPriceRulesJSON, tier.ReferenceVideoUnitPriceMicrocredits,
			tier.ReferenceVideoOutputTokenPriceMicrocredits, tier.PriceConfigured, tier.Enabled, tier.PriceVersion,
			ts(tier.UpdatedAt), tier.ID)
	} else {
		_, err = s.exec(ctx, `INSERT INTO channel_model_price_tiers
			(id, channel_model_id, selector_key, selector_json, resolution, video_seconds, provider_model_key,
			 billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits,
			 cached_token_price_microcredits, cache_write_token_price_microcredits, token_price_rules_enabled,
			 token_price_rules_json, reference_video_unit_price_microcredits,
			 reference_video_output_token_price_microcredits, price_configured, enabled, price_version,
			 created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			tier.ID, tier.ChannelModelID, tier.SelectorKey, tier.SelectorJSON, tier.Resolution, tier.VideoSeconds,
			tier.ProviderModelKey, tier.BillingMode, tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits,
			tier.OutputTokenPriceMicrocredits, tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits,
			tier.TokenPriceRulesEnabled, tier.TokenPriceRulesJSON, tier.ReferenceVideoUnitPriceMicrocredits,
			tier.ReferenceVideoOutputTokenPriceMicrocredits, tier.PriceConfigured, tier.Enabled, tier.PriceVersion,
			ts(tier.CreatedAt), ts(tier.UpdatedAt))
	}
	if err != nil {
		return api.PriceTier{}, err
	}
	return s.PriceTier(ctx, tier.ID)
}

// PriceTier returns one active tier by id.
func (s *S) PriceTier(ctx context.Context, id string) (api.PriceTier, error) {
	rows, err := s.query(ctx, `SELECT `+priceTierColumns+` FROM channel_model_price_tiers WHERE id=? AND deleted_at IS NULL`, id)
	if err != nil {
		return api.PriceTier{}, err
	}
	items, err := scanPriceTiers(rows)
	if err != nil {
		return api.PriceTier{}, err
	}
	if len(items) == 0 {
		return api.PriceTier{}, api.ErrNotFound
	}
	return items[0], nil
}

// PriceTiers lists active tiers of one channel model.
func (s *S) PriceTiers(ctx context.Context, channelModelID string, includeDisabled bool) ([]api.PriceTier, error) {
	statement := `SELECT ` + priceTierColumns + ` FROM channel_model_price_tiers WHERE channel_model_id=? AND deleted_at IS NULL`
	args := []any{channelModelID}
	if !includeDisabled {
		statement += ` AND enabled=?`
		args = append(args, true)
	}
	statement += ` ORDER BY price_version DESC, id`
	rows, err := s.query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	return scanPriceTiers(rows)
}

func scanPriceTiers(rows *sql.Rows) ([]api.PriceTier, error) {
	defer rows.Close()
	var out []api.PriceTier
	for rows.Next() {
		var t api.PriceTier
		var created, updated string
		if err := rows.Scan(&t.ID, &t.ChannelModelID, &t.SelectorKey, &t.SelectorJSON, &t.Resolution, &t.VideoSeconds,
			&t.ProviderModelKey, &t.BillingMode, &t.UnitPriceMicrocredits, &t.InputTokenPriceMicrocredits,
			&t.OutputTokenPriceMicrocredits, &t.CachedTokenPriceMicrocredits, &t.CacheWriteTokenPriceMicrocredits,
			&t.TokenPriceRulesEnabled, &t.TokenPriceRulesJSON, &t.ReferenceVideoUnitPriceMicrocredits,
			&t.ReferenceVideoOutputTokenPriceMicrocredits, &t.PriceConfigured, &t.Enabled, &t.PriceVersion,
			&created, &updated); err != nil {
			return nil, err
		}
		t.CreatedAt, t.UpdatedAt = parseTS(created), parseTS(updated)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeletePriceTier soft-deletes one tier.
func (s *S) DeletePriceTier(ctx context.Context, id string, now time.Time) error {
	result, err := s.exec(ctx, `UPDATE channel_model_price_tiers SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, ts(now), ts(now), id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return api.ErrNotFound
	}
	return nil
}

// InsertCallLog appends one already-sanitized call log.
func (s *S) InsertCallLog(ctx context.Context, log api.ApiCallLog) error {
	_, err := s.exec(ctx, `INSERT INTO api_call_logs
		(id, user_id, trace_id, request_id, channel_id, task_id, capability, protocol, model, status, http_status,
		 latency_ms, error_summary, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.UserID, log.TraceID, log.RequestID, log.ChannelID, log.TaskID, log.Capability, log.Protocol,
		log.Model, log.Status, log.HTTPStatus, log.LatencyMS, log.ErrorSummary, ts(log.CreatedAt))
	return err
}

var (
	_ api.CredentialReader = (*S)(nil)
)
