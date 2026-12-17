-- Capability: agent. Long-term memory is owned by the agent store; owner and
-- exact scope are part of the primary key so accounts/scopes never collide.

CREATE TABLE IF NOT EXISTS agent_memories (
  owner_user_id TEXT NOT NULL,
  scope_type    TEXT NOT NULL,
  scope_id      TEXT NOT NULL,
  namespace     TEXT NOT NULL DEFAULT 'default',
  key           TEXT NOT NULL,
  content       TEXT NOT NULL,
  version       BIGINT NOT NULL DEFAULT 1,
  expires_at    TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  PRIMARY KEY (owner_user_id, scope_type, scope_id, namespace, key)
);

CREATE INDEX IF NOT EXISTS idx_agent_memories_expires
  ON agent_memories (expires_at);
