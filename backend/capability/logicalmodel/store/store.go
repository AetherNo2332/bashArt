// Package store is the SQL adapter for capability/logicalmodel. Revisions are
// insert-only rows; the active pointer and revision_sequence advance in one
// transaction. It holds no cache and no per-process mutable state.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Deps is the store dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the SQL adapter.
type S struct {
	db tx.DB
}

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("logicalmodel/store: Deps.DB is required")
	}
	return &S{db: deps.DB}, nil
}

// exec runs one statement through the store port and reports rows affected.
func (s *S) exec(ctx context.Context, statement string, args ...any) (int64, error) {
	return s.db.Exec(ctx, statement, args...)
}

// query runs one read through the store port. Callers own the returned cursor
// and must close it.
func (s *S) query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.db.Query(ctx, statement, args...)
}

// boolArg binds a boolean for the BOOLEAN columns: PG receives a native bool,
// SQLite keeps its 0/1 affinity.
func (s *S) boolArg(v bool) any {
	return sqldb.BoolArg(v, sqldb.DialectOf(s.db))
}

func ts(t time.Time) string {
	return sqldb.TimeText(t)
}

func nullableTS(t time.Time) any {
	return sqldb.NullableTime(t)
}

func parseTS(raw string) time.Time {
	parsed, err := sqldb.ParseTimeText(raw)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func parseNullTS(raw sqldb.NullString) time.Time {
	if !raw.Valid {
		return time.Time{}
	}
	return parseTS(raw.String)
}

type rowScanner interface {
	Scan(dest ...any) error
}

const modelColumns = `id, code, name, icon, description, capability, enabled, sort_order,
	revision_sequence, active_revision_id, source_channel_model_id, price_policy, billing_mode,
	unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits,
	cache_write_token_price_microcredits, legacy_model_ids_json, archived_at, created_at, updated_at`

func scanModel(row rowScanner) (api.LogicalModel, error) {
	var m api.LogicalModel
	var archived sqldb.NullString
	var created, updated string
	var enabledRaw any
	var legacyIDs string
	var err error
	if err := row.Scan(&m.ID, &m.Code, &m.Name, &m.Icon, &m.Description, &m.Capability, &enabledRaw, &m.SortOrder,
		&m.RevisionSequence, &m.ActiveRevisionID, &m.SourceChannelModelID, &m.PricePolicy, &m.BillingMode,
		&m.UnitPriceMicrocredits, &m.InputTokenPriceMicrocredits, &m.OutputTokenPriceMicrocredits, &m.CachedTokenPriceMicrocredits,
		&m.CacheWriteTokenPriceMicrocredits, &legacyIDs, &archived, &created, &updated); err != nil {
		return api.LogicalModel{}, err
	}
	if m.Enabled, err = sqldb.BoolDecode(enabledRaw); err != nil {
		return api.LogicalModel{}, err
	}
	if m.LegacyModelIDs, err = parseLegacyIDs(legacyIDs); err != nil {
		return api.LogicalModel{}, err
	}
	m.ArchivedAt, m.CreatedAt, m.UpdatedAt = parseNullTS(archived), parseTS(created), parseTS(updated)
	return m, nil
}

func parseLegacyIDs(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("%w: legacy_model_ids_json: %v", api.ErrInvalid, err)
	}
	return ids, nil
}

