// Package agent is the non-canvas critique tool provider for the S4 Agent SDK.
// It exposes read-only report/context tools and controlled write tools over the
// same review service as HTTP. Paid tools are write tools with an S4 approval
// policy (always / by policy): the S4 ToolBatch decides execute, pending
// approval or denied before Invoke is reached, and the module authorizer still
// gates every call.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"bashart/backend/foundation/toolapi"
	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/report"
)

// Tool names. Three segments: domain.resource.verb.
const (
	ToolReportRead        toolapi.Name = "critique.report.read"
	ToolReportSuggestions toolapi.Name = "critique.report.suggestions"
	ToolReviewStatus      toolapi.Name = "critique.review.status"
	ToolReviewContext     toolapi.Name = "critique.review.context"
	ToolReviewStart       toolapi.Name = "critique.review.start"
	ToolReviewRereview    toolapi.Name = "critique.review.rereview"
	ToolReviewCancel      toolapi.Name = "critique.review.cancel"
	ToolReviewRetry       toolapi.Name = "critique.review.retry"
)

const toolVersion = 1

type service interface {
	GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error)
	CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error)
	ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error)
	GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error)
	ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error)
}

// Provider implements toolapi.Provider over the critique module.
type Provider struct {
	service service
	specs   []toolapi.Spec
}

// New validates the provider dependency and freezes its tool specs.
func New(service service) (*Provider, error) {
	if service == nil {
		return nil, fmt.Errorf("%w: critique agent service is required", api.ErrInvalid)
	}
	p := &Provider{service: service}
	p.specs = p.buildSpecs()
	return p, nil
}

func (p *Provider) buildSpecs() []toolapi.Spec {
	readZero := toolapi.CostHint{Unit: "none", PerCall: 0}
	paid := toolapi.CostHint{Unit: "task", PerCall: 0, Note: "charged by ordinary Task/Generation per step; critique never prices or settles"}
	return []toolapi.Spec{
		{Name: ToolReportRead, Version: toolVersion, InputSchema: schemaReportID(), OutputSchema: nil,
			Write: false, Approval: toolapi.ApprovalNone, Cost: readZero},
		{Name: ToolReportSuggestions, Version: toolVersion, InputSchema: schemaReportID(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: readZero},
		{Name: ToolReviewStatus, Version: toolVersion, InputSchema: schemaReviewID(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: readZero},
		{Name: ToolReviewContext, Version: toolVersion, InputSchema: schemaSource(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: readZero},
		{Name: ToolReviewStart, Version: toolVersion, InputSchema: schemaStart(),
			Write: true, Approval: toolapi.ApprovalAlways, Cost: paid},
		{Name: ToolReviewRereview, Version: toolVersion, InputSchema: schemaRereview(),
			Write: true, Approval: toolapi.ApprovalAlways, Cost: paid},
		{Name: ToolReviewCancel, Version: toolVersion, InputSchema: schemaReviewID(),
			Write: true, Approval: toolapi.ApprovalByPolicy, Cost: readZero},
		{Name: ToolReviewRetry, Version: toolVersion, InputSchema: schemaReviewID(),
			Write: true, Approval: toolapi.ApprovalByPolicy, Cost: paid},
	}
}

// Tools returns the frozen tool catalog of this provider.
func (p *Provider) Tools() []toolapi.Spec {
	out := make([]toolapi.Spec, len(p.specs))
	copy(out, p.specs)
	return out
}

// Invoke executes one tool call with the trusted caller minted by the agent
// runtime. Unknown tools, malformed args and every classified failure are
// returned as a toolapi.Error so the S4 executor can classify them.
func (p *Provider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	caller := api.Caller{UserID: call.Caller.UserID, TenantID: call.Caller.TenantID}
	if strings.TrimSpace(caller.UserID) == "" {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "authenticated caller is required"}
	}
	var (
		payload any
		err     error
	)
	switch call.Name {
	case ToolReportRead:
		var args reportIDArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.GetReport(ctx, caller, args.ReportID)
		}
	case ToolReportSuggestions:
		var args reportIDArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.suggestions(ctx, caller, args.ReportID)
		}
	case ToolReviewStatus:
		var args reviewIDArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.GetReview(ctx, caller, args.ReviewID)
		}
	case ToolReviewContext:
		var args sourceArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.context(ctx, caller, args)
		}
	case ToolReviewStart:
		var args startArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.StartReview(ctx, caller, api.StartReviewRequest{
				Source: api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: args.ScopeID},
					ObjectID: args.ObjectID, Version: args.Version, Kind: api.SourceKindImage},
				Intent:                api.ReviewIntent{Goal: args.Goal, Instructions: args.Instructions},
				RubricVersion:         args.RubricVersion,
				IdempotencyKey:        stableIdemKey(args.IdempotencyKey, call.IdemKey),
				MaxChargeMicrocredits: args.MaxChargeMicrocredits,
			})
		}
	case ToolReviewRereview:
		var args rereviewArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.Rereview(ctx, caller, args.ReportID, stableIdemKey(args.IdempotencyKey, call.IdemKey))
		}
	case ToolReviewCancel:
		var args reviewIDArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.CancelReview(ctx, caller, args.ReviewID)
		}
	case ToolReviewRetry:
		var args reviewIDArgs
		if err = decodeArgs(call.Args, &args); err == nil {
			payload, err = p.service.RetryReview(ctx, caller, args.ReviewID)
		}
	default:
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInvalid, Message: "unknown critique tool"}
	}
	if err != nil {
		return toolapi.Result{}, toolError(err)
	}
	body, merr := json.Marshal(payload)
	if merr != nil {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "result cannot be encoded"}
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "json", Text: string(body)}}}, nil
}

