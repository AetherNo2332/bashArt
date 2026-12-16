// Package toolbox is the platform-generic tool set owned by capability/tools:
// time, web search, file read, workspace list, HTTP get and memory get/put.
// Every Invoke first validates the call frame (trusted Caller/runner ref) and
// asks the injected guard to authorize subject, quota and scope. A tool whose
// real capability is not injected is not disclosed in Tools() and its Invoke
// fails with the same generic "unavailable" error as an unknown name.
package toolbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"bashart/backend/foundation/toolapi"
)

// ErrInvalid is the construction-time failure family (missing guard etc).
var ErrInvalid = errors.New("tools/toolbox: invalid dependencies")

// Unexported narrow ports, all using standard types only, so assembly can
// inject concrete adapters without this package importing them.
type guardPort interface {
	Authorize(ctx context.Context, call toolapi.Call) error
}
type searchPort interface {
	Search(ctx context.Context, query string, limit int) (string, error)
}
type filesPort interface {
	Read(ctx context.Context, path string) (string, error)
	List(ctx context.Context, path string) (string, error)
}
type httpPort interface {
	Fetch(ctx context.Context, url string) (status int, body string, err error)
}
type memoryPort interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Put(ctx context.Context, key, value string) error
}

// Deps is the complete dependency statement. Nil optional capabilities disable
// their tools (they are not disclosed); Guard is mandatory. HTTPHosts is the
// exact/subdomain allow list for platform.http.get; an empty list disables it.
type Deps struct {
	Guard     guardPort
	Now       func() time.Time
	Search    searchPort
	Files     filesPort
	HTTP      httpPort
	HTTPHosts []string
	Memory    memoryPort
}

// T is the immutable tool set.
type T struct {
	now     func() time.Time
	search  searchPort
	files   filesPort
	http    httpPort
	hosts   []string
	memory  memoryPort
	guard   guardPort
	specs   []toolapi.Spec
	enabled map[toolapi.Name]bool
}

const (
	toolTime      = "platform.time.now"
	toolSearch    = "platform.search.web"
	toolFileRead  = "platform.file.read"
	toolWorkspace = "platform.workspace.list"
	toolHTTPGet   = "platform.http.get"
	toolMemoryGet = "platform.memory.get"
	toolMemoryPut = "platform.memory.put"
)

func schema(s string) json.RawMessage { return json.RawMessage(s) }

