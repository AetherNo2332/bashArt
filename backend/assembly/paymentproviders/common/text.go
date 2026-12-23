package common

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const cstOffset = 8 * 60 * 60

// CST is the China Standard Time fixed zone used by Alipay and several bills.
var CST = time.FixedZone("CST", cstOffset)

// TruncateUTF8Bytes trims whitespace and cuts value at a UTF-8 byte limit
// without splitting a rune.
func TruncateUTF8Bytes(value string, limit int) string {
	value = strings.TrimSpace(value)
	for len(value) > limit {
		runes := []rune(value)
		if len(runes) == 0 {
			return ""
		}
		value = string(runes[:len(runes)-1])
	}
	return value
}

// FirstNonEmpty returns the first trimmed non-empty string.
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ParseBodyValues parses a callback as form-urlencoded or a flat JSON object,
// preserving numeric values as exact json.Number strings.
func ParseBodyValues(raw []byte) (url.Values, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty notification body")
	}
	if trimmed[0] == '{' {
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.UseNumber()
		var object map[string]any
		if err := decoder.Decode(&object); err != nil {
			return nil, err
		}
		values := make(url.Values, len(object))
		for key, value := range object {
			if key == "" || value == nil {
				continue
			}
			switch typed := value.(type) {
			case string:
				values.Set(key, typed)
			case json.Number:
				values.Set(key, typed.String())
			case bool:
				values.Set(key, strconv.FormatBool(typed))
			}
		}
		return values, nil
	}
	return url.ParseQuery(string(trimmed))
}

// ParseUniqueBodyValues parses a callback and rejects any key appearing more
// than once (required by the epay protocol).
func ParseUniqueBodyValues(raw []byte) (map[string]string, error) {
	values, err := ParseBodyValues(raw)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(values))
	for key, items := range values {
		if len(items) != 1 {
			return nil, fmt.Errorf("duplicate parameter %q", key)
		}
		result[key] = items[0]
	}
	return result, nil
}

// ValuesToMap flattens url.Values by taking the first value per key.
func ValuesToMap(values url.Values) map[string]string {
	result := make(map[string]string, len(values))
	for key, items := range values {
		if len(items) > 0 {
			result[key] = items[0]
		}
	}
	return result
}

// CanonicalSorted builds "k=v&..." from decoded values in ascending key order,
// excluding sign/sign_type/empty values. The values are never URL-encoded.
func CanonicalSorted(values map[string]string, exclude ...string) string {
	skip := make(map[string]struct{}, len(exclude))
	for _, key := range exclude {
		skip[key] = struct{}{}
	}
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if _, ignored := skip[key]; ignored || value == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, "&")
}

