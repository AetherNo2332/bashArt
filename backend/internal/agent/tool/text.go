package tool

import (
	"fmt"
	"strings"
)

// TextCatalog is the parsed model-facing tool description catalog. Callers own
// the markdown bytes; this package only parses and resolves keys.
type TextCatalog struct {
	values map[string]string
}

// NewTextCatalog parses a description markdown catalog.
func NewTextCatalog(markdown string) *TextCatalog {
	return &TextCatalog{values: ParseText(markdown)}
}

// Text returns the description for key. A missing key panics: a schema without
// its authored description must fail at startup, not silently ship empty.
func (c *TextCatalog) Text(key string) string {
	if c != nil {
		if value, ok := c.values[key]; ok {
			return value
		}
	}
	panic(fmt.Sprintf("missing Cloud Agent tool description: %s", key))
}

// ParseText parses the markdown description catalog. Checkout line endings must
// not change the schema sent to the model.
func ParseText(markdown string) map[string]string {
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	catalog := map[string]string{}
	var heading string
	var body []string
	flush := func() {
		if heading == "" {
			return
		}
		value := strings.TrimSpace(strings.Join(body, "\n"))
		if value == "" {
			panic(fmt.Sprintf("empty Cloud Agent tool description: %s", heading))
		}
		if _, exists := catalog[heading]; exists {
			panic(fmt.Sprintf("duplicate Cloud Agent tool description: %s", heading))
		}
		catalog[heading] = value
	}
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			heading = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			body = nil
		} else if heading != "" {
			body = append(body, line)
		}
	}
	flush()
	return catalog
}
