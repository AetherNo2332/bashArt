package httpx

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strings"
	"unicode"
)

// ErrTooManyRows is returned by RenderCSV when the row count exceeds the
// caller-supplied limit. No output is produced in that case.
var ErrTooManyRows = errors.New("httpx: too many CSV rows")

// SanitizeCSVField neutralizes one field so a spreadsheet cannot evaluate it
// as a formula. Leading whitespace, BOM and control characters are stripped
// before the decision; a field whose first surviving character is one of
// `= + - @`, or that contains a tab, carriage return or line feed anywhere,
// is prefixed with an apostrophe. Empty fields pass through unchanged.
//
// The rule mirrors the historical payment records export: a payload padded
// with spaces, control characters or a BOM cannot bypass the defense by
// hiding a formula-leading character behind padding.
func SanitizeCSVField(value string) string {
	if value == "" {
		return value
	}
	candidate := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	if candidate == "" {
		return value
	}
	switch candidate[0] {
	case '=', '+', '-', '@':
		return "'" + value
	}
	if strings.ContainsAny(value, "\t\r\n") {
		return "'" + value
	}
	return value
}

// RenderCSV sanitizes and writes rows as one CSV document. Each field is
// passed through SanitizeCSVField before the csv encoder quotes it.
//
// maxRows bounds the number of rows: maxRows <= 0 means unlimited; when
// len(rows) exceeds maxRows, ErrTooManyRows is returned without writing
// anything. Column order and headers are assembled by the caller; this
// package owns no domain-specific column set.
func RenderCSV(rows [][]string, maxRows int) ([]byte, error) {
	if maxRows > 0 && len(rows) > maxRows {
		return nil, ErrTooManyRows
	}
	var builder strings.Builder
	writer := csv.NewWriter(&builder)
	for _, row := range rows {
		for i := range row {
			row[i] = SanitizeCSVField(row[i])
		}
		_ = writer.Write(row)
	}
	writer.Flush()
	return []byte(builder.String()), nil
}

// WriteCSV sets the CSV content type and attachment disposition and streams
// body with status 200. The caller supplies the already-rendered CSV bytes;
// this helper does not sanitize or re-encode them.
func WriteCSV(w http.ResponseWriter, filename string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
