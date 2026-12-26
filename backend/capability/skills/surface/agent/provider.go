// Package agent is the skills-owned read-only provider for the Agent tool
// catalog. It freezes the skill.file.read contract: one readable text file of
// a pinned skill version, paged by Unicode rune and never written.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	identityapi "bashart/backend/capability/identity/api"
	skillsapi "bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/toolapi"
)

// ToolFileRead is the fully qualified skill.file.read tool name.
const ToolFileRead = "skill.file.read"

// Read limits for skill.file.read. Offset and limit are measured in Unicode
// runes so a page never cuts a multi-byte character in half.
const (
	DefaultReadLimit  = 12_000
	MaxReadLimit      = 12_000
	MaxReadPathLength = 1000
)

const (
	maxAvailableFilesHint = 48
	maxVersionPinLength   = 256
)

// isReadableTextExtension reports whether a lowercased extension belongs to the
// closed set of file extensions skill.file.read may read. It matches the
// readable-file projection of skill.Resolve so the paths announced to the model
// in the profile are exactly the readable ones.
func isReadableTextExtension(ext string) bool {
	switch ext {
	case ".adoc", ".astro", ".bash", ".bat", ".c", ".cc", ".cfg",
		".cjs", ".clj", ".cljs", ".cmd", ".conf", ".cpp", ".cs",
		".css", ".csv", ".cts", ".dart", ".diff", ".erl", ".ex",
		".exs", ".fish", ".gql", ".go", ".graphql", ".h", ".hpp",
		".hrl", ".hs", ".htm", ".html", ".ini", ".java", ".jl",
		".js", ".json", ".jsonl", ".jsx", ".kt", ".kts", ".less",
		".lua", ".markdown", ".md", ".mdx", ".mjs", ".mts", ".ndjson",
		".patch", ".php", ".pl", ".pm", ".properties", ".proto", ".ps1", ".py",
		".r", ".rb", ".rs", ".rst", ".sass", ".scala", ".scss",
		".sh", ".sql", ".svelte", ".svg", ".swift", ".toml", ".ts",
		".tsv", ".tsx", ".txt", ".vue", ".xml", ".yaml", ".yml",
		".zsh":
		return true
	}
	return false
}

// isSecretBasename reports whether a lowercased basename is excluded from the
// readable set even when its extension is textual: a skill package must not
// hand credential material to the model.
func isSecretBasename(base string) bool {
	switch base {
	case ".htpasswd", "credentials", "credentials.json", "id_dsa",
		"id_ecdsa", "id_ed25519", "id_rsa", "secrets",
		"secrets.json", "secrets.yaml", "secrets.yml":
		return true
	}
	return false
}

// Reader is the narrow read-only skills seam the provider depends on.
// ReadSkillVersionFiles authorizes visibility for principal on every call and
// returns the immutable file snapshot of the requested version.
type Reader interface {
	ReadSkillVersionFiles(ctx context.Context, principal identity.Principal, skillID, versionID string) (skillsapi.SaveSkillFilesResult, error)
}

// PrincipalDirectory resolves the live trusted principal of a caller user id.
// The provider never trusts role or capability claims from the model args.
type PrincipalDirectory interface {
	TaskPrincipal(ctx context.Context, userID string) (identity.Principal, error)
}

// Deps is the provider's complete dependency statement.
type Deps struct {
	Skills     Reader
	Principals PrincipalDirectory
}

// Provider implements toolapi.Provider for skill.file.read. It holds only the
// immutable read seams; every Invoke re-resolves the live principal and
// re-reads the pinned immutable version.
type Provider struct {
	skills     Reader
	principals PrincipalDirectory
}

// New validates and builds the read-only provider.
func New(deps Deps) (*Provider, error) {
	if deps.Skills == nil {
		return nil, errors.New("skills/agent: Skills reader is required")
	}
	if deps.Principals == nil {
		return nil, errors.New("skills/agent: Principals directory is required")
	}
	return &Provider{skills: deps.Skills, principals: deps.Principals}, nil
}

