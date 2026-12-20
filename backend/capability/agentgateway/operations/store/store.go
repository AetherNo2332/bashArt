// Package store previously held the local database/sql adapter for the
// agentgateway operation journal. The dialect-aware execution face now lives in
// foundation/sqldb; assembly opens a *sqldb.DB over the connection pool and
// hands it to operations.New. This package is retained as the journal's
// persistence seam location and no longer defines a local tx.DB/tx.Tx adapter.
package store
