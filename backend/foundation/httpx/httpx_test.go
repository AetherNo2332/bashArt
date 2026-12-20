package httpx

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/foundation/errclass"
)

func TestWriteJSON_SetsContentTypeStatusAndBody(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]string{"status": "recorded"})

	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
	body := strings.TrimSpace(rec.Body.String())
	if body != `{"status":"recorded"}` {
		t.Fatalf("body = %q", body)
	}
}

func TestWriteJSON_NilBodyEncodesNull(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusOK, nil)

	if body := strings.TrimSpace(rec.Body.String()); body != "null" {
		t.Fatalf("body = %q", body)
	}
}

func TestWriteError_FlatEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusBadRequest, "audit.body", "invalid JSON body")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	body := strings.TrimSpace(rec.Body.String())
	if body != `{"code":"audit.body","message":"invalid JSON body"}` {
		t.Fatalf("body = %q", body)
	}
}

func TestDecodeJSON_ValidDocument(t *testing.T) {
	var dst struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ada","age":36}`))

	if err := DecodeJSON(httptest.NewRecorder(), req, &dst, 1<<20); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if dst.Name != "ada" || dst.Age != 36 {
		t.Fatalf("dst = %+v", dst)
	}
}

func TestDecodeJSON_EmptyBodyReturnsEOF(t *testing.T) {
	var dst struct{ Name string }
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))

	err := DecodeJSON(httptest.NewRecorder(), req, &dst, 1<<20)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want io.EOF", err)
	}
}

func TestDecodeJSON_UnknownFieldRejected(t *testing.T) {
	var dst struct{ Name string }
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ada","unknown":1}`))

	err := DecodeJSON(httptest.NewRecorder(), req, &dst, 1<<20)
	if err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestDecodeJSON_TrailingDataRejected(t *testing.T) {
	var dst struct{ Name string }
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"ada"} {"name":"grace"}`))

	err := DecodeJSON(httptest.NewRecorder(), req, &dst, 1<<20)
	if !errors.Is(err, ErrTrailingData) {
		t.Fatalf("err = %v, want ErrTrailingData", err)
	}
}

func TestDecodeJSON_OversizedBodyIsTooLarge(t *testing.T) {
	var dst struct{ Name string }
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("12345"))

	err := DecodeJSON(httptest.NewRecorder(), req, &dst, 4)
	if err == nil {
		t.Fatal("oversized body accepted")
	}
	if !IsTooLarge(err) {
		t.Fatalf("IsTooLarge(%v) = false", err)
	}
}

func TestDecodeJSON_TypeMismatchReturnsDecoderError(t *testing.T) {
	var dst struct{ Age int }
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"age":"not-a-number"}`))

	err := DecodeJSON(httptest.NewRecorder(), req, &dst, 1<<20)
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, ErrTrailingData) {
		t.Fatalf("err = %v, want decoder mismatch error", err)
	}
}

func TestParseIntDefault(t *testing.T) {
	cases := []struct {
		raw      string
		fallback int
		want     int
	}{
		{"", 20, 20},
		{"   ", 20, 20},
		{"42", 20, 42},
		{"abc", 20, 20},
		{"-7", 20, -7}, // no non-negativity rule: bounds stay at call site
	}
	for _, tc := range cases {
		if got := ParseIntDefault(tc.raw, tc.fallback); got != tc.want {
			t.Errorf("ParseIntDefault(%q, %d) = %d, want %d", tc.raw, tc.fallback, got, tc.want)
		}
	}
}

func TestParsePageParams(t *testing.T) {
	page, size, ok := ParsePageParams("", "", 1, 20)
	if !ok || page != 1 || size != 20 {
		t.Fatalf("defaults = %d %d %v", page, size, ok)
	}

	page, size, ok = ParsePageParams("3", "50", 1, 20)
	if !ok || page != 3 || size != 50 {
		t.Fatalf("values = %d %d %v", page, size, ok)
	}

	if _, _, ok := ParsePageParams("x", "50", 1, 20); ok {
		t.Fatal("non-integer page accepted")
	}
	if _, _, ok := ParsePageParams("3", "y", 1, 20); ok {
		t.Fatal("non-integer page_size accepted")
	}
}

func TestSanitizeCSVField(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"plain", "plain"},
		{"=HYPERLINK(\"http://x\")", "'=HYPERLINK(\"http://x\")"},
		{"  +1", "'  +1"},
		{"\ufeff-1", "'\ufeff-1"},
		{"@mail", "'@mail"},
		{"a\tb", "'a\tb"},
		{"a\rb", "'a\rb"},
		{"a\nb", "'a\nb"},
		{"   ", "   "}, // padding strips to empty: original preserved
	}
	for _, tc := range cases {
		if got := SanitizeCSVField(tc.in); got != tc.want {
			t.Errorf("SanitizeCSVField(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRenderCSV_SanitizesAndQuotes(t *testing.T) {
	rows := [][]string{
		{"id", "note"},
		{"=cmd", "plain, comma"},
		{"a", "line\nbreak"},
	}
	out, err := RenderCSV(rows, 0)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	body := string(out)
	if !strings.Contains(body, "'=cmd") {
		t.Fatalf("formula field not sanitized: %q", body)
	}
	if !strings.Contains(body, `"plain, comma"`) {
		t.Fatalf("comma field not quoted: %q", body)
	}
	if !strings.Contains(body, `'line`) {
		t.Fatalf("newline field not sanitized: %q", body)
	}
}

func TestRenderCSV_RowLimit(t *testing.T) {
	rows := [][]string{{"a"}, {"b"}, {"c"}}

	if _, err := RenderCSV(rows, 2); !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("err = %v, want ErrTooManyRows", err)
	}

	out, err := RenderCSV(rows, 0)
	if err != nil {
		t.Fatalf("unlimited render: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("unlimited render produced no output")
	}
}

func TestWriteCSV_HeadersStatusBody(t *testing.T) {
	rec := httptest.NewRecorder()
	body := []byte("id,note\n1,hello\n")

	WriteCSV(rec, "items.csv", body)

	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="items.csv"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.EqualFold(rec.Body.String(), string(body)) {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestClassifiedCode(t *testing.T) {
	classified := errclass.NewError(errclass.ClassInvalid, "audit.invalid", "bad")
	if got := ClassifiedCode(classified, "audit.internal"); got != "audit.invalid" {
		t.Fatalf("classified code = %q", got)
	}

	plain := errors.New("boom")
	if got := ClassifiedCode(plain, "audit.internal"); got != "audit.internal" {
		t.Fatalf("fallback code = %q", got)
	}

	if got := ClassifiedCode(nil, "audit.internal"); got != "audit.internal" {
		t.Fatalf("nil fallback code = %q", got)
	}
}
