-- Capability: identity. OIDC nonce binding for one-shot OAuth state rows.
-- The nonce is stored per authorization-code state and checked against the
-- id_token nonce claim; existing rows default to the empty string, which the
-- verifier treats as "no nonce bound" and therefore refuses (fail-closed).
-- Additive column on an existing table: the same DDL is valid on SQLite and
-- PostgreSQL, and the runner retries the additive ALTER on a starter race.

ALTER TABLE oauth_states ADD COLUMN nonce TEXT NOT NULL DEFAULT '';