// New validates the guard and freezes the enabled tool specs. Tools whose
// capability port is nil are simply absent from Tools().
func New(deps Deps) (*T, error) {
	if deps.Guard == nil {
		return nil, fmt.Errorf("%w: Guard is required", ErrInvalid)
	}
	t := &T{
		now: deps.Now, search: deps.Search, files: deps.Files, http: deps.HTTP,
		hosts: append([]string(nil), deps.HTTPHosts...), memory: deps.Memory,
		guard: deps.Guard, enabled: map[toolapi.Name]bool{},
	}
	add := func(name string, write bool, approval toolapi.Approval, in string) {
		t.specs = append(t.specs, toolapi.Spec{
			Name: toolapi.Name(name), Version: 1, InputSchema: schema(in),
			Write: write, Approval: approval,
		})
		t.enabled[toolapi.Name(name)] = true
	}
	if deps.Now != nil {
		add(toolTime, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"properties":{}}`)
	}
	if deps.Search != nil {
		add(toolSearch, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"required":["query"],"properties":{"query":{"type":"string","minLength":1,"maxLength":500},"limit":{"type":"integer","minimum":1,"maximum":10}}}`)
	}
	if deps.Files != nil {
		add(toolFileRead, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"required":["path"],"properties":{"path":{"type":"string","minLength":1}}}`)
		add(toolWorkspace, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"properties":{"path":{"type":"string"}}}`)
	}
	if deps.HTTP != nil && len(deps.HTTPHosts) > 0 {
		add(toolHTTPGet, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"required":["url"],"properties":{"url":{"type":"string","minLength":1,"maxLength":2048}}}`)
	}
	if deps.Memory != nil {
		add(toolMemoryGet, false, toolapi.ApprovalNone, `{"type":"object","additionalProperties":false,"required":["key"],"properties":{"key":{"type":"string","minLength":1,"maxLength":200}}}`)
		add(toolMemoryPut, true, toolapi.ApprovalAlways, `{"type":"object","additionalProperties":false,"required":["key","value"],"properties":{"key":{"type":"string","minLength":1,"maxLength":200},"value":{"type":"string","maxLength":20000}}}`)
	}
	sort.Slice(t.specs, func(i, j int) bool { return t.specs[i].Name < t.specs[j].Name })
	return t, nil
}

// Tools returns a deep copy of the enabled catalog; disabled classes never
// appear (no disclosure).
func (t *T) Tools() []toolapi.Spec {
	if t == nil {
		return nil
	}
	out := make([]toolapi.Spec, len(t.specs))
	for i, s := range t.specs {
		out[i] = s
		if s.InputSchema != nil {
			out[i].InputSchema = append(json.RawMessage(nil), s.InputSchema...)
		}
		if s.OutputSchema != nil {
			out[i].OutputSchema = append(json.RawMessage(nil), s.OutputSchema...)
		}
	}
	return out
}

func toolErr(class toolapi.ErrorClass, msg string) error {
	return &toolapi.Error{Class: class, Message: msg}
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("trailing content")
	}
	return nil
}

const (
	maxSearchQuery = 500
	maxKeyLen      = 200
	maxValueLen    = 20000
)

type timeArgs struct{}

type searchArgs struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type fileArgs struct {
	Path string `json:"path"`
}

type memoryGetArgs struct {
	Key string `json:"key"`
}

type memoryPutArgs struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type httpArgs struct {
	URL string `json:"url"`
}

func cleanRelativePath(p string) (string, error) {
	if strings.TrimSpace(p) == "" || strings.ContainsRune(p, '\x00') {
		return "", errors.New("path is required")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return "", errors.New("path must be relative to the workspace")
	}
	clean := path.Clean(p)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("path escapes the workspace")
	}
	return clean, nil
}

func (t *T) hostAllowed(host string) bool {
	h := strings.ToLower(host)
	for _, allowed := range t.hosts {
		a := strings.ToLower(strings.TrimSpace(allowed))
		if a == "" {
			continue
		}
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

func memoryKey(userID, scopeID, key string) string {
	return "owner:" + userID + "\x00scope:" + scopeID + "\x00" + key
}

// Invoke validates the call frame, authorizes via the trusted guard and routes
// to the owner implementation. Results carry a Cost record; billing posts it,
// this package never writes a ledger.
func (t *T) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	if t == nil {
		return toolapi.Result{}, toolErr(toolapi.ErrDenied, "tool unavailable")
	}
	if err := toolapi.ValidateCall(call); err != nil {
		return toolapi.Result{}, err
	}
	if err := t.guard.Authorize(ctx, call); err != nil {
		var te *toolapi.Error
		if errors.As(err, &te) {
			return toolapi.Result{}, te
		}
		return toolapi.Result{}, toolErr(toolapi.ErrDenied, "call denied")
	}
	if !t.enabled[call.Name] {
		return toolapi.Result{}, toolErr(toolapi.ErrDenied, "tool unavailable")
	}
	var (
		result toolapi.Result
		err    error
	)
	switch string(call.Name) {
	case toolTime:
		result, err = t.invokeTime(call)
	case toolSearch:
		result, err = t.invokeSearch(ctx, call)
	case toolFileRead:
		result, err = t.invokeFileRead(ctx, call)
	case toolWorkspace:
		result, err = t.invokeWorkspace(ctx, call)
	case toolHTTPGet:
		result, err = t.invokeHTTPGet(ctx, call)
	case toolMemoryGet:
		result, err = t.invokeMemoryGet(ctx, call)
	case toolMemoryPut:
		result, err = t.invokeMemoryPut(ctx, call)
	default:
		return toolapi.Result{}, toolErr(toolapi.ErrDenied, "tool unavailable")
	}
	if err != nil {
		return toolapi.Result{}, err
	}
	if len(result.Cost) == 0 {
		result.Cost = []toolapi.CostRecord{{Unit: "call", Amount: 1, Ledger: "platform.tools"}}
	}
	return result, nil
}

func jsonContent(v any) (toolapi.Result, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInternal, "encode tool result")
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "json", Text: string(body)}}}, nil
}

func (t *T) invokeTime(call toolapi.Call) (toolapi.Result, error) {
	var args timeArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	return jsonContent(map[string]string{"time": t.now().UTC().Format(time.RFC3339Nano)})
}

func (t *T) invokeSearch(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args searchArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	if strings.TrimSpace(args.Query) == "" || len(args.Query) > maxSearchQuery {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "query must be 1..500 characters")
	}
	limit := args.Limit
	if limit == 0 {
		limit = 5
	}
	if limit < 1 || limit > 10 {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "limit must be 1..10")
	}
	text, err := t.search.Search(ctx, args.Query, limit)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "search unavailable")
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: text}}}, nil
}

func (t *T) invokeFileRead(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args fileArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	clean, err := cleanRelativePath(args.Path)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, err.Error())
	}
	text, err := t.files.Read(ctx, clean)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "file read unavailable")
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: text}}}, nil
}

func (t *T) invokeWorkspace(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args fileArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	p := args.Path
	if strings.TrimSpace(p) == "" {
		p = "."
	}
	clean, err := cleanRelativePath(p)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, err.Error())
	}
	text, err := t.files.List(ctx, clean)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "workspace list unavailable")
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: text}}}, nil
}

func (t *T) invokeHTTPGet(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args httpArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	if len(args.URL) == 0 || len(args.URL) > 2048 {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "url is required")
	}
	u, err := url.Parse(args.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "url must be an http(s) URL without userinfo")
	}
	if !t.hostAllowed(u.Hostname()) {
		return toolapi.Result{}, toolErr(toolapi.ErrDenied, "host is not allowed")
	}
	status, body, err := t.http.Fetch(ctx, args.URL)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "http fetch unavailable")
	}
	if status >= 400 {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, fmt.Sprintf("upstream returned %d", status))
	}
	return jsonContent(map[string]any{"status": status, "body": body})
}

func memoryScoped(call toolapi.Call, key string) (string, error) {
	if strings.TrimSpace(call.Caller.UserID) == "" || strings.TrimSpace(call.Run.ScopeID) == "" {
		return "", errors.New("caller and scope are required")
	}
	if strings.TrimSpace(key) == "" || len(key) > maxKeyLen || strings.ContainsRune(key, '\x00') {
		return "", errors.New("key must be 1..200 characters without NUL")
	}
	return memoryKey(call.Caller.UserID, call.Run.ScopeID, key), nil
}

func (t *T) invokeMemoryGet(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args memoryGetArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	scoped, err := memoryScoped(call, args.Key)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, err.Error())
	}
	value, found, err := t.memory.Get(ctx, scoped)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "memory unavailable")
	}
	if !found {
		return jsonContent(map[string]any{"found": false, "value": ""})
	}
	return jsonContent(map[string]any{"found": true, "value": value})
}

func (t *T) invokeMemoryPut(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	var args memoryPutArgs
	if err := decodeArgs(call.Args, &args); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "invalid arguments")
	}
	if len(args.Value) > maxValueLen {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, "value too large")
	}
	scoped, err := memoryScoped(call, args.Key)
	if err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrInvalid, err.Error())
	}
	if err := t.memory.Put(ctx, scoped, args.Value); err != nil {
		return toolapi.Result{}, toolErr(toolapi.ErrUnavailable, "memory unavailable")
	}
	return jsonContent(map[string]any{"stored": true})
}
