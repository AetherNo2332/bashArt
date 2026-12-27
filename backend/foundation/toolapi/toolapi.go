// Package toolapi is the cross-language tool contract (PR12 §6.4.3): pure
// types plus a strict wire codec shared by the Go backend and the Node worker.
// It carries no business semantics and imports no capability or domain package.
package toolapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Name is the fully-qualified tool name: `<domain>.<resource>.<verb>`.
type Name string

// Approval declares the approval shape; the decision lives in the owner package.
type Approval uint8

const (
	ApprovalNone Approval = iota
	ApprovalAlways
	ApprovalByPolicy
)

func (a Approval) String() string {
	switch a {
	case ApprovalAlways:
		return "always"
	case ApprovalByPolicy:
		return "by_policy"
	}
	return "none"
}

// CostHint is a display hint only; it never participates in billing decisions.
type CostHint struct {
	Unit    string `json:"unit"`
	PerCall int64  `json:"per_call"`
	Note    string `json:"note,omitempty"`
}

// Spec is one tool declaration in the assembly catalog.
type Spec struct {
	Description  string          `json:"description,omitempty"`
	Name         Name            `json:"name"`
	Version      int             `json:"version"`
	Surfaces     []string        `json:"surfaces,omitempty"`
	Scopes       []string        `json:"scopes,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema,omitempty"`
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	Write        bool            `json:"write"`
	Approval     Approval        `json:"approval"`
	Cost         CostHint        `json:"cost"`
}

// RunRef identifies the run and lease a call belongs to.
type RunRef struct {
	RunID     string `json:"run_id"`
	LeaseID   string `json:"lease_id"`
	Surface   string `json:"surface"`
	ScopeType string `json:"scope_type,omitempty"`
	ScopeID   string `json:"scope_id"`
}

// PrincipalView is minted by auth and only forwarded by the agent: it is never
// inferred from a password, request body or run metadata.
type PrincipalView struct {
	UserID   string   `json:"user_id"`
	TenantID string   `json:"tenant_id,omitempty"`
	Roles    []string `json:"roles,omitempty"`
}

// ApprovalPreview is a side-effect-free, provider-owned description of a write.
// The platform signs a digest over both the original arguments and this quote.
type ApprovalPreview struct {
	Summary               string `json:"summary"`
	MaxChargeMicrocredits int64  `json:"max_charge_microcredits"`
}

// ApprovalPreviewer is implemented by providers that must price a write before approval.
type ApprovalPreviewer interface {
	PreviewApproval(context.Context, Call) (ApprovalPreview, error)
}

// Call is one tool invocation. IdemKey is required for write tools.
type Call struct {
	// Supplied by the platform only after checking the approval against a fresh quote.
	MaxChargeMicrocredits int64           `json:"-"`
	Name                  Name            `json:"name"`
	Run                   RunRef          `json:"run"`
	Caller                PrincipalView   `json:"caller"`
	Args                  json.RawMessage `json:"args,omitempty"`
	IdemKey               string          `json:"idem_key,omitempty"`
	// VersionPin is an optional immutable-version identifier supplied by the
	// trusted caller envelope (never by model arguments). Providers that read
	// pinned content require it and must fail closed when it is empty.
	VersionPin string `json:"version_pin,omitempty"`
}

// Content is one result fragment: text, json or a media reference.
type Content struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Ref  string `json:"ref,omitempty"`
}

// CostRecord reports what a call consumed; posting the ledger happens in billing.
type CostRecord struct {
	Unit   string `json:"unit"`
	Amount int64  `json:"amount"`
	Ledger string `json:"ledger"`
}

// Result is a successful tool result.
type Result struct {
	Content []Content    `json:"content,omitempty"`
	Cost    []CostRecord `json:"cost,omitempty"`
}

// ErrorClass is the tool-level error taxonomy.
type ErrorClass uint8

const (
	ErrInvalid ErrorClass = iota
	ErrDenied
	ErrUnavailable
	ErrRateLimited
	ErrInternal
)

