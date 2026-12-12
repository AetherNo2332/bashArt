package frame

import (
	"errors"
	"net/http"
	"strconv"

	"yingce/backend/internal/eventbus/contract"
)

// ErrNumericCursorRequired is the user-visible rejection for a numeric replay
// cursor that is not a non-negative integer. Handlers return it verbatim so a
// bad reconnect fails with one stable message instead of a parser error.
var ErrNumericCursorRequired = errors.New("after 或 Last-Event-ID 必须是非负整数")

// NumericCursor renders a positive replay sequence as an SSE id. Non-positive
// sequences have no replay cursor, so state observations never emit an id line.
func NumericCursor(sequence int64) contract.Cursor {
	if sequence <= 0 {
		return ""
	}
	return SequenceCursor(sequence)
}

// SequenceCursor renders any sequence as an SSE id. Streams whose id is a
// required record key (worker wake events) always emit it.
func SequenceCursor(sequence int64) contract.Cursor {
	return contract.Cursor(strconv.FormatInt(sequence, 10))
}

// ReadCursor reads ?after= and Last-Event-ID under the supplied policy. It is
// the single place that knows where the two replay candidates live.
func ReadCursor(r *http.Request, policy contract.CursorMergePolicy) (contract.Cursor, error) {
	if r == nil {
		return "", contract.ErrInvalidCursor
	}
	query := ""
	if r.URL != nil {
		query = r.URL.Query().Get(SSECursorQuery)
	}
	return contract.MergeCursor(query, r.Header.Get(SSECursorHeader), policy)
}

// ReadMaxNumericCursor reads the replay cursor of a task text stream. Both
// candidates must parse, and the larger one wins so a reconnect never moves
// backwards. An omitted cursor reads as 0; any invalid candidate is rejected.
func ReadMaxNumericCursor(r *http.Request) (int64, error) {
	return readNumericCursor(r, contract.CursorMax)
}

// ReadHeaderFirstNumericCursor reads the replay cursor of an internal agent
// stream. Last-Event-ID wins and ?after= is used only when the header is
// absent; either candidate must still parse as a non-negative integer.
func ReadHeaderFirstNumericCursor(r *http.Request) (int64, error) {
	return readNumericCursor(r, contract.CursorHeaderFirst)
}

func readNumericCursor(r *http.Request, policy contract.CursorMergePolicy) (int64, error) {
	merged, err := ReadCursor(r, policy)
	if err != nil {
		return 0, ErrNumericCursorRequired
	}
	if merged.Empty() {
		return 0, nil
	}
	value, ok := contract.ParseCursorNumber(string(merged))
	if !ok {
		return 0, ErrNumericCursorRequired
	}
	return value, nil
}
