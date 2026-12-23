// Package store is the persistence seam of the agentgateway operation
// journal. It owns the journal statements: the invariant layer
// (capability/agentgateway/operations) binds the parameters and owns the
// idempotency rules, while the statement text lives here — only store/ writes
// SQL (AGENTS.md \u00a73.2). The dialect-aware execution face lives in
// foundation/sqldb; assembly opens a *sqldb.DB over the connection pool and
// hands it to operations.New.
package store

// The journal statements of the agent_platform_operations table. The text is
// owned by this seam so the invariant layer never carries a statement of its
// own (guard G5-SQL-SINK).
const (
	// InsertOperationSQL records the intent of one operation when no row
	// exists yet; the conflict clause is the idempotency guard.
	InsertOperationSQL = `INSERT INTO agent_platform_operations
	(owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_user_id, idem_key) DO NOTHING`

	// SelectOperationSQL reads one journal row by owner and idempotency key.
	SelectOperationSQL = `SELECT owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at
	FROM agent_platform_operations
	WHERE owner_user_id = ? AND idem_key = ?`

	// UpdateOperationSQL writes the terminal status of one intent row; the
	// status predicate keeps a terminal row from being overwritten.
	UpdateOperationSQL = `UPDATE agent_platform_operations
	SET status = ?, result_json = ?, error_json = ?, updated_at = ?
	WHERE owner_user_id = ? AND idem_key = ? AND request_digest = ? AND status = ?`
)
