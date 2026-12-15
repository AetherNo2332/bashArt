-- Capability: billing. Owns the credit ledger, orders, pricing snapshots,
-- redeem codes, payments, reconciliation and the referral commission flow.
-- Ledger rule: one row per balance movement, reference_key unique per movement.

CREATE TABLE IF NOT EXISTS credit_accounts (
  user_id                TEXT PRIMARY KEY,
  available_microcredits BIGINT NOT NULL DEFAULT 0,
  reserved_microcredits  BIGINT NOT NULL DEFAULT 0,
  version                BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS credit_ledger_entries (
  id                     TEXT PRIMARY KEY,
  user_id                TEXT NOT NULL,
  entry_type             TEXT NOT NULL,
  amount_microcredits    BIGINT NOT NULL,
  available_after        BIGINT NOT NULL,
  reserved_after         BIGINT NOT NULL,
  reference_key          TEXT NOT NULL,
  order_id               TEXT NOT NULL DEFAULT '',
  actor_user_id          TEXT NOT NULL DEFAULT '',
  memo                   TEXT NOT NULL DEFAULT '',
  created_at             TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_credit_ledger_entries_reference
  ON credit_ledger_entries (reference_key) WHERE reference_key <> '';
CREATE INDEX IF NOT EXISTS idx_credit_ledger_entries_user
  ON credit_ledger_entries (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_credit_ledger_entries_type
  ON credit_ledger_entries (entry_type, created_at DESC);

CREATE TABLE IF NOT EXISTS billing_orders (
  id                         TEXT PRIMARY KEY,
  user_id                    TEXT NOT NULL,
  capability                 TEXT NOT NULL,
  status                     TEXT NOT NULL,
  price_tier_id              TEXT NOT NULL DEFAULT '',
  price_tier_version         INTEGER NOT NULL DEFAULT 0,
  price_selector_json        TEXT NOT NULL DEFAULT '{}',
  multiplier_basis_points    BIGINT NOT NULL DEFAULT 10000,
  user_group                 TEXT NOT NULL DEFAULT 'default',
  price_currency             TEXT NOT NULL DEFAULT 'CNY',
  currency_rate_microcredits BIGINT NOT NULL DEFAULT 0,
  charge_limit_set           BOOLEAN NOT NULL DEFAULT FALSE,
  charge_limit_microcredits  BIGINT NOT NULL DEFAULT 0,
  token_price_rules_json     TEXT NOT NULL DEFAULT '{}',
  video_formula_tokens       BIGINT NOT NULL DEFAULT 0,
  reference_video_duration_ms BIGINT NOT NULL DEFAULT 0,
  reference_video_pixels     BIGINT NOT NULL DEFAULT 0,
  reserved_microcredits      BIGINT NOT NULL DEFAULT 0,
  actual_microcredits        BIGINT NOT NULL DEFAULT 0,
  refunded_microcredits      BIGINT NOT NULL DEFAULT 0,
  provider_req_id            TEXT NOT NULL DEFAULT '',
  idempotency_key            TEXT NOT NULL DEFAULT '',
  uncertain_reason           TEXT NOT NULL DEFAULT '',
  started_at                 TEXT,
  settled_at                 TEXT,
  refunded_at                TEXT,
  created_at                 TEXT NOT NULL,
  updated_at                 TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_billing_orders_idempotency
  ON billing_orders (user_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_billing_orders_status ON billing_orders (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_billing_orders_user ON billing_orders (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS redeem_batches (
  id                    TEXT PRIMARY KEY,
  created_by            TEXT NOT NULL DEFAULT '',
  code_count            INTEGER NOT NULL,
  amount_microcredits   BIGINT NOT NULL,
  note                  TEXT NOT NULL DEFAULT '',
  created_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS redeem_codes (
  id                  TEXT PRIMARY KEY,
  batch_id            TEXT NOT NULL,
  code                TEXT NOT NULL,
  amount_microcredits BIGINT NOT NULL,
  redeemed_by         TEXT NOT NULL DEFAULT '',
  redeemed_at         TEXT,
  created_at          TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_redeem_codes_code ON redeem_codes (code) WHERE code <> '';
CREATE INDEX IF NOT EXISTS idx_redeem_codes_batch ON redeem_codes (batch_id);

CREATE TABLE IF NOT EXISTS model_pricings (
  id          TEXT PRIMARY KEY,
  model_id    TEXT NOT NULL,
  version     INTEGER NOT NULL,
  currency    TEXT NOT NULL DEFAULT 'CNY',
  rules_json  TEXT NOT NULL DEFAULT '{}',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_model_pricings_model_version ON model_pricings (model_id, version);

CREATE TABLE IF NOT EXISTS topup_products (
  id                  TEXT PRIMARY KEY,
  name                TEXT NOT NULL,
  amount_microcredits BIGINT NOT NULL,
  price_cents         BIGINT NOT NULL,
  currency            TEXT NOT NULL DEFAULT 'CNY',
  stock               BIGINT NOT NULL DEFAULT 0,
  active              BOOLEAN NOT NULL DEFAULT TRUE,
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS payment_provider_configs (
  id          TEXT PRIMARY KEY,
  provider    TEXT NOT NULL,
  config_json TEXT NOT NULL DEFAULT '{}',
  active      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_provider_configs_provider
  ON payment_provider_configs (provider);

CREATE TABLE IF NOT EXISTS payment_orders (
  id                    TEXT PRIMARY KEY,
  user_id               TEXT NOT NULL,
  product_id            TEXT NOT NULL,
  provider              TEXT NOT NULL,
  provider_order_id     TEXT NOT NULL DEFAULT '',
  amount_cents          BIGINT NOT NULL,
  currency              TEXT NOT NULL DEFAULT 'CNY',
  status                TEXT NOT NULL,
  credited_microcredits BIGINT NOT NULL DEFAULT 0,
  stock_reserved        BOOLEAN NOT NULL DEFAULT FALSE,
  idempotency_key       TEXT NOT NULL DEFAULT '',
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_orders_idempotency
  ON payment_orders (user_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_payment_orders_provider_order
  ON payment_orders (provider, provider_order_id);
CREATE INDEX IF NOT EXISTS idx_payment_orders_status ON payment_orders (status, updated_at);

CREATE TABLE IF NOT EXISTS payment_notifications (
  id                TEXT PRIMARY KEY,
  provider          TEXT NOT NULL,
  provider_event_id TEXT NOT NULL,
  signature         TEXT NOT NULL DEFAULT '',
  raw_body          TEXT NOT NULL DEFAULT '',
  status            TEXT NOT NULL DEFAULT 'received',
  created_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_notifications_event
  ON payment_notifications (provider, provider_event_id) WHERE provider_event_id <> '';

CREATE TABLE IF NOT EXISTS payment_reconciliation_runs (
  id         TEXT PRIMARY KEY,
  day        TEXT NOT NULL,
  status     TEXT NOT NULL DEFAULT 'running',
  checked    BIGINT NOT NULL DEFAULT 0,
  mismatched BIGINT NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_reconciliation_runs_day
  ON payment_reconciliation_runs (day);

CREATE TABLE IF NOT EXISTS payment_reconciliation_items (
  id                TEXT PRIMARY KEY,
  run_id            TEXT NOT NULL,
  payment_order_id  TEXT NOT NULL DEFAULT '',
  kind              TEXT NOT NULL,
  detail            TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_payment_reconciliation_items_run
  ON payment_reconciliation_items (run_id, kind);

CREATE TABLE IF NOT EXISTS referral_profiles (
  user_id        TEXT PRIMARY KEY,
  code           TEXT NOT NULL,
  commission_bps BIGINT NOT NULL DEFAULT 0,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_referral_profiles_code ON referral_profiles (code) WHERE code <> '';

CREATE TABLE IF NOT EXISTS referral_bindings (
  id                TEXT PRIMARY KEY,
  referrer_user_id  TEXT NOT NULL,
  referred_user_id  TEXT NOT NULL,
  created_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_referral_bindings_referred
  ON referral_bindings (referred_user_id);
CREATE INDEX IF NOT EXISTS idx_referral_bindings_referrer
  ON referral_bindings (referrer_user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS referral_commissions (
  id                  TEXT PRIMARY KEY,
  referrer_user_id    TEXT NOT NULL,
  referred_user_id    TEXT NOT NULL,
  order_id            TEXT NOT NULL DEFAULT '',
  amount_microcredits BIGINT NOT NULL,
  reference_key       TEXT NOT NULL,
  created_at          TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_referral_commissions_reference
  ON referral_commissions (reference_key) WHERE reference_key <> '';

