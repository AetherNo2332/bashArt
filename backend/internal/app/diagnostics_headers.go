package app

import (
	"encoding/json"
	"regexp"
	"strings"

	"yingce/backend/internal/redact"
)

// A header key only counts when ":" or "=" follows it. The upstream form that
// also accepts whitespace swallows prose sentences that merely mention
// "cookie" or "authorization", so it is deliberately not reproduced here.
var (
	diagnosticQuotedHeaderField = regexp.MustCompile(`(?i)"(?:proxy-authorization|authorization|set-cookie|cookie)"[ \t]*[:=][ \t]*`)
	diagnosticBareHeaderField   = regexp.MustCompile(`(?i)(^|[^-\w])(?:proxy-authorization|authorization|set-cookie|cookie)\b[ \t]*[:=][ \t]*([^\r\n]*)`)
)

func redactDiagnosticHeaders(value string) string {
	return redact.Text(redactDiagnosticBareHeaders(redactDiagnosticQuotedHeaders(value)))
}

func redactDiagnosticQuotedHeaders(value string) string {
	matches := diagnosticQuotedHeaderField.FindAllStringSubmatchIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	var result strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] < last {
			continue
		}
		result.WriteString(value[last:match[1]])
		rest := value[match[1]:]
		decoder := json.NewDecoder(strings.NewReader(rest))
		var field json.RawMessage
		if err := decoder.Decode(&field); err == nil {
			result.WriteString(`"` + redact.Placeholder + `"`)
			last = match[1] + int(decoder.InputOffset())
			continue
		}
		// Not a JSON value (truncated or hand-written log line): fall back to
		// dropping the rest of the line so the value cannot survive.
		result.WriteString(redact.Placeholder)
		newline := strings.IndexAny(rest, "\r\n")
		if newline < 0 {
			last = len(value)
			continue
		}
		last = match[1] + newline
	}
	result.WriteString(value[last:])
	return result.String()
}

func redactDiagnosticBareHeaders(value string) string {
	matches := diagnosticBareHeaderField.FindAllStringSubmatchIndex(value, -1)
	if len(matches) == 0 {
		return value
	}
	var result strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] < last {
			continue
		}
		result.WriteString(value[last:match[4]])
		result.WriteString(redact.Placeholder)
		last = match[5]
	}
	result.WriteString(value[last:])
	return result.String()
}