// FileReadArgs is the model-controlled input of skill.file.read. A frozen
// skill version is not a model input: the trusted call envelope carries it.
type FileReadArgs struct {
	SkillID string `json:"skill_id"`
	Path    string `json:"path"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// FileReadResult is the JSON payload returned inside the tool result content.
type FileReadResult struct {
	SkillID    string `json:"skill_id"`
	VersionID  string `json:"version_id"`
	Path       string `json:"path"`
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
	TotalRunes int    `json:"total_runes"`
	HasMore    bool   `json:"has_more"`
	Content    string `json:"content"`
}

// Tools returns the immutable read-only tool catalog of skills.
func (p *Provider) Tools() []toolapi.Spec {
	return []toolapi.Spec{
		{
			Name:     toolapi.Name(ToolFileRead),
			Version:  1,
			Surfaces: []string{"agent"},
			// Every scope that may use skill.file.read is declared explicitly.
			// platform is intentionally included; there is no implicit
			// cross-scope or platform -> global mapping.
			Scopes:       []string{"platform", "canvas", "drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["skill_id","path"],"properties":{"skill_id":{"type":"string","minLength":1},"path":{"type":"string","minLength":1,"maxLength":1000},"offset":{"type":"integer","minimum":0,"default":0},"limit":{"type":"integer","minimum":1,"maximum":12000,"default":12000}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["skill_id","version_id","path","offset","limit","total_runes","has_more","content"],"properties":{"skill_id":{"type":"string"},"version_id":{"type":"string"},"path":{"type":"string"},"offset":{"type":"integer"},"limit":{"type":"integer"},"total_runes":{"type":"integer"},"has_more":{"type":"boolean"},"content":{"type":"string"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
	}
}

// Invoke executes one read-only skill.file.read call against the pinned skill
// version carried by the trusted call envelope. Model arguments are strictly
// decoded; the caller principal is resolved live; the immutable file snapshot
// is re-read and verified against the requested skill and version before any
// content is paged by Unicode rune.
func (p *Provider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	if p == nil || p.skills == nil || p.principals == nil {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "skill.file.read is not configured"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if cerr := ctx.Err(); cerr != nil {
		return toolapi.Result{}, readUnavailableError(cerr)
	}
	if string(call.Name) != ToolFileRead {
		return toolapi.Result{}, invalidArgsError("unknown skills tool %q", call.Name)
	}
	callerUserID := strings.TrimSpace(call.Caller.UserID)
	if callerUserID == "" {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "caller is required"}
	}
	args, err := decodeFileReadArgs(call.Args)
	if err != nil {
		return toolapi.Result{}, err
	}
	pin, err := cleanVersionPin(call.VersionPin)
	if err != nil {
		return toolapi.Result{}, err
	}

	principal, perr := p.principals.TaskPrincipal(ctx, callerUserID)
	if perr != nil {
		return toolapi.Result{}, classifyPrincipalError(ctx, perr)
	}
	if strings.TrimSpace(principal.UserID) == "" || principal.UserID != callerUserID {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "caller is not active"}
	}
	if principal.Status != "" && principal.Status != "active" {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "caller is not active"}
	}

	snapshot, rerr := p.skills.ReadSkillVersionFiles(ctx, principal, args.SkillID, pin)
	if rerr != nil {
		return toolapi.Result{}, classifySkillReadError(ctx, rerr)
	}
	if cerr := ctx.Err(); cerr != nil {
		return toolapi.Result{}, readUnavailableError(cerr)
	}
	if snapshot.SkillID != args.SkillID || snapshot.VersionID != pin {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "skill version snapshot does not match the pinned version"}
	}

	available := readableFilePaths(snapshot.Files)
	if !isReadableTextPath(args.Path) {
		return toolapi.Result{}, invalidArgsError("path %q is not a readable text file; %s", args.Path, availableFilesHint(available))
	}
	var file *skillsapi.SkillPackageFile
	for i := range snapshot.Files {
		if snapshot.Files[i].Path == args.Path {
			file = &snapshot.Files[i]
			break
		}
	}
	if file == nil {
		return toolapi.Result{}, invalidArgsError("file %q was not found in the pinned skill version; %s", args.Path, availableFilesHint(available))
	}
	if !isReadableTextContent(file.Content) {
		return toolapi.Result{}, invalidArgsError("file %q is not readable text; %s", args.Path, availableFilesHint(available))
	}

	runes := []rune(file.Content)
	total := len(runes)
	page := ""
	end := args.Offset
	if args.Offset < total {
		end = total
		if args.Limit < total-args.Offset {
			end = args.Offset + args.Limit
		}
		page = string(runes[args.Offset:end])
	}
	hasMore := args.Offset < total && end < total
	body, merr := json.Marshal(FileReadResult{
		SkillID:    args.SkillID,
		VersionID:  pin,
		Path:       args.Path,
		Offset:     args.Offset,
		Limit:      args.Limit,
		TotalRunes: total,
		HasMore:    hasMore,
		Content:    page,
	})
	if merr != nil {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "skill file result could not be encoded"}
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "json", Text: string(body)}}}, nil
}

// fileReadArgPayload mirrors FileReadArgs with pointer offset/limit so an
// explicit zero limit is distinguishable from an omitted default.
type fileReadArgPayload struct {
	SkillID *string `json:"skill_id"`
	Path    *string `json:"path"`
	Offset  *int    `json:"offset"`
	Limit   *int    `json:"limit"`
}

// decodeFileReadArgs strictly decodes the model-controlled arguments: unknown
// fields, trailing content and wrong JSON types are rejected, and the limit is
// bounded to [1, MaxReadLimit] with the documented defaults.
func decodeFileReadArgs(raw json.RawMessage) (FileReadArgs, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return FileReadArgs{}, invalidArgsError("arguments are required")
	}
	var payload fileReadArgPayload
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return FileReadArgs{}, invalidArgsError("arguments are invalid: %v", err)
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return FileReadArgs{}, invalidArgsError("arguments are invalid: trailing content")
	}
	if payload.SkillID == nil || strings.TrimSpace(*payload.SkillID) == "" {
		return FileReadArgs{}, invalidArgsError("skill_id is required")
	}
	if payload.Path == nil || strings.TrimSpace(*payload.Path) == "" {
		return FileReadArgs{}, invalidArgsError("path is required")
	}
	skillID := strings.TrimSpace(*payload.SkillID)
	rawPath := *payload.Path
	if !utf8.ValidString(rawPath) {
		return FileReadArgs{}, invalidArgsError("path is not valid UTF-8")
	}
	if utf8.RuneCountInString(rawPath) > MaxReadPathLength {
		return FileReadArgs{}, invalidArgsError("path must be at most %d characters", MaxReadPathLength)
	}
	cleanedPath, cerr := cleanReadPath(rawPath)
	if cerr != nil {
		return FileReadArgs{}, invalidArgsError("%v", cerr)
	}
	offset := 0
	if payload.Offset != nil {
		offset = *payload.Offset
	}
	if offset < 0 {
		return FileReadArgs{}, invalidArgsError("offset must be greater than or equal to 0")
	}
	limit := DefaultReadLimit
	if payload.Limit != nil {
		limit = *payload.Limit
	}
	if limit < 1 || limit > MaxReadLimit {
		return FileReadArgs{}, invalidArgsError("limit must be between 1 and %d", MaxReadLimit)
	}
	return FileReadArgs{SkillID: skillID, Path: cleanedPath, Offset: offset, Limit: limit}, nil
}

// cleanReadPath enforces the frozen path shape: one relative POSIX path with
// no NUL/control bytes, no drive or colon, no empty/dot/dot-dot/.git segment
// and at most MaxReadPathLength runes. The returned path is already canonical.
func cleanReadPath(raw string) (string, error) {
	if raw == "" || strings.TrimSpace(raw) == "" {
		return "", errors.New("path is required")
	}
	if !utf8.ValidString(raw) {
		return "", errors.New("path is not valid UTF-8")
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("path contains a NUL byte")
	}
	if strings.HasPrefix(raw, "/") {
		return "", errors.New("path must be relative")
	}
	for _, r := range raw {
		switch {
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			return "", errors.New("path contains control characters")
		case r == '\\':
			return "", errors.New("path must use forward slashes")
		case r == ':':
			return "", errors.New("path must not contain a drive prefix or colon")
		}
	}
	segments := strings.Split(raw, "/")
	for _, segment := range segments {
		switch {
		case segment == "":
			return "", errors.New("path must not contain empty segments")
		case segment == "." || segment == "..":
			return "", errors.New("path must not contain '.' or '..' segments")
		case strings.EqualFold(segment, ".git"):
			return "", errors.New("path must not reference .git")
		}
	}
	cleaned := path.Clean(raw)
	if cleaned != raw || cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("path is not canonical")
	}
	return cleaned, nil
}

// isReadableTextPath reports whether one canonical package path is readable
// text: no dot-prefixed segment, no secret-like basename and an allowed text
// extension. It is shared by the read path and the available-files hint.
func isReadableTextPath(p string) bool {
	if p == "" || !utf8.ValidString(p) || strings.HasPrefix(p, "/") || strings.ContainsRune(p, '\\') {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == ':' {
			return false
		}
	}
	segments := strings.Split(p, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || strings.HasPrefix(segment, ".") {
			return false
		}
	}
	if isSecretBasename(strings.ToLower(segments[len(segments)-1])) {
		return false
	}
	return isReadableTextExtension(strings.ToLower(path.Ext(p)))
}

// isReadableTextContent rejects invalid UTF-8 and binary control characters:
// C0 controls except tab/LF/CR, DEL and the C1 range. Multi-byte runes stay
// valid because the check runs rune by rune.
func isReadableTextContent(content string) bool {
	if !utf8.ValidString(content) {
		return false
	}
	for _, r := range content {
		switch {
		case r < 0x20:
			if r != '\t' && r != '\n' && r != '\r' {
				return false
			}
		case r == 0x7f || (r >= 0x80 && r <= 0x9f):
			return false
		}
	}
	return true
}

// readableFilePaths projects the snapshot to sorted unique readable text paths
// for the model-facing hint.
func readableFilePaths(files []skillsapi.SkillPackageFile) []string {
	seen := make(map[string]struct{}, len(files))
	out := make([]string, 0, len(files))
	for _, file := range files {
		if !isReadableTextPath(file.Path) || !isReadableTextContent(file.Content) {
			continue
		}
		if _, dup := seen[file.Path]; dup {
			continue
		}
		seen[file.Path] = struct{}{}
		out = append(out, file.Path)
	}
	sort.Strings(out)
	return out
}

// availableFilesHint formats the readable paths a model may address next. It
// is only attached to errors raised after the caller is authorized to read the
// pinned skill snapshot.
func availableFilesHint(files []string) string {
	if len(files) == 0 {
		return "no readable files are available in this skill version"
	}
	if len(files) > maxAvailableFilesHint {
		shown := files[:maxAvailableFilesHint]
		return fmt.Sprintf("available readable files: %s (+%d more)", strings.Join(shown, ", "), len(files)-len(shown))
	}
	return "available readable files: " + strings.Join(files, ", ")
}

// cleanVersionPin requires the trusted envelope pin. An empty pin fails
// closed: model arguments can never supply or repair the pinned version.
func cleanVersionPin(raw string) (string, error) {
	pin := strings.TrimSpace(raw)
	if pin == "" {
		return "", invalidArgsError("skill version pin is required")
	}
	if len(pin) > maxVersionPinLength {
		return "", invalidArgsError("skill version pin is invalid")
	}
	for _, r := range pin {
		if r < 0x20 || r == 0x7f || r == ' ' {
			return "", invalidArgsError("skill version pin is invalid")
		}
	}
	return pin, nil
}

func invalidArgsError(format string, args ...any) error {
	return &toolapi.Error{Class: toolapi.ErrInvalid, Message: fmt.Sprintf(format, args...)}
}

func readUnavailableError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "skill file read timed out", Retryable: true}
	case errors.Is(err, context.Canceled):
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "skill file read was canceled"}
	default:
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "skill file read is unavailable", Retryable: true}
	}
}

func classifyPrincipalError(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return readUnavailableError(ctx.Err())
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return readUnavailableError(err)
	case errors.Is(err, identityapi.ErrUnavailable):
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "identity directory is unavailable", Retryable: true}
	case errors.Is(err, identityapi.ErrDenied), errors.Is(err, identityapi.ErrUnauthenticated):
		return &toolapi.Error{Class: toolapi.ErrDenied, Message: "caller is not active"}
	default:
		return &toolapi.Error{Class: toolapi.ErrInternal, Message: "caller could not be resolved"}
	}
}

func classifySkillReadError(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return readUnavailableError(ctx.Err())
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return readUnavailableError(err)
	case errors.Is(err, skillsapi.ErrNotFound),
		errors.Is(err, skillsapi.ErrForbidden),
		errors.Is(err, skillsapi.ErrUnauthenticated),
		errors.Is(err, skillsapi.ErrInvalidRequest):
		// A missing, invisible or unauthorized skill gets one uniform business
		// error with no file disclosure so existence is never revealed.
		return invalidArgsError("skill is not available at the pinned version; use a skill from the resolved skills list")
	case errors.Is(err, skillsapi.ErrStoreUnavailable):
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "skill files are temporarily unavailable", Retryable: true}
	default:
		return &toolapi.Error{Class: toolapi.ErrInternal, Message: "skill files could not be read"}
	}
}

var _ toolapi.Provider = (*Provider)(nil)