func marshalLegacyIDs(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func marshalSelector(selector json.RawMessage) string {
	if len(selector) == 0 {
		return "{}"
	}
	return string(selector)
}

// Model returns one model row by id, including an archived row.
func (s *S) Model(ctx context.Context, id string) (api.LogicalModel, error) {
	rows, err := s.query(ctx, `SELECT `+modelColumns+` FROM logical_models WHERE id=?`, id)
	if err != nil {
		return api.LogicalModel{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.LogicalModel{}, err
		}
		return api.LogicalModel{}, api.ErrNotFound
	}
	model, err := scanModel(rows)
	return model, err
}

// ModelByCode returns one active model by its public code.
func (s *S) ModelByCode(ctx context.Context, code string) (api.LogicalModel, error) {
	rows, err := s.query(ctx, `SELECT `+modelColumns+` FROM logical_models WHERE code=? AND archived_at IS NULL`, code)
	if err != nil {
		return api.LogicalModel{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.LogicalModel{}, err
		}
		return api.LogicalModel{}, api.ErrNotFound
	}
	return scanModel(rows)
}

// ModelByLegacyID scans active rows and matches the legacy JSON array. This
// avoids JSON1-only SQL and works identically on SQLite and PostgreSQL.
func (s *S) ModelByLegacyID(ctx context.Context, legacyID string) (api.LogicalModel, error) {
	models, err := s.Models(ctx, false)
	if err != nil {
		return api.LogicalModel{}, err
	}
	for _, model := range models {
		for _, id := range model.LegacyModelIDs {
			if strings.TrimSpace(id) == legacyID {
				return model, nil
			}
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}

// Models lists models. Archived rows are excluded unless requested.
func (s *S) Models(ctx context.Context, includeArchived bool) ([]api.LogicalModel, error) {
	statement := `SELECT ` + modelColumns + ` FROM logical_models`
	if !includeArchived {
		statement += ` WHERE archived_at IS NULL`
	}
	statement += ` ORDER BY sort_order, code, id`
	rows, err := s.query(ctx, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.LogicalModel
	for rows.Next() {
		model, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, model)
	}
	return out, rows.Err()
}

// ModelsByIDs returns every model row matching the given ids, including
// archived rows. Missing ids stay absent from the result; an empty input
// short-circuits to an empty slice without touching the database.
func (s *S) ModelsByIDs(ctx context.Context, ids []string) ([]api.LogicalModel, error) {
	out := []api.LogicalModel{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.query(ctx, `SELECT `+modelColumns+` FROM logical_models WHERE id IN (`+sqltext.Placeholders(len(ids))+`) ORDER BY sort_order, code, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		model, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, model)
	}
	return out, rows.Err()
}

// SaveModel inserts or updates one logical model without touching revision
// pointers on update.
func (s *S) SaveModel(ctx context.Context, model api.LogicalModel) (api.LogicalModel, error) {
	existing, err := s.Model(ctx, model.ID)
	if err == nil {
		model.CreatedAt = existing.CreatedAt
		model.RevisionSequence = existing.RevisionSequence
		model.ActiveRevisionID = existing.ActiveRevisionID
		if model.UpdatedAt.IsZero() {
			model.UpdatedAt = time.Now().UTC()
		}
		_, err = s.exec(ctx, `UPDATE logical_models SET
			code=?, name=?, icon=?, description=?, capability=?, enabled=?, sort_order=?,
			source_channel_model_id=?, price_policy=?, billing_mode=?, unit_price_microcredits=?,
			input_token_price_microcredits=?, output_token_price_microcredits=?, cached_token_price_microcredits=?,
			cache_write_token_price_microcredits=?, legacy_model_ids_json=?, updated_at=?
			WHERE id=?`,
			model.Code, model.Name, model.Icon, model.Description, model.Capability, s.boolArg(model.Enabled), model.SortOrder,
			model.SourceChannelModelID, model.PricePolicy, model.BillingMode, model.UnitPriceMicrocredits,
			model.InputTokenPriceMicrocredits, model.OutputTokenPriceMicrocredits, model.CachedTokenPriceMicrocredits,
			model.CacheWriteTokenPriceMicrocredits, marshalLegacyIDs(model.LegacyModelIDs), ts(model.UpdatedAt), model.ID)
	} else if errors.Is(err, api.ErrNotFound) {
		if model.CreatedAt.IsZero() {
			model.CreatedAt = time.Now().UTC()
		}
		if model.UpdatedAt.IsZero() {
			model.UpdatedAt = model.CreatedAt
		}
		_, err = s.exec(ctx, `INSERT INTO logical_models
			(id, code, name, icon, description, capability, enabled, sort_order, revision_sequence,
			 active_revision_id, source_channel_model_id, price_policy, billing_mode, unit_price_microcredits,
			 input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits,
			 cache_write_token_price_microcredits, legacy_model_ids_json, archived_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
			model.ID, model.Code, model.Name, model.Icon, model.Description, model.Capability, s.boolArg(model.Enabled),
			model.SortOrder, model.RevisionSequence, model.ActiveRevisionID, model.SourceChannelModelID,
			model.PricePolicy, model.BillingMode, model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits,
			model.OutputTokenPriceMicrocredits, model.CachedTokenPriceMicrocredits, model.CacheWriteTokenPriceMicrocredits,
			marshalLegacyIDs(model.LegacyModelIDs), ts(model.CreatedAt), ts(model.UpdatedAt))
	} else {
		return api.LogicalModel{}, err
	}
	if err != nil {
		return api.LogicalModel{}, err
	}
	return s.Model(ctx, model.ID)
}

// ArchiveModel hides a model while keeping its pinned revisions readable.
func (s *S) ArchiveModel(ctx context.Context, id string, now time.Time) error {
	affected, err := s.exec(ctx, `UPDATE logical_models SET archived_at=?, enabled=?, updated_at=? WHERE id=? AND archived_at IS NULL`, ts(now), s.boolArg(false), ts(now), id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

const revisionColumns = `id, logical_model_id, version, capability_spec_json, default_options_json, created_by, created_at`

func scanRevision(row rowScanner) (api.Revision, error) {
	var r api.Revision
	var created string
	var specStr, defaultsStr string
	if err := row.Scan(&r.ID, &r.LogicalModelID, &r.Version, &specStr, &defaultsStr, &r.CreatedBy, &created); err != nil {
		return api.Revision{}, err
	}
	r.CapabilitySpec = json.RawMessage(specStr)
	r.DefaultOptions = json.RawMessage(defaultsStr)
	r.CreatedAt = parseTS(created)
	return r, nil
}

// Revision returns one immutable revision.
func (s *S) Revision(ctx context.Context, id string) (api.Revision, error) {
	rows, err := s.query(ctx, `SELECT `+revisionColumns+` FROM logical_model_revisions WHERE id=?`, id)
	if err != nil {
		return api.Revision{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.Revision{}, api.ErrNotFound
	}
	return scanRevision(rows)
}

// RevisionsByIDs returns the revision rows matching the given ids, keyed by
// revision id, in one batch read. Missing ids are simply absent from the map;
// the caller treats a pinned active revision with no matching row as a read
// failure. An empty input yields an empty map without touching the database.
func (s *S) RevisionsByIDs(ctx context.Context, ids []string) (map[string]api.Revision, error) {
	out := make(map[string]api.Revision, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.query(ctx, `SELECT `+revisionColumns+` FROM logical_model_revisions WHERE id IN (`+sqltext.Placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		revision, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out[revision.ID] = revision
	}
	return out, rows.Err()
}

// PublishRevision atomically appends a new revision and advances the model's
// active revision pointer and sequence. Existing revision rows are never updated.
func (s *S) PublishRevision(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error) {
	var revision api.Revision
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var sequence int64
		err := rowOf(txn.Query(ctx, `SELECT revision_sequence FROM logical_models WHERE id=? AND archived_at IS NULL`, modelID)).Scan(&sequence)
		if errors.Is(err, sqldb.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		version := sequence + 1
		revision = api.Revision{
			ID: modelID + ":r" + fmt.Sprintf("%d", version), LogicalModelID: modelID, Version: version,
			CapabilitySpec: spec, DefaultOptions: defaults, CreatedBy: actor, CreatedAt: now,
		}
		if _, err := txn.Exec(ctx, `INSERT INTO logical_model_revisions
			(id, logical_model_id, version, capability_spec_json, default_options_json, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			revision.ID, revision.LogicalModelID, revision.Version, string(revision.CapabilitySpec),
			string(revision.DefaultOptions), revision.CreatedBy, ts(revision.CreatedAt)); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `UPDATE logical_models SET revision_sequence=?, active_revision_id=?, updated_at=? WHERE id=?`,
			version, revision.ID, ts(now), modelID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return api.Revision{}, err
	}
	return revision, nil
}

const routeColumns = `id, logical_model_revision_id, channel_model_id, enabled, priority, weight, created_at, updated_at`

func scanRoute(row rowScanner) (api.Route, error) {
	var r api.Route
	var created, updated string
	var enabledRaw any
	var err error
	if err := row.Scan(&r.ID, &r.LogicalModelRevisionID, &r.ChannelModelID, &enabledRaw, &r.Priority, &r.Weight, &created, &updated); err != nil {
		return api.Route{}, err
	}
	if r.Enabled, err = sqldb.BoolDecode(enabledRaw); err != nil {
		return api.Route{}, err
	}
	r.CreatedAt, r.UpdatedAt = parseTS(created), parseTS(updated)
	return r, nil
}

// Routes lists every route of one revision.
func (s *S) Routes(ctx context.Context, revisionID string) ([]api.Route, error) {
	rows, err := s.query(ctx, `SELECT `+routeColumns+` FROM logical_model_routes WHERE logical_model_revision_id=? ORDER BY priority DESC, id`, revisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Route
	for rows.Next() {
		item, err := scanRoute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SaveRoute upserts by (revision, channel_model).
func (s *S) SaveRoute(ctx context.Context, route api.Route) (api.Route, error) {
	rows, err := s.query(ctx, `SELECT `+routeColumns+` FROM logical_model_routes WHERE logical_model_revision_id=? AND channel_model_id=?`, route.LogicalModelRevisionID, route.ChannelModelID)
	if err != nil {
		return api.Route{}, err
	}
	existing, found := api.Route{}, false
	if rows.Next() {
		existing, err = scanRoute(rows)
		found = true
	}
	if closeErr := rows.Close(); closeErr != nil {
		return api.Route{}, closeErr
	}
	if err != nil {
		return api.Route{}, err
	}
	if found {
		route.ID = existing.ID
		route.CreatedAt = existing.CreatedAt
		if route.UpdatedAt.IsZero() {
			route.UpdatedAt = time.Now().UTC()
		}
		_, err = s.exec(ctx, `UPDATE logical_model_routes SET enabled=?, priority=?, weight=?, updated_at=? WHERE id=?`,
			s.boolArg(route.Enabled), route.Priority, route.Weight, ts(route.UpdatedAt), route.ID)
	} else {
		if route.CreatedAt.IsZero() {
			route.CreatedAt = time.Now().UTC()
		}
		if route.UpdatedAt.IsZero() {
			route.UpdatedAt = route.CreatedAt
		}
		_, err = s.exec(ctx, `INSERT INTO logical_model_routes
			(id, logical_model_revision_id, channel_model_id, enabled, priority, weight, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			route.ID, route.LogicalModelRevisionID, route.ChannelModelID, s.boolArg(route.Enabled), route.Priority, route.Weight,
			ts(route.CreatedAt), ts(route.UpdatedAt))
	}
	if err != nil {
		return api.Route{}, err
	}
	return route, nil
}

// DeleteRoute removes one route row.
func (s *S) DeleteRoute(ctx context.Context, id string) error {
	affected, err := s.exec(ctx, `DELETE FROM logical_model_routes WHERE id=?`, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

const skuColumns = `id, logical_model_revision_id, code, name, selector_key, selector_json, billing_mode,
	unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits,
	cached_token_price_microcredits, priority, enabled, version, created_at, updated_at`

func scanSKU(row rowScanner) (api.PriceSKU, error) {
	var k api.PriceSKU
	var created, updated string
	var enabledRaw any
	var selector string
	var err error
	if err := row.Scan(&k.ID, &k.LogicalModelRevisionID, &k.Code, &k.Name, &k.SelectorKey, &selector,
		&k.BillingMode, &k.UnitPriceMicrocredits, &k.InputTokenPriceMicrocredits, &k.OutputTokenPriceMicrocredits,
		&k.CachedTokenPriceMicrocredits, &k.Priority, &enabledRaw, &k.Version, &created, &updated); err != nil {
		return api.PriceSKU{}, err
	}
	if k.Enabled, err = sqldb.BoolDecode(enabledRaw); err != nil {
		return api.PriceSKU{}, err
	}
	k.Selector = json.RawMessage(selector)
	k.CreatedAt, k.UpdatedAt = parseTS(created), parseTS(updated)
	return k, nil
}

// PriceSKUs lists live SKUs of one revision in priority order.
func (s *S) PriceSKUs(ctx context.Context, revisionID string) ([]api.PriceSKU, error) {
	rows, err := s.query(ctx, `SELECT `+skuColumns+` FROM logical_model_price_skus WHERE logical_model_revision_id=? AND deleted_at IS NULL ORDER BY priority DESC, id`, revisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.PriceSKU
	for rows.Next() {
		item, err := scanSKU(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SavePriceSKU inserts or updates the active (revision, code) row.
func (s *S) SavePriceSKU(ctx context.Context, sku api.PriceSKU) (api.PriceSKU, error) {
	rows, err := s.query(ctx, `SELECT `+skuColumns+` FROM logical_model_price_skus WHERE logical_model_revision_id=? AND code=? AND deleted_at IS NULL`, sku.LogicalModelRevisionID, sku.Code)
	if err != nil {
		return api.PriceSKU{}, err
	}
	existing, found := api.PriceSKU{}, false
	if rows.Next() {
		existing, err = scanSKU(rows)
		found = true
	}
	_ = rows.Close()
	if err != nil {
		return api.PriceSKU{}, err
	}
	if found {
		sku.ID = existing.ID
		sku.CreatedAt = existing.CreatedAt
		sku.Version = existing.Version + 1
		if sku.UpdatedAt.IsZero() {
			sku.UpdatedAt = time.Now().UTC()
		}
		_, err = s.exec(ctx, `UPDATE logical_model_price_skus SET name=?, selector_key=?, selector_json=?, billing_mode=?,
			unit_price_microcredits=?, input_token_price_microcredits=?, output_token_price_microcredits=?,
			cached_token_price_microcredits=?, priority=?, enabled=?, version=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
			sku.Name, sku.SelectorKey, marshalSelector(sku.Selector), sku.BillingMode, sku.UnitPriceMicrocredits,
			sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.CachedTokenPriceMicrocredits,
			sku.Priority, s.boolArg(sku.Enabled), sku.Version, ts(sku.UpdatedAt), sku.ID)
	} else {
		if sku.CreatedAt.IsZero() {
			sku.CreatedAt = time.Now().UTC()
		}
		if sku.UpdatedAt.IsZero() {
			sku.UpdatedAt = sku.CreatedAt
		}
		if sku.Version == 0 {
			sku.Version = 1
		}
		_, err = s.exec(ctx, `INSERT INTO logical_model_price_skus
			(id, logical_model_revision_id, code, name, selector_key, selector_json, billing_mode,
			 unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits,
			 cached_token_price_microcredits, priority, enabled, version, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			sku.ID, sku.LogicalModelRevisionID, sku.Code, sku.Name, sku.SelectorKey, marshalSelector(sku.Selector),
			sku.BillingMode, sku.UnitPriceMicrocredits, sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits,
			sku.CachedTokenPriceMicrocredits, sku.Priority, s.boolArg(sku.Enabled), sku.Version, ts(sku.CreatedAt), ts(sku.UpdatedAt))
	}
	if err != nil {
		return api.PriceSKU{}, err
	}
	return sku, nil
}

// DeletePriceSKU soft-deletes one SKU.
func (s *S) DeletePriceSKU(ctx context.Context, id string, now time.Time) error {
	affected, err := s.exec(ctx, `UPDATE logical_model_price_skus SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, ts(now), ts(now), id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

const groupColumns = `id, code, name, description, badge_label, badge_style, sort_order, ratio_basis_points,
	points_per_usd, points_per_cny, all_channels, model_overrides_json, created_at, updated_at`

func scanGroup(row rowScanner) (api.UserGroup, error) {
	var g api.UserGroup
	var created, updated string
	var allChannelsRaw any
	var overrides string
	var err error
	if err := row.Scan(&g.ID, &g.Code, &g.Name, &g.Description, &g.BadgeLabel, &g.BadgeStyle, &g.SortOrder,
		&g.RatioBasisPoints, &g.PointsPerUSD, &g.PointsPerCNY, &allChannelsRaw, &overrides, &created, &updated); err != nil {
		return api.UserGroup{}, err
	}
	if g.AllChannels, err = sqldb.BoolDecode(allChannelsRaw); err != nil {
		return api.UserGroup{}, err
	}
	if g.ModelOverrides, err = parseGroupOverrides(overrides); err != nil {
		return api.UserGroup{}, err
	}
	g.CreatedAt, g.UpdatedAt = parseTS(created), parseTS(updated)
	return g, nil
}

func parseGroupOverrides(raw string) ([]api.GroupOverride, error) {
	if strings.TrimSpace(raw) == "" {
		return []api.GroupOverride{}, nil
	}
	var overrides []api.GroupOverride
	if err := json.Unmarshal([]byte(raw), &overrides); err != nil {
		return nil, fmt.Errorf("%w: model_overrides_json: %v", api.ErrInvalid, err)
	}
	return overrides, nil
}

func marshalGroupOverrides(overrides []api.GroupOverride) string {
	if len(overrides) == 0 {
		return "[]"
	}
	b, err := json.Marshal(overrides)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// Group returns one user group by code.
func (s *S) Group(ctx context.Context, code string) (api.UserGroup, error) {
	rows, err := s.query(ctx, `SELECT `+groupColumns+` FROM user_groups WHERE code=?`, code)
	if err != nil {
		return api.UserGroup{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.UserGroup{}, err
		}
		return api.UserGroup{}, api.ErrGroupNotFound
	}
	return scanGroup(rows)
}

// GroupByID returns one user group by id.
func (s *S) GroupByID(ctx context.Context, id string) (api.UserGroup, error) {
	rows, err := s.query(ctx, `SELECT `+groupColumns+` FROM user_groups WHERE id=?`, id)
	if err != nil {
		return api.UserGroup{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.UserGroup{}, err
		}
		return api.UserGroup{}, api.ErrGroupNotFound
	}
	return scanGroup(rows)
}

// Groups lists every user group in display order.
func (s *S) Groups(ctx context.Context) ([]api.UserGroup, error) {
	rows, err := s.query(ctx, `SELECT `+groupColumns+` FROM user_groups ORDER BY sort_order, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.UserGroup
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SaveGroup inserts or updates one group by id.
func (s *S) SaveGroup(ctx context.Context, g api.UserGroup) (api.UserGroup, error) {
	existing, err := s.GroupByID(ctx, g.ID)
	if err == nil {
		g.CreatedAt = existing.CreatedAt
		if g.UpdatedAt.IsZero() {
			g.UpdatedAt = time.Now().UTC()
		}
		_, err = s.exec(ctx, `UPDATE user_groups SET code=?, name=?, description=?, badge_label=?, badge_style=?,
			sort_order=?, ratio_basis_points=?, points_per_usd=?, points_per_cny=?, all_channels=?,
			model_overrides_json=?, updated_at=? WHERE id=?`,
			g.Code, g.Name, g.Description, g.BadgeLabel, g.BadgeStyle, g.SortOrder, g.RatioBasisPoints,
			g.PointsPerUSD, g.PointsPerCNY, s.boolArg(g.AllChannels), marshalGroupOverrides(g.ModelOverrides), ts(g.UpdatedAt), g.ID)
	} else if errors.Is(err, api.ErrGroupNotFound) {
		if g.CreatedAt.IsZero() {
			g.CreatedAt = time.Now().UTC()
		}
		if g.UpdatedAt.IsZero() {
			g.UpdatedAt = g.CreatedAt
		}
		_, err = s.exec(ctx, `INSERT INTO user_groups
			(id, code, name, description, badge_label, badge_style, sort_order, ratio_basis_points,
			 points_per_usd, points_per_cny, all_channels, model_overrides_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			g.ID, g.Code, g.Name, g.Description, g.BadgeLabel, g.BadgeStyle, g.SortOrder, g.RatioBasisPoints,
			g.PointsPerUSD, g.PointsPerCNY, s.boolArg(g.AllChannels), marshalGroupOverrides(g.ModelOverrides), ts(g.CreatedAt), ts(g.UpdatedAt))
	} else {
		return api.UserGroup{}, err
	}
	if err != nil {
		return api.UserGroup{}, err
	}
	return s.GroupByID(ctx, g.ID)
}

// DeleteGroup removes a group and its channel grants.
func (s *S) DeleteGroup(ctx context.Context, id string) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `DELETE FROM user_group_channels WHERE group_id=?`, id); err != nil {
			return err
		}
		affected, err := txn.Exec(ctx, `DELETE FROM user_groups WHERE id=?`, id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrGroupNotFound
		}
		return nil
	})
}

// GroupChannels lists explicit channel grants for a group.
func (s *S) GroupChannels(ctx context.Context, groupID string) ([]string, error) {
	rows, err := s.query(ctx, `SELECT channel_id FROM user_group_channels WHERE group_id=? ORDER BY channel_id`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ReplaceGroupChannels atomically replaces a group's explicit channel grants.
func (s *S) ReplaceGroupChannels(ctx context.Context, groupID string, channelIDs []string, now time.Time) error {
	ids := append([]string(nil), channelIDs...)
	sort.Strings(ids)
	seen := map[string]bool{}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `DELETE FROM user_group_channels WHERE group_id=?`, groupID); err != nil {
			return err
		}
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if _, err := txn.Exec(ctx, `INSERT INTO user_group_channels (group_id, channel_id, created_at) VALUES (?, ?, ?)`, groupID, id, ts(now)); err != nil {
				return err
			}
		}
		return nil
	})
}

const attemptColumns = `id, task_id, route_run, attempt_number, logical_model_id, logical_model_revision_id,
	route_id, channel_model_id, channel_id, status, dispatch_state, provider_request_id, failure_code,
	failure_message, started_at, completed_at`

func scanAttempt(row rowScanner) (api.RouteAttempt, error) {
	var a api.RouteAttempt
	var started string
	var completed sqldb.NullString
	if err := row.Scan(&a.ID, &a.TaskID, &a.RouteRun, &a.AttemptNumber, &a.LogicalModelID, &a.LogicalModelRevisionID,
		&a.RouteID, &a.ChannelModelID, &a.ChannelID, &a.Status, &a.DispatchState, &a.ProviderRequestID,
		&a.FailureCode, &a.FailureMessage, &started, &completed); err != nil {
		return api.RouteAttempt{}, err
	}
	a.StartedAt = parseTS(started)
	a.CompletedAt = parseNullTS(completed)
	return a, nil
}

// InsertAttempt idempotently inserts one journal row on its unique business key.
func (s *S) InsertAttempt(ctx context.Context, a api.RouteAttempt) (api.RouteAttempt, error) {
	rows, err := s.query(ctx, `SELECT `+attemptColumns+` FROM route_attempts WHERE task_id=? AND route_run=? AND attempt_number=?`, a.TaskID, a.RouteRun, a.AttemptNumber)
	if err != nil {
		return api.RouteAttempt{}, err
	}
	if rows.Next() {
		existing, scanErr := scanAttempt(rows)
		_ = rows.Close()
		if scanErr != nil {
			return api.RouteAttempt{}, scanErr
		}
		return existing, nil
	}
	_ = rows.Close()
	_, err = s.exec(ctx, `INSERT INTO route_attempts
		(id, task_id, route_run, attempt_number, logical_model_id, logical_model_revision_id, route_id,
		 channel_model_id, channel_id, status, dispatch_state, provider_request_id, failure_code,
		 failure_message, started_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.TaskID, a.RouteRun, a.AttemptNumber, a.LogicalModelID, a.LogicalModelRevisionID, a.RouteID,
		a.ChannelModelID, a.ChannelID, a.Status, a.DispatchState, a.ProviderRequestID, a.FailureCode,
		a.FailureMessage, ts(a.StartedAt), nullableTS(a.CompletedAt))
	if err != nil {
		// A concurrent insert won the unique index; return that row.
		rows2, qerr := s.query(ctx, `SELECT `+attemptColumns+` FROM route_attempts WHERE task_id=? AND route_run=? AND attempt_number=?`, a.TaskID, a.RouteRun, a.AttemptNumber)
		if qerr == nil && rows2.Next() {
			existing, scanErr := scanAttempt(rows2)
			_ = rows2.Close()
			if scanErr == nil {
				return existing, nil
			}
		}
		if rows2 != nil {
			_ = rows2.Close()
		}
		return api.RouteAttempt{}, err
	}
	return a, nil
}

// AttemptByID returns one journal row.
func (s *S) AttemptByID(ctx context.Context, id string) (api.RouteAttempt, error) {
	rows, err := s.query(ctx, `SELECT `+attemptColumns+` FROM route_attempts WHERE id=?`, id)
	if err != nil {
		return api.RouteAttempt{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.RouteAttempt{}, err
		}
		return api.RouteAttempt{}, api.ErrNotFound
	}
	return scanAttempt(rows)
}

// LatestAttempt returns the highest attempt number for a (task, route run).
func (s *S) LatestAttempt(ctx context.Context, taskID string, routeRun int) (api.RouteAttempt, error) {
	rows, err := s.query(ctx, `SELECT `+attemptColumns+` FROM route_attempts WHERE task_id=? AND route_run=? ORDER BY attempt_number DESC LIMIT 1`, taskID, routeRun)
	if err != nil {
		return api.RouteAttempt{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.RouteAttempt{}, err
		}
		return api.RouteAttempt{}, api.ErrNotFound
	}
	return scanAttempt(rows)
}

// UpdateAttempt persists the guarded dispatch state with an optimistic
// concurrency condition on the previous dispatch_state.
func (s *S) UpdateAttempt(ctx context.Context, a api.RouteAttempt, expected api.DispatchState) error {
	affected, err := s.exec(ctx, `UPDATE route_attempts SET
		status=?, dispatch_state=?, provider_request_id=?, failure_code=?, failure_message=?, completed_at=?
		WHERE id=? AND dispatch_state=?`,
		a.Status, a.DispatchState, a.ProviderRequestID, a.FailureCode, a.FailureMessage, nullableTS(a.CompletedAt), a.ID, expected)
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: %w: dispatch state changed concurrently", api.ErrConflict, api.ErrRouteDispatchUncertain)
	}
	return nil
}

// Candidates returns the enabled routes of the active revision from the
// logicalmodel-owned rows only. Channel access facts are attached by the
// routing invariant through its injected ChannelDirectory port; this store
// never reads another capability's tables.
func (s *S) Candidates(ctx context.Context, modelID string) ([]api.RouteCandidate, error) {
	model, err := s.Model(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if !model.ArchivedAt.IsZero() || !model.Enabled || model.ActiveRevisionID == "" {
		return nil, nil
	}
	revision, err := s.Revision(ctx, model.ActiveRevisionID)
	if err != nil {
		return nil, err
	}
	if revision.LogicalModelID != model.ID {
		return nil, fmt.Errorf("logicalmodel/store: active revision belongs to another model")
	}
	routes, err := s.Routes(ctx, revision.ID)
	if err != nil {
		return nil, err
	}
	var out []api.RouteCandidate
	for _, route := range routes {
		if !route.Enabled || route.Weight <= 0 {
			continue
		}
		out = append(out, api.RouteCandidate{
			Route: route, LogicalModel: model, Revision: revision, ChannelModelID: route.ChannelModelID,
			CapabilitySpec: revision.CapabilitySpec,
		})
	}
	return out, nil
}

const defaultColumns = `scope_kind, scope_id, capability, model_id, revision, updated_by, created_at, updated_at`

func scanDefault(row rowScanner) (api.ModelDefault, error) {
	var d api.ModelDefault
	var created, updated string
	if err := row.Scan(&d.Scope, &d.ScopeID, &d.Capability, &d.ModelID, &d.Revision, &d.UpdatedBy, &created, &updated); err != nil {
		return api.ModelDefault{}, err
	}
	d.CreatedAt, d.UpdatedAt = parseTS(created), parseTS(updated)
	return d, nil
}

// Default returns one model_defaults row by its exact key. A miss is
// ErrDefaultNotFound so the facade can turn it into (zero, false, nil).
func (s *S) Default(ctx context.Context, scope, scopeID, capability string) (api.ModelDefault, error) {
	rows, err := s.query(ctx, `SELECT `+defaultColumns+` FROM model_defaults WHERE scope_kind=? AND scope_id=? AND capability=?`, scope, scopeID, capability)
	if err != nil {
		return api.ModelDefault{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.ModelDefault{}, err
		}
		return api.ModelDefault{}, api.ErrDefaultNotFound
	}
	return scanDefault(rows)
}

// Defaults lists every row under one scope, ordered by capability.
func (s *S) Defaults(ctx context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	rows, err := s.query(ctx, `SELECT `+defaultColumns+` FROM model_defaults WHERE scope_kind=? AND scope_id=? ORDER BY capability`, scope, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.ModelDefault
	for rows.Next() {
		item, err := scanDefault(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SaveDefault writes one row with a revision CAS. expectedRevision must equal
// the stored revision (0 when the row does not exist yet); a mismatch returns
// ErrDefaultRevisionConflict and leaves the row untouched. The then callback,
// when non-nil, runs inside the same transaction after the value write, so an
// audit failure rolls the write back. The persisted row is returned.
func (s *S) SaveDefault(ctx context.Context, row api.ModelDefault, expectedRevision int64, then func(tx.Tx) error) (api.ModelDefault, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var current int64
		scanErr := rowOf(txn.Query(ctx, `SELECT revision FROM model_defaults WHERE scope_kind=? AND scope_id=? AND capability=?`,
			row.Scope, row.ScopeID, row.Capability)).Scan(&current)
		if scanErr != nil && !errors.Is(scanErr, sqldb.ErrNoRows) {
			return scanErr
		}
		exists := scanErr == nil
		if !exists && expectedRevision != 0 {
			return api.ErrDefaultRevisionConflict
		}
		if exists && current != expectedRevision {
			return api.ErrDefaultRevisionConflict
		}
		if exists {
			_, execErr := txn.Exec(ctx, `UPDATE model_defaults SET model_id=?, revision=?, updated_by=?, updated_at=?
				WHERE scope_kind=? AND scope_id=? AND capability=? AND revision=?`,
				row.ModelID, row.Revision, row.UpdatedBy, ts(row.UpdatedAt),
				row.Scope, row.ScopeID, row.Capability, expectedRevision)
			if execErr != nil {
				return execErr
			}
		} else {
			_, execErr := txn.Exec(ctx, `INSERT INTO model_defaults
				(scope_kind, scope_id, capability, model_id, revision, updated_by, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				row.Scope, row.ScopeID, row.Capability, row.ModelID, row.Revision, row.UpdatedBy,
				ts(row.CreatedAt), ts(row.UpdatedAt))
			if execErr != nil {
				return execErr
			}
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.ModelDefault{}, err
	}
	return row, nil
}

// DeleteDefault removes one row by its exact key. A miss is ErrDefaultNotFound.
func (s *S) DeleteDefault(ctx context.Context, scope, scopeID, capability string) error {
	affected, err := s.exec(ctx, `DELETE FROM model_defaults WHERE scope_kind=? AND scope_id=? AND capability=?`, scope, scopeID, capability)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrDefaultNotFound
	}
	return nil
}

// singleRow adapts a one-row query result to the Scan-only shape of the scan
// helpers. Scan closes the underlying rows whether a row was found or not and
// reports sqldb.ErrNoRows when the query matched nothing, matching database/sql's
// QueryRow contract without ever leaving a cursor open.
type singleRow struct {
	rows tx.Rows
	err  error
}

func (r *singleRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	defer func() { _ = r.rows.Close() }()
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return sqldb.ErrNoRows
	}
	return r.rows.Scan(dest...)
}

// rowOf adapts the (rows, err) pair of a Query call to a one-row scanner.
func rowOf(rows tx.Rows, err error) rowScanner {
	return &singleRow{rows: rows, err: err}
}
