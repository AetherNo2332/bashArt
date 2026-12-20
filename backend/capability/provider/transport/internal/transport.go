package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"bashart/backend/capability/provider/api"
	"bashart/backend/foundation/redact"
)

const (
	requestTimeoutDefault = 5 * time.Minute
	maxResponseBytes      = 64 << 20
	maxErrorBytes         = 64 << 10
)

// Fetch is the neutral outbound port shape used inside this invariant subpackage.
type Fetch interface {
	Do(ctx context.Context, request api.FetchRequest) (api.FetchResponse, error)
}

// Deps is the internal constructor input.
type Deps struct {
	Fetch Fetch
	// Timeout resolves the per-request timeout; nil or non-positive falls back
	// to requestTimeoutDefault.
	Timeout func() time.Duration
}

// T executes upstream requests.
type T struct {
	fetch   Fetch
	timeout func() time.Duration
}

// New validates the Fetch port.
func New(deps Deps) (*T, error) {
	if deps.Fetch == nil {
		return nil, errors.New("provider/transport: Fetch is required")
	}
	return &T{fetch: deps.Fetch, timeout: deps.Timeout}, nil
}

// requestTimeout resolves the configured per-request timeout, falling back to
// the fail-closed default when the resolver is absent or returns a non-positive
// duration.
func (t *T) requestTimeout() time.Duration {
	if t.timeout != nil {
		if d := t.timeout(); d > 0 {
			return d
		}
	}
	return requestTimeoutDefault
}

// Execute validates, executes and bounds one upstream request.
func (t *T) Execute(ctx context.Context, request api.ExecuteRequest) (api.ExecuteResult, error) {
	spec := request.Spec
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return api.ExecuteResult{}, fmt.Errorf("%w: unsupported method %q", api.ErrInvalidRequest, spec.Method)
	}
	rawPath := strings.TrimSpace(spec.Path)
	if rawPath == "" || strings.Contains(rawPath, "://") || strings.Contains(rawPath, "..") {
		return api.ExecuteResult{}, fmt.Errorf("%w: path must be relative to the configured base URL", api.ErrInvalidRequest)
	}
	fullURL, err := joinURL(request.BaseURL, rawPath, spec.Query)
	if err != nil {
		return api.ExecuteResult{}, err
	}
	headers := map[string]string{}
	for key, value := range spec.Headers {
		if err := putHeader(headers, key, value); err != nil {
			return api.ExecuteResult{}, err
		}
	}
	for key, value := range request.ExtraHeaders {
		if err := putHeader(headers, key, value); err != nil {
			return api.ExecuteResult{}, err
		}
	}
	var body []byte
	if spec.Body != nil {
		switch typed := spec.Body.(type) {
		case []byte:
			body = append([]byte(nil), typed...)
		case string:
			body = []byte(typed)
		default:
			body, err = json.Marshal(typed)
			if err != nil {
				return api.ExecuteResult{}, fmt.Errorf("%w: encode body: %v", api.ErrInvalidRequest, err)
			}
		}
	}
	if spec.ContentType != "" && body != nil {
		if err := putHeader(headers, "Content-Type", spec.ContentType); err != nil {
			return api.ExecuteResult{}, err
		}
	}
	if len(spec.Files) > 0 {
		return api.ExecuteResult{}, fmt.Errorf("%w: multipart file requests are not executable through the neutral JSON transport", api.ErrInvalidRequest)
	}
	callContext, cancel := context.WithTimeout(ctx, t.requestTimeout())
	defer cancel()
	response, err := t.fetch.Do(callContext, api.FetchRequest{Method: method, URL: fullURL, Headers: headers, Body: body})
	if err != nil {
		return api.ExecuteResult{}, fmt.Errorf("provider/transport: fetch: %w", err)
	}
	if len(response.Body) > maxResponseBytes {
		return api.ExecuteResult{}, fmt.Errorf("%w: %d bytes", api.ErrResponseTooLarge, len(response.Body))
	}
	cleanHeaders := sanitizeHeaders(response.Headers)
	result := api.ExecuteResult{Status: response.Status, Headers: cleanHeaders, Body: append([]byte(nil), response.Body...)}
	if response.Status < 200 || response.Status >= 300 {
		snippet := append([]byte(nil), response.Body...)
		if len(snippet) > maxErrorBytes {
			snippet = snippet[:maxErrorBytes]
		}
		message := strings.ReplaceAll(redact.Text(string(snippet)), "\x00", "")
		safeURL := redact.URL(fullURL)
		return result, fmt.Errorf("%w: %s %s -> status %d: %s", api.ErrUpstreamStatus, method, safeURL, response.Status, message)
	}
	return result, nil
}

func joinURL(baseURL, path string, query map[string][]string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("%w: invalid base URL", api.ErrInvalidRequest)
	}
	relative, err := url.Parse(path)
	if err != nil || relative.IsAbs() || strings.HasPrefix(path, "//") {
		return "", fmt.Errorf("%w: invalid request path", api.ErrInvalidRequest)
	}
	base.Path = strings.TrimSuffix(base.Path, "/") + "/" + strings.TrimPrefix(relative.Path, "/")
	base.RawPath = ""
	base.RawQuery = ""
	base.Fragment = ""
	values := base.Query()
	for key, items := range query {
		for _, item := range items {
			values.Add(key, item)
		}
	}
	base.RawQuery = values.Encode()
	return base.String(), nil
}

func putHeader(headers map[string]string, key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "\r\n:") || strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("%w: invalid header", api.ErrInvalidRequest)
	}
	for existing := range headers {
		if strings.EqualFold(existing, key) {
			delete(headers, existing)
		}
	}
	headers[key] = value
	return nil
}

func sanitizeHeaders(input map[string]string) map[string]string {
	out := make(map[string]string, len(input))
	for key, value := range input {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "set-cookie", "set-cookie2", "cookie", "www-authenticate", "proxy-authenticate",
			"connection", "keep-alive", "proxy-connection", "te", "trailer", "transfer-encoding", "upgrade":
			continue
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			continue
		}
		out[key] = value
	}
	return out
}
