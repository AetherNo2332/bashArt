package internal

import (
	"net/url"
	"strings"
	"unicode"
)

// downloadFallbackName is the disposition filename when the object key carries
// no usable basename after sanitizing.
const downloadFallbackName = "download"

// SanitizeDownloadFilename derives a safe Content-Disposition filename from an
// object key. The basename wins; backslashes and forward slashes become
// underscores, control characters are stripped, and an empty result falls back
// to the object-key basename (then a generic name).
func SanitizeDownloadFilename(key string) string {
	base := downloadKeyBasename(key)
	var b strings.Builder
	for _, r := range base {
		switch {
		case r == '\\' || r == '/':
			b.WriteByte('_')
		case unicode.IsControl(r):
			// drop control characters (including NUL, CR, LF, DEL)
		default:
			b.WriteRune(r)
		}
	}
	name := strings.TrimSpace(b.String())
	if name == "" {
		name = base
	}
	if name == "" {
		name = downloadFallbackName
	}
	return name
}

// downloadKeyBasename returns the last path segment of the key, treating both
// "/" and "\" as separators. An empty key yields an empty string.
func downloadKeyBasename(key string) string {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	key = strings.ReplaceAll(key, "\\", "/")
	if i := strings.LastIndex(key, "/"); i >= 0 {
		key = key[i+1:]
	}
	return key
}

// ContentDisposition builds a RFC 5987 Content-Disposition header value. The
// disposition is "inline" or "attachment"; filename is the sanitized download
// name. The quoted ASCII parameter carries a control-char-free fallback, and
// filename* carries the UTF-8 percent-encoded name so non-ASCII survives.
func ContentDisposition(disposition, filename string) string {
	if disposition != "attachment" {
		disposition = "inline"
	}
	name := SanitizeDownloadFilename(filename)
	ascii := asciiFallback(name)
	encoded := url.QueryEscape(name)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	return disposition + `; filename="` + ascii + `"; filename*=UTF-8''` + encoded
}

// asciiFallback strips non-ASCII and quote characters for the quoted filename
// parameter. It never returns an empty string: the generic fallback name is
// used when nothing remains.
func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r > 0x7e || r == '"' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" || strings.HasPrefix(out, ".") {
		return downloadFallbackName
	}
	return out
}
