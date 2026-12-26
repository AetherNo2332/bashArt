// Package httpx carries the pure HTTP byte-layer rules shared by every surface
// handler: JSON response writing, bounded strict JSON decoding, plain integer
// query parsing, and a sanitizing CSV writer.
//
// This package holds no business semantics. Error classification (which
// sentinel maps to which class/status/message), actor and authorization
// resolution, per-domain body-size defaults, pagination defaults and range
// clamps, and per-domain response envelopes all stay at the call site. It
// imports only the standard library and foundation/errclass; it never reaches
// capability/, modules/, assembly/ or cmd/, and it does not import
// database/sql.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"bashart/backend/foundation/errclass"
)

// ErrTrailingData is returned by DecodeJSON when the body carries a second
// JSON document or any other trailing content after the first document.
var ErrTrailingData = errors.New("httpx: trailing data after JSON body")

// StatusResult is the shared pure-value receipt for a write that returns only
// an action status. It is the single field source of truth; capability api
// packages alias it under their own receipt names instead of re-declaring the
// same shape. Empty-body 200 paths are unchanged.
type StatusResult struct {
	Status string `json:"status"`
}

// WriteJSON sets the JSON content type, writes the status code and encodes
// body as one JSON document. A nil body encodes to `null`.
//
// Encoding and write failures are ignored, matching the existing surface
// behavior: the header and status have already been written by the time the
// encoder runs, so nothing further can be reported cleanly.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// WriteError writes a flat error envelope {"code": code, "message": message}
// with the given status.
//
// Domains that use a nested envelope (for example {"error": {"code": ...,
// "message": ...}}) or carry extra fields (reason, subcode, conflicts) keep
// that shape at the call site; this helper does not encode a domain-specific
// body.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]string{"code": code, "message": message})
}

// DecodeJSON decodes one strict JSON document from r.Body into dst, bounded by
// maxBytes. Unknown fields are rejected, and any trailing data after the first
// document is rejected with ErrTrailingData.
//
// Boundary behavior:
//
//   - Empty body: the first Decode returns io.EOF. The caller decides whether
//     an empty or optional body is acceptable; this function does not treat
//     EOF as success or failure.
//   - Unknown field, syntax error or type mismatch: the decoder error is
//     returned unchanged.
//   - Body exceeds maxBytes: an error for which IsTooLarge reports true.
//   - Trailing data after the document: ErrTrailingData.
//
// The size limit itself is supplied by the call site; this package owns no
// default body size.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(new(struct{})); err != io.EOF {
		return ErrTrailingData
	}
	return nil
}

// IsTooLarge reports whether err is a body-size exceeded error produced by the
// bounded decoder (http.MaxBytesReader). Call sites map this to their own
// request-too-large status and message.
func IsTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

// ClassifiedCode keeps the stable code of a classified error and falls back to
// fallback when the error carries none. This is the pure errclass fallback
// rule; which sentinel maps to which class, status and message stays at the
// call site. A nil error returns fallback.
func ClassifiedCode(err error, fallback string) string {
	if code := errclass.Code(err); code != "" {
		return code
	}
	return fallback
}
