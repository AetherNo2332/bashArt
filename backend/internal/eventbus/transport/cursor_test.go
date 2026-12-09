package transport

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/eventbus/contract"
)

func TestCursorOpaqueRoundTrip(t *testing.T) {
	for _, id := range []string{"evt-uuid", "AZaz09-_.:~", "007"} {
		cursor := contract.CursorForEnvelope(contract.Envelope{ID: id})
		if cursor != contract.Cursor(id) {
			t.Fatalf("emitted cursor = %q, want %q", cursor, id)
		}
		merged, err := contract.MergeCursor("", string(cursor), contract.CursorHeaderFirst)
		if err != nil {
			t.Fatalf("header-first rejected emitted cursor %q: %v", cursor, err)
		}
		if merged != cursor {
			t.Fatalf("round trip changed cursor: got %q, want %q", merged, cursor)
		}

		request := httptest.NewRequest(http.MethodGet, "/stream", nil)
		request.Header.Set("Last-Event-ID", string(cursor))
		parsed, err := ParseCursor(request, contract.CursorHeaderFirst)
		if err != nil {
			t.Fatalf("ParseCursor rejected emitted cursor %q: %v", cursor, err)
		}
		if parsed != cursor {
			t.Fatalf("ParseCursor changed cursor: got %q, want %q", parsed, cursor)
		}
	}
}