func (c ErrorClass) String() string {
	switch c {
	case ErrDenied:
		return "denied"
	case ErrUnavailable:
		return "unavailable"
	case ErrRateLimited:
		return "rate_limited"
	case ErrInternal:
		return "internal"
	}
	return "invalid"
}

// Error is the serialised tool failure.
type Error struct {
	Class     ErrorClass `json:"class"`
	Message   string     `json:"message"`
	Retryable bool       `json:"retryable,omitempty"`
}

func (e *Error) Error() string { return e.Class.String() + ": " + e.Message }

// Provider is implemented by the package that owns the tool.
type Provider interface {
	Tools() []Spec
	Invoke(ctx context.Context, call Call) (Result, error)
}

// Request is the legacy typed tool-call envelope retained for the foundation
// codec contract tests only; no runtime route mounts it after R02b.
type Request struct {
	Tool Call `json:"tool"`
}

// Response is the legacy typed tool-result envelope retained for the
// foundation codec contract tests only; no runtime route mounts it.
type Response struct {
	Result *Result `json:"result,omitempty"`
	Error  *Error  `json:"error,omitempty"`
}

// Wire limits keep a malformed or hostile worker frame bounded.
const (
	MaxWireBytes = 4 << 20
	maxArgsBytes = 1 << 20
)

// ErrWire is the codec error family.
var ErrWire = errors.New("toolapi: invalid wire frame")

// EncodeRequest validates and encodes a call frame.
func EncodeRequest(w io.Writer, req Request) error {
	if err := ValidateCall(req.Tool); err != nil {
		return err
	}
	return writeJSON(w, req)
}

// DecodeRequest reads one bounded, strict call frame.
func DecodeRequest(r io.Reader) (Request, error) {
	var req Request
	if err := readJSON(r, &req); err != nil {
		return Request{}, err
	}
	if err := ValidateCall(req.Tool); err != nil {
		return Request{}, err
	}
	return req, nil
}

// EncodeResponse validates and encodes a result frame.
func EncodeResponse(w io.Writer, resp Response) error {
	if (resp.Result == nil) == (resp.Error == nil) {
		return fmt.Errorf("%w: exactly one of result/error must be set", ErrWire)
	}
	return writeJSON(w, resp)
}

// DecodeResponse reads one bounded strict result frame.
func DecodeResponse(r io.Reader) (Response, error) {
	var resp Response
	if err := readJSON(r, &resp); err != nil {
		return Response{}, err
	}
	if (resp.Result == nil) == (resp.Error == nil) {
		return Response{}, fmt.Errorf("%w: exactly one of result/error must be set", ErrWire)
	}
	return resp, nil
}

// ValidateCall enforces the frame invariants shared by Go and TS.
func ValidateCall(call Call) error {
	if call.Name == "" {
		return fmt.Errorf("%w: name is required", ErrWire)
	}
	if len(call.Name) > 128 {
		return fmt.Errorf("%w: name too long", ErrWire)
	}
	if call.Run.RunID == "" || call.Run.LeaseID == "" {
		return fmt.Errorf("%w: run_id and lease_id are required", ErrWire)
	}
	if call.Caller.UserID == "" {
		return fmt.Errorf("%w: caller.user_id is required", ErrWire)
	}
	if len(call.Args) > maxArgsBytes {
		return fmt.Errorf("%w: args too large", ErrWire)
	}
	if len(call.Args) > 0 && !json.Valid(call.Args) {
		return fmt.Errorf("%w: args is not json", ErrWire)
	}
	return nil
}

func writeJSON(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("%w: marshal: %v", ErrWire, err)
	}
	if len(body) > MaxWireBytes {
		return fmt.Errorf("%w: frame larger than %d bytes", ErrWire, MaxWireBytes)
	}
	_, err = w.Write(body)
	return err
}

func readJSON(r io.Reader, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r, MaxWireBytes+1))
	if err != nil {
		return fmt.Errorf("%w: read: %v", ErrWire, err)
	}
	if len(body) > MaxWireBytes {
		return fmt.Errorf("%w: frame larger than %d bytes", ErrWire, MaxWireBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: decode: %v", ErrWire, err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing content", ErrWire)
	}
	return nil
}
