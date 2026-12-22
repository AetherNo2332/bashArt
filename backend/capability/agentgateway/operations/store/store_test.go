package store_test

import (
	"strings"
	"testing"

	"bashart/backend/capability/agentgateway/operations/store"
)

// The journal statements are owned by this seam: the invariant layer binds
// the parameters and owns the idempotency rules, the store owns the text.
// These assertions pin that ownership and the portable placeholder shape.
func TestJournalStatementsAreOwnedByTheStoreSeam(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"insert", store.InsertOperationSQL},
		{"select", store.SelectOperationSQL},
		{"update", store.UpdateOperationSQL},
	}
	for _, c := range cases {
		if !strings.Contains(c.sql, "agent_platform_operations") {
			t.Errorf("%s statement must name the journal table: %s", c.name, c.sql)
		}
		if strings.Contains(c.sql, "$") {
			t.Errorf("%s statement must keep the portable '?' placeholder: %s", c.name, c.sql)
		}
		if !strings.Contains(c.sql, "?") {
			t.Errorf("%s statement must bind its parameters: %s", c.name, c.sql)
		}
	}
	if !strings.Contains(store.InsertOperationSQL, "ON CONFLICT (owner_user_id, idem_key) DO NOTHING") {
		t.Errorf("insert statement must keep the atomic conflict handling: %s", store.InsertOperationSQL)
	}
	if !strings.Contains(store.UpdateOperationSQL, "AND status = ?") {
		t.Errorf("update statement must keep the terminal-row guard: %s", store.UpdateOperationSQL)
	}
}
