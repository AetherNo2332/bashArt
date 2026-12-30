package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// DuplicateChannel copies one live system channel's non-secret configuration,
// its models and their price tiers in one transaction. The secret columns are
// never selected: the new row gets empty api_key/secret_key and an empty
// headers_json so an administrator must supply credentials before use.
func (s *S) DuplicateChannel(ctx context.Context, sourceID, newID, name string, now time.Time, nextID func() (string, error)) (api.Channel, error) {
	if nextID == nil {
		return api.Channel{}, fmt.Errorf("%w: id allocator is required", api.ErrConflict)
	}
	stamp := ts(now)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		dialect := sqldb.DialectOf(txn)
		rows, err := txn.Query(ctx, channelSelect+` WHERE id=? AND deleted_at IS NULL`, sourceID)
		if err != nil {
			return err
		}
		sources, err := scanChannels(rows)
		if err != nil {
			return err
		}
		if len(sources) == 0 {
			return api.ErrNotFound
		}
		source := sources[0]
		if source.Scope != api.ScopeSystem {
			return api.ErrScopeForbidden
		}

		_, err = txn.Exec(ctx, `INSERT INTO model_channels
			(id, user_id, scope, enabled, name, sort_order, base_url, api_key, secret_key, api_format,
			 concurrency_limit, proxy_url, models_json, retired_models_json, headers_json, catalog_provider_id,
			 revision, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, '', '', ?, ?, ?, ?, ?, '{}', ?, 1, ?, ?, NULL)`,
			newID, source.UserID, source.Scope, sqldb.BoolArg(source.Enabled, dialect), name,
			source.SortOrder, source.BaseURL, source.APIFormat, source.ConcurrencyLimit,
			source.ProxyURL, encodeStringSlice(source.Models), encodeStringSlice(source.RetiredModels),
			source.CatalogProviderID, stamp, stamp)
		if err != nil {
			if sqldb.IsUniqueViolation(err) {
				return api.ErrConflict
			}
			return err
		}

		modelRows, err := txn.Query(ctx, `SELECT `+channelModelColumns+` FROM channel_models
			WHERE channel_id=? AND deleted_at IS NULL ORDER BY sort_order, model_key, id`, sourceID)
		if err != nil {
			return err
		}
		models, err := scanChannelModels(modelRows)
		if err != nil {
			return err
		}
		for _, model := range models {
			modelID, err := nextID()
			if err != nil {
				return err
			}
			if strings.TrimSpace(modelID) == "" {
				return fmt.Errorf("%w: id allocator returned an empty id", api.ErrConflict)
			}
			_, err = txn.Exec(ctx, `INSERT INTO channel_models
				(id, channel_id, model_key, provider_model_key, display_name, channel_label, tags_json, description, sort_order,
				 icon, capability, protocol, billing_mode, unit_price_microcredits, input_token_price_microcredits,
				 output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits,
				 price_configured, enabled, price_version, price_currency, capability_config_json, capability_version,
				 catalog_model_key, reference_video_billing, revision, created_at, updated_at, deleted_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, NULL)`,
				modelID, newID, model.ModelKey, model.ProviderModelKey, model.DisplayName, model.ChannelLabel,
				encodeTags(model.Tags), model.Description, model.SortOrder, model.Icon, model.Capability, model.Protocol,
				model.BillingMode, model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits,
				model.OutputTokenPriceMicrocredits, model.CachedTokenPriceMicrocredits,
				model.CacheWriteTokenPriceMicrocredits, sqldb.BoolArg(model.PriceConfigured, dialect),
				sqldb.BoolArg(model.Enabled, dialect), model.PriceVersion, model.PriceCurrency,
				encodeRawMessage(model.CapabilityConfig), model.CapabilityVersion, model.CatalogModelKey,
				model.ReferenceVideoBilling, stamp, stamp)
			if err != nil {
				if sqldb.IsUniqueViolation(err) {
					return api.ErrConflict
				}
				return err
			}

			tierRows, err := txn.Query(ctx, `SELECT `+priceTierColumns+` FROM channel_model_price_tiers
				WHERE channel_model_id=? AND deleted_at IS NULL`, model.ID)
			if err != nil {
				return err
			}
			tiers, err := scanPriceTiers(tierRows)
			if err != nil {
				return err
			}
			for _, tier := range tiers {
				tierID, err := nextID()
				if err != nil {
					return err
				}
				if strings.TrimSpace(tierID) == "" {
					return fmt.Errorf("%w: id allocator returned an empty id", api.ErrConflict)
				}
				_, err = txn.Exec(ctx, `INSERT INTO channel_model_price_tiers
					(id, channel_model_id, selector_key, selector_json, resolution, video_seconds, provider_model_key,
					 billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits,
					 cached_token_price_microcredits, cache_write_token_price_microcredits,
					cost_unit_price_microcredits, cost_input_token_price_microcredits, cost_output_token_price_microcredits,
					cost_cached_token_price_microcredits, cost_cache_write_token_price_microcredits,
					token_price_rules_enabled,
					 token_price_rules_json, reference_video_unit_price_microcredits,
					 reference_video_output_token_price_microcredits, price_configured, cost_configured, enabled, price_version,
					 created_at, updated_at, deleted_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
					tierID, modelID, tier.SelectorKey, encodeSelector(tier.Selector), tier.Resolution, tier.VideoSeconds,
					tier.ProviderModelKey, tier.BillingMode, tier.UnitPriceMicrocredits,
					tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits,
					tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits,
					tier.CostUnitPriceMicrocredits, tier.CostInputTokenPriceMicrocredits, tier.CostOutputTokenPriceMicrocredits,
					tier.CostCachedTokenPriceMicrocredits, tier.CostCacheWriteTokenPriceMicrocredits,
					sqldb.BoolArg(tier.TokenPriceRulesEnabled, dialect), encodeRawMessage(tier.TokenPriceRules),
					tier.ReferenceVideoUnitPriceMicrocredits, tier.ReferenceVideoOutputTokenPriceMicrocredits,
					sqldb.BoolArg(tier.PriceConfigured, dialect), sqldb.BoolArg(tier.CostConfigured, dialect), sqldb.BoolArg(tier.Enabled, dialect),
					tier.PriceVersion, stamp, stamp)
				if err != nil {
					if sqldb.IsUniqueViolation(err) {
						return api.ErrConflict
					}
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return api.Channel{}, err
	}
	return s.Channel(ctx, newID)
}

// assertActiveSystemModels verifies the whole id set before any batch write;
// a miss returns ErrNotFound so the enclosing transaction rolls back cleanly.
func (s *S) assertActiveSystemModels(ctx context.Context, txn tx.Tx, ids []string) error {
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, api.ScopeSystem)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	statement := `SELECT m.id FROM channel_models m
		JOIN model_channels c ON c.id = m.channel_id AND c.deleted_at IS NULL AND c.scope = ?
		WHERE m.deleted_at IS NULL AND m.id IN (` + strings.Join(placeholders, ",") + `)`
	rows, err := txn.Query(ctx, statement, args...)
	if err != nil {
		return err
	}
	var found int
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		found++
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found != len(ids) {
		return api.ErrNotFound
	}
	return nil
}

// BatchDeleteChannelModels soft-deletes every selected model and its tiers in
// one transaction; no row is touched when any id is missing.
func (s *S) BatchDeleteChannelModels(ctx context.Context, ids []string, now time.Time) (int, error) {
	stamp := ts(now)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if err := s.assertActiveSystemModels(ctx, txn, ids); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := txn.Exec(ctx, `UPDATE channel_model_price_tiers SET deleted_at=?, updated_at=? WHERE channel_model_id=? AND deleted_at IS NULL`, stamp, stamp, id); err != nil {
				return err
			}
		}
		for _, id := range ids {
			affected, err := txn.Exec(ctx, `UPDATE channel_models SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, stamp, stamp, id)
			if err != nil {
				return err
			}
			if affected == 0 {
				return api.ErrNotFound
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// BatchRepriceChannelModels applies only the explicitly supplied non-negative
// price columns to every selected model in one transaction.
func (s *S) BatchRepriceChannelModels(ctx context.Context, ids []string, patch api.ChannelModelPricePatch, now time.Time) (int, error) {
	sets := make([]string, 0, 5)
	args := make([]any, 0, 5)
	add := func(column string, value *int64) {
		if value != nil {
			if *value < 0 {
				return
			}
			sets = append(sets, column+"=?")
			args = append(args, *value)
		}
	}
	add("unit_price_microcredits", patch.UnitPriceMicrocredits)
	add("input_token_price_microcredits", patch.InputTokenPriceMicrocredits)
	add("output_token_price_microcredits", patch.OutputTokenPriceMicrocredits)
	if len(sets) == 0 {
		return 0, fmt.Errorf("%w: at least one non-negative price field is required", api.ErrInvalidModel)
	}
	sets = append(sets, "revision=revision+1", "updated_at=?")
	args = append(args, ts(now))
	statement := `UPDATE channel_models SET ` + strings.Join(sets, ", ") + ` WHERE id=? AND deleted_at IS NULL`

	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if err := s.assertActiveSystemModels(ctx, txn, ids); err != nil {
			return err
		}
		for _, id := range ids {
			affected, err := txn.Exec(ctx, statement, append(append([]any(nil), args...), id)...)
			if err != nil {
				return err
			}
			if affected == 0 {
				return api.ErrNotFound
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// BatchUpdateChannelModelProtocol assigns one protocol to every selected model
// in one transaction.
func (s *S) BatchUpdateChannelModelProtocol(ctx context.Context, ids []string, protocol string, now time.Time) (int, error) {
	if strings.TrimSpace(protocol) == "" {
		return 0, fmt.Errorf("%w: protocol is required", api.ErrInvalidModel)
	}
	stamp := ts(now)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if err := s.assertActiveSystemModels(ctx, txn, ids); err != nil {
			return err
		}
		for _, id := range ids {
			affected, err := txn.Exec(ctx, `UPDATE channel_models SET protocol=?, revision=revision+1, updated_at=? WHERE id=? AND deleted_at IS NULL`,
				protocol, stamp, id)
			if err != nil {
				return err
			}
			if affected == 0 {
				return api.ErrNotFound
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}
