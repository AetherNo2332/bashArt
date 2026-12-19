package httpx

import (
	"strconv"
	"strings"
)

// ParseIntDefault trims surrounding whitespace and parses a base-10 integer.
// A blank raw, or a value that cannot be parsed, returns fallback.
//
// This function applies no non-negativity or range rule: bounds, clamps and
// "must be >= 0" semantics are call-site policy. The caller also decides what
// status and message to write when a parameter is malformed; this function
// never reports an error.
func ParseIntDefault(raw string, fallback int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return parsed
}

// ParsePageParams parses the two optional pagination integers (page and
// page_size). A blank field uses its supplied default; a non-integer value
// returns ok=false.
//
// Neither clamp nor range rule is applied here: the default page size, the
// minimum page and the maximum page size are call-site policy, not a shared
// byte rule. When ok=false the returned values are zero and must not be
// used.
func ParsePageParams(rawPage, rawSize string, defPage, defSize int) (page, size int, ok bool) {
	page, okPage := parsePageValue(rawPage, defPage)
	size, okSize := parsePageValue(rawSize, defSize)
	return page, size, okPage && okSize
}

func parsePageValue(raw string, def int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, true
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return parsed, true
}
