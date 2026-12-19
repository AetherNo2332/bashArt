-- Capability: payment. Owns the top-up product catalogue, checkout orders,
-- the verified gateway callback inbox, T+1 reconciliation runs and their items.
-- These tables were split out of the billing capability on 2026-12-18 (renamed
-- from 00046_payment.sql to 00048_payment.sql when main's 00046_mail.sql landed
-- first); the wallet ledger, billing orders, pricing snapshots and redeem codes
-- stay in billing, and affiliate commissions live in 00047_affiliate.sql.

CREATE TABLE IF NOT EXISTS topup_products (
  id                  TEXT PRIMARY KEY,
  name                TEXT NOT NULL,
  amount_microcredits BIGINT NOT NULL,
  price_cents         BIGINT NOT NULL,
  currency            TEXT NOT NULL DEFAULT 'CNY',
  stock               BIGINT NOT NULL DEFAULT 0,
  active              BOOLEAN NOT NULL DEFAULT TRUE,
  -- kind is 'credits' for existing rows; storage_bytes / storage_days and the
  -- per-user purchase cap carry the legacy product entitlement shape.
  kind                TEXT NOT NULL DEFAULT 'credits',
  storage_bytes       BIGINT NOT NULL DEFAULT 0,
  storage_days        BIGINT NOT NULL DEFAULT 0,
  per_user_limit      BIGINT NOT NULL DEFAULT 0,
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS payment_orders (
  id                    TEXT PRIMARY KEY,
  user_id               TEXT NOT NULL,
  product_id            TEXT NOT NULL,
  provider              TEXT NOT NULL,
  provider_order_id     TEXT NOT NULL DEFAULT '',
  trade_no              TEXT NOT NULL DEFAULT '',
  amount_cents          BIGINT NOT NULL,
  paid_cents            BIGINT NOT NULL DEFAULT 0,
  currency              TEXT NOT NULL DEFAULT 'CNY',
  status                TEXT NOT NULL,
  credited_microcredits BIGINT NOT NULL DEFAULT 0,
  stock_reserved        BOOLEAN NOT NULL DEFAULT FALSE,
  pay_url               TEXT NOT NULL DEFAULT '',
  idempotency_key       TEXT NOT NULL DEFAULT '',
  created_at             TEXT NOT NULL,
  updated_at             TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_orders_idempotency
  ON payment_orders (user_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_payment_orders_provider_order
  ON payment_orders (provider, provider_order_id);
CREATE INDEX IF NOT EXISTS idx_payment_orders_status ON payment_orders (status, updated_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_orders_provider_trade_no
  ON payment_orders (provider, trade_no) WHERE trade_no <> '';

CREATE TABLE IF NOT EXISTS payment_notifications (
  id                TEXT PRIMARY KEY,
  provider          TEXT NOT NULL,
  provider_event_id TEXT NOT NULL,
  provider_order_id TEXT NOT NULL DEFAULT '',
  signature         TEXT NOT NULL DEFAULT '',
  raw_body          TEXT NOT NULL DEFAULT '',
  status            TEXT NOT NULL DEFAULT 'received',
  attempts          INTEGER NOT NULL DEFAULT 0,
  next_attempt_at   TEXT NOT NULL DEFAULT '',
  last_error        TEXT NOT NULL DEFAULT '',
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
