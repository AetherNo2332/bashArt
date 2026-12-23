package http_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/channeladmin/api"
	channeladminstore "bashart/backend/capability/channeladmin/store"
	channeladminhttp "bashart/backend/capability/channeladmin/surface/http"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// storeCallLogReader adapts the real store's tuple-returning read methods to
// the api.CallLogReader the HTTP surface consumes, mirroring the module's thin
// projection without referencing api.Deps outside its allowed importers.
type storeCallLogReader struct {
	store *channeladminstore.S
}

func (r storeCallLogReader) CallLogs(ctx context.Context, filter api.CallLogFilter) (api.CallLogPage, error) {
	items, total, err := r.store.CallLogs(ctx, filter)
	if err != nil {
		return api.CallLogPage{}, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	return api.CallLogPage{Items: items, Total: total, Page: page}, nil
}

func (r storeCallLogReader) CallLogByID(ctx context.Context, id string) (api.ApiCallLog, error) {
	return r.store.CallLogByID(ctx, id)
}

func (r storeCallLogReader) CallLogStats(ctx context.Context, filter api.CallLogFilter) (api.CallLogStats, error) {
	return r.store.CallLogStats(ctx, filter)
}

// newCallLogExportFlow wires the real SQLite store (through migrations.Apply)
// and the real HTTP call-log handler.
func newCallLogExportFlow(t *testing.T) (*channeladminhttp.CallLogHandler, *channeladminstore.S) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	store, err := channeladminstore.New(channeladminstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	handler, err := channeladminhttp.NewCallLogHandler(channeladminhttp.CallLogDeps{
		Reader: storeCallLogReader{store: store},
		Authorize: func(context.Context, *http.Request) (string, error) {
			return "admin-1", nil
		},
	})
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	return handler, store
}

func serveCallLogExport(handler *channeladminhttp.CallLogHandler, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func parseCallLogExport(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int) [][]string {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%s)", recorder.Code, wantStatus, recorder.Body.String())
	}
	rows, err := csv.NewReader(bytes.NewReader(recorder.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v (body=%s)", err, recorder.Body.String())
	}
	return rows
}

func TestCallLogExportHTTP_IncludesAllMatchingRows(t *testing.T) {
	handler, store := newCallLogExportFlow(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	modelACount := 0
	for i := 0; i < 45; i++ {
		model := "model-a"
		if i%3 == 0 {
			model = "model-b"
		} else {
			modelACount++
		}
		if err := store.InsertCallLog(ctx, api.ApiCallLog{
			ID: fmt.Sprintf("cl-%02d", i+1), UserID: "u1", ChannelID: "c1",
			Model: model, Capability: "image", Operation: "create", Status: "succeeded",
			HTTPStatus: 200, LatencyMS: int64(i + 1),
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("insert log %d: %v", i, err)
		}
	}
	if modelACount != 30 {
		t.Fatalf("test seed model-a count = %d, want 30", modelACount)
	}

	// Unfiltered export over the real store covers all 45 rows, not the list
	// endpoint's default 20.
	rows := parseCallLogExport(t, serveCallLogExport(handler, "/admin/api-logs/export.csv"), http.StatusOK)
	if len(rows) != 46 {
		t.Fatalf("unfiltered csv rows = %d, want 46 (header + 45)", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		if seen[row[0]] {
			t.Fatalf("duplicate exported id %q", row[0])
		}
		seen[row[0]] = true
	}
	if len(seen) != 45 {
		t.Fatalf("unique exported ids = %d, want 45", len(seen))
	}

	// Filtered export keeps only the matching rows.
	filtered := parseCallLogExport(t, serveCallLogExport(handler,
		"/admin/api-logs/export.csv?model=model-a&status=succeeded"), http.StatusOK)
	if len(filtered) != modelACount+1 {
		t.Fatalf("filtered csv rows = %d, want %d", len(filtered), modelACount+1)
	}
	for _, row := range filtered[1:] {
		if row[4] != "model-a" || row[9] != "succeeded" {
			t.Fatalf("filtered export leaked non-matching row: %v", row)
		}
	}

	// Export ignores page/page_size; the list endpoint still honours its default page.
	pagedExport := parseCallLogExport(t, serveCallLogExport(handler,
		"/admin/api-logs/export.csv?page=2&page_size=5"), http.StatusOK)
	if len(pagedExport) != 46 {
		t.Fatalf("paged-query csv rows = %d, want 46 (pagination must not trim export)", len(pagedExport))
	}
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/admin/api-logs", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", listRec.Code, listRec.Body.String())
	}
	var page api.CallLogPage
	if err := json.Unmarshal(listRec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if page.Total != 45 || len(page.Items) != 20 {
		t.Fatalf("list page total=%d items=%d, want total 45 and default page 20", page.Total, len(page.Items))
	}
}
