-- Capability: identity. Owns principals, sessions, federated identities,
-- verification codes and the email delivery log.
-- The old implementation kept email_verification_codes and auth_verifications as
-- two tables for one code: verification_codes is the single merged table.

CREATE TABLE IF NOT EXISTS users (
  id                TEXT PRIMARY KEY,
  username          TEXT NOT NULL DEFAULT '',
  email             TEXT NOT NULL DEFAULT '',
  phone             TEXT NOT NULL DEFAULT '',
  email_verified_at TEXT,
  phone_verified_at TEXT,
  display_name      TEXT NOT NULL DEFAULT '',
  avatar_mode       TEXT NOT NULL DEFAULT 'preset',
  avatar_preset     TEXT NOT NULL DEFAULT '',
  avatar_version    INTEGER NOT NULL DEFAULT 0,
  avatar_object_key TEXT NOT NULL DEFAULT '',
  role              TEXT NOT NULL DEFAULT 'user',
  status            TEXT NOT NULL DEFAULT 'active',
  is_promoter       BOOLEAN NOT NULL DEFAULT FALSE,
  user_group        TEXT NOT NULL DEFAULT 'default',
  password_hash     TEXT NOT NULL DEFAULT '',
  last_login_at     TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users (username) WHERE username <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users (email) WHERE email <> '';
CREATE INDEX IF NOT EXISTS idx_users_role_status ON users (role, status);
CREATE INDEX IF NOT EXISTS idx_users_created_at ON users (created_at);

CREATE TABLE IF NOT EXISTS auth_sessions (
  id                 TEXT PRIMARY KEY,
  user_id            TEXT NOT NULL,
  token_hash         TEXT NOT NULL,
  reauthenticated_at TEXT,
  expires_at         TEXT NOT NULL,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_auth_sessions_token_hash ON auth_sessions (token_hash);
CREATE INDEX IF NOT EXISTS idx_auth_sessions_user ON auth_sessions (user_id, expires_at);

CREATE TABLE IF NOT EXISTS user_identities (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL,
  provider          TEXT NOT NULL,
  subject           TEXT NOT NULL,
  provider_username TEXT NOT NULL DEFAULT '',
  avatar_url        TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_identities_provider_subject
  ON user_identities (provider, subject) WHERE subject <> '';
CREATE INDEX IF NOT EXISTS idx_user_identities_user ON user_identities (user_id);

CREATE TABLE IF NOT EXISTS oauth_states (
  id                TEXT PRIMARY KEY,
  provider          TEXT NOT NULL,
  state_hash        TEXT NOT NULL,
  code_verifier     TEXT NOT NULL DEFAULT '',
  reauth_user_id    TEXT NOT NULL DEFAULT '',
  reauth_session_id TEXT NOT NULL DEFAULT '',
  next_path         TEXT NOT NULL DEFAULT '',
  accepted_terms    BOOLEAN NOT NULL DEFAULT FALSE,
  expires_at        TEXT NOT NULL,
  used_at           TEXT,
  created_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_oauth_states_state_hash ON oauth_states (state_hash);
CREATE INDEX IF NOT EXISTS idx_oauth_states_expires_at ON oauth_states (expires_at);

CREATE TABLE IF NOT EXISTS verification_codes (
  id              TEXT PRIMARY KEY,
  user_id         TEXT NOT NULL DEFAULT '',
  session_id      TEXT NOT NULL DEFAULT '',
  target          TEXT NOT NULL,
  channel         TEXT NOT NULL,
  purpose         TEXT NOT NULL,
  code_hash       TEXT NOT NULL DEFAULT '',
  credential_hash TEXT NOT NULL DEFAULT '',
  attempts        INTEGER NOT NULL DEFAULT 0,
  expires_at      TEXT NOT NULL,
  used_at         TEXT,
  created_at      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_verification_codes_target
  ON verification_codes (target, purpose, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_verification_codes_expires_at ON verification_codes (expires_at);

CREATE TABLE IF NOT EXISTS email_logs (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL DEFAULT '',
  to_address TEXT NOT NULL DEFAULT '',
  template   TEXT NOT NULL DEFAULT '',
  subject    TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT 'queued',
  error      TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_email_logs_created_at ON email_logs (created_at);

