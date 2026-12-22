package internal

import (
	"strconv"
	"strings"
)

// ParseRange parses one RFC 7231 byte-range spec ("bytes=start-end",
// "bytes=start-", "bytes=-suffix") against total object bytes. ok=false when
// the spec is malformed or unsatisfiable. On success start is the inclusive
// first byte; length is the clamped range length, and length <= 0 means read
// from start to EOF. The handler maps ok=false to 416; the parser owns no HTTP
// state.
func ParseRange(header string, total int64) (start, length int64, ok bool) {
	if total <= 0 || !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes="))
	dash := strings.Index(spec, "-")
	if dash < 0 {
		return 0, 0, false
	}
	left, right := spec[:dash], spec[dash+1:]
	switch {
	case left == "" && right != "":
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		start = total - suffix
		if start < 0 {
			start = 0
		}
		length = total - start
	case right == "":
		s, err := strconv.ParseInt(left, 10, 64)
		if err != nil || s < 0 {
			return 0, 0, false
		}
		start = s
		length = 0 // to EOF
	default:
		s, err1 := strconv.ParseInt(left, 10, 64)
		e, err2 := strconv.ParseInt(right, 10, 64)
		if err1 != nil || err2 != nil || s < 0 || e < s {
			return 0, 0, false
		}
		start = s
		if e >= total {
			e = total - 1
		}
		length = e - s + 1
	}
	if start >= total {
		return 0, 0, false
	}
	return start, length, true
}