// stableIdemKey gives review starts a durable idempotency key even when the
// model omitted one: the Go executor's stable operation id (Call.IdemKey) is
// reused on retry, so a call whose outcome was unknown reconciles to the
// original review instead of starting a second one. An explicit model key is
// kept. Only the review-start tools are idempotent; state tools do not use it.
func stableIdemKey(fromArgs, fromCall string) string {
	if strings.TrimSpace(fromArgs) != "" {
		return fromArgs
	}
	return fromCall
}

// Reconcile resolves a call whose durable receipt intent exists but whose
// result was not recorded (business success before receipt completion). The
// review starts are backed by the durable idempotency key, so re-invoking them
// with the same stable Call.IdemKey returns the committed review without
// creating a second one. State tools (cancel/retry) have no stable-key
// idempotency and are never re-dispatched: Reconcile reports confirmed=false.
func (p *Provider) Reconcile(ctx context.Context, call toolapi.Call) (toolapi.Result, bool, error) {
	switch call.Name {
	case ToolReviewStart, ToolReviewRereview:
		if strings.TrimSpace(call.IdemKey) == "" {
			return toolapi.Result{}, false, nil
		}
		res, err := p.Invoke(ctx, call)
		if err != nil {
			return toolapi.Result{}, false, err
		}
		return res, true, nil
	default:
		return toolapi.Result{}, false, nil
	}
}

type reportIDArgs struct {
	ReportID string `json:"report_id"`
}

type reviewIDArgs struct {
	ReviewID string `json:"review_id"`
}

type sourceArgs struct {
	ScopeID  string `json:"scope_id"`
	ObjectID string `json:"object_id"`
}

type startArgs struct {
	ScopeID               string `json:"scope_id"`
	ObjectID              string `json:"object_id"`
	Version               string `json:"version,omitempty"`
	Goal                  string `json:"goal,omitempty"`
	Instructions          string `json:"instructions,omitempty"`
	RubricVersion         string `json:"rubric_version,omitempty"`
	IdempotencyKey        string `json:"idempotency_key,omitempty"`
	MaxChargeMicrocredits int64  `json:"max_charge_microcredits,omitempty"`
}

type rereviewArgs struct {
	ReportID       string `json:"report_id"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

func decodeArgs(raw json.RawMessage, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return fmt.Errorf("%w: tool args are required", api.ErrInvalid)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("%w: invalid tool args: %v", api.ErrInvalid, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: trailing content after tool args", api.ErrInvalid)
	}
	return nil
}

func (p *Provider) suggestions(ctx context.Context, caller api.Caller, reportID string) (any, error) {
	view, err := p.service.GetReport(ctx, caller, reportID)
	if err != nil {
		return nil, err
	}
	payload, err := report.Unmarshal(view.Payload)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"report_id": view.ID, "stale": view.Stale, "stale_reasons": view.StaleReasons,
		"summary": payload.Summary, "suggestions": payload.Suggestions,
		"priority_issues": payload.PriorityIssues,
	}, nil
}

func (p *Provider) context(ctx context.Context, caller api.Caller, args sourceArgs) (any, error) {
	source := api.SourceRef{
		Scope:    api.ScopeRef{Type: api.ScopeTypeAsset, ID: args.ScopeID},
		ObjectID: args.ObjectID, Kind: api.SourceKindImage,
	}
	reports, err := p.service.ListReports(ctx, caller, source)
	if err != nil {
		return nil, err
	}
	reviews, err := p.service.ListReviews(ctx, caller, source)
	if err != nil {
		return nil, err
	}
	return map[string]any{"reports": reports, "reviews": reviews}, nil
}

func toolError(err error) error {
	var existing *toolapi.Error
	if errors.As(err, &existing) {
		return existing
	}
	class := toolapi.ErrInternal
	message := "critique tool failed"
	switch {
	case errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrInvalidOutput) || errors.Is(err, api.ErrNotFound) ||
		errors.Is(err, api.ErrSourceMissing) || errors.Is(err, api.ErrRubricMissing) ||
		errors.Is(err, api.ErrConflict) || errors.Is(err, api.ErrStale):
		class, message = toolapi.ErrInvalid, err.Error()
	case errors.Is(err, api.ErrDenied):
		class, message = toolapi.ErrDenied, "critique access denied"
	case errors.Is(err, api.ErrUnavailable):
		class, message = toolapi.ErrUnavailable, "critique dependency unavailable"
	}
	return &toolapi.Error{Class: class, Message: message}
}

func schemaReportID() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"report_id":{"type":"string","minLength":1,"maxLength":256}},"required":["report_id"],"additionalProperties":false}`)
}

func schemaReviewID() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"review_id":{"type":"string","minLength":1,"maxLength":256}},"required":["review_id"],"additionalProperties":false}`)
}

func schemaSource() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","minLength":1,"maxLength":256},"object_id":{"type":"string","minLength":1,"maxLength":256}},"required":["scope_id","object_id"],"additionalProperties":false}`)
}

func schemaStart() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","minLength":1,"maxLength":256},"object_id":{"type":"string","minLength":1,"maxLength":256},"version":{"type":"string","maxLength":256},"goal":{"type":"string","maxLength":2000},"instructions":{"type":"string","maxLength":4000},"rubric_version":{"type":"string","maxLength":128},"idempotency_key":{"type":"string","maxLength":200},"max_charge_microcredits":{"type":"integer","minimum":0}},"required":["scope_id","object_id"],"additionalProperties":false}`)
}

func schemaRereview() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"report_id":{"type":"string","minLength":1,"maxLength":256},"idempotency_key":{"type":"string","maxLength":200}},"required":["report_id"],"additionalProperties":false}`)
}
