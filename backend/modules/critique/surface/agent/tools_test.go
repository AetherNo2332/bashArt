package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"bashart/backend/foundation/toolapi"
	"bashart/backend/modules/critique/api"
)

const samplePayload = `{"schema_version":"critique-report/v1","rubric_version":"critique-rubric/v1","intent":{},"scene":{"scene":"portrait","confidence":0.9,"reason":"ok"},"reviews":[{"dimension":"composition","verdict":"pass","strengths":[{"dimension":"composition","title":"good","reason":"clear layers"}]}],"strengths":[],"priority_issues":[],"suggestions":[{"issue_id":"i1","next_step":"adjust","recheck":"check again"}],"summary":{"verdict":"strong","overall":"ok","critical_count":0,"major_count":0,"minor_count":0}}`

type stubService struct {
	report     api.ReportView
	reports    []api.ReportView
	review     api.ReviewView
	reviews    []api.ReviewJob
	err        error
	lastCaller api.Caller
	lastStart  api.StartReviewRequest
	lastJobID  string
	lastReport string
	lastKey    string
	lastSource api.SourceRef
	calls      []string
}

func (s *stubService) note(name string) { s.calls = append(s.calls, name) }

func (s *stubService) GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("GetReview")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return s.review, nil
}

func (s *stubService) StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error) {
	s.note("StartReview")
	s.lastCaller, s.lastStart = caller, req
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return s.review, nil
}

func (s *stubService) CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("CancelReview")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return s.review, nil
}

func (s *stubService) RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error) {
	s.note("RetryReview")
	s.lastCaller, s.lastJobID = caller, jobID
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return s.review, nil
}

func (s *stubService) Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error) {
	s.note("Rereview")
	s.lastCaller, s.lastReport, s.lastKey = caller, reportID, idempotencyKey
	if s.err != nil {
		return api.ReviewView{}, s.err
	}
	return s.review, nil
}

func (s *stubService) ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error) {
	s.note("ListReviews")
	s.lastCaller, s.lastSource = caller, source
	if s.err != nil {
		return nil, s.err
	}
	return s.reviews, nil
}

func (s *stubService) GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error) {
	s.note("GetReport")
	s.lastCaller, s.lastReport = caller, reportID
	if s.err != nil {
		return api.ReportView{}, s.err
	}
	return s.report, nil
}

func (s *stubService) ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error) {
	s.note("ListReports")
	s.lastCaller, s.lastSource = caller, source
	if s.err != nil {
		return nil, s.err
	}
	return s.reports, nil
}

func call(name toolapi.Name, user, args string) toolapi.Call {
	return toolapi.Call{Name: name, Caller: toolapi.PrincipalView{UserID: user}, Args: json.RawMessage(args)}
}

func TestProviderSpecsDeclareS4ApprovalPolicy(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("nil service accepted")
	}
	svc := &stubService{}
	p, err := New(svc)
	if err != nil {
		t.Fatal(err)
	}
	specs := p.Tools()
	if len(specs) != 8 {
		t.Fatalf("specs = %d", len(specs))
	}
	byName := map[toolapi.Name]toolapi.Spec{}
	for _, spec := range specs {
		if _, dup := byName[spec.Name]; dup {
			t.Fatalf("duplicate tool %q", spec.Name)
		}
		byName[spec.Name] = spec
		if spec.Version != 1 || !json.Valid(spec.InputSchema) || !strings.HasPrefix(string(spec.Name), "critique.") {
			t.Fatalf("bad spec %+v", spec)
		}
		if strings.Count(string(spec.Name), ".") != 2 {
			t.Fatalf("tool name %q must be domain.resource.verb", spec.Name)
		}
		if spec.Cost.PerCall != 0 {
			t.Fatalf("critique never prices a call: %+v", spec.Cost)
		}
	}
	for _, name := range []toolapi.Name{ToolReportRead, ToolReportSuggestions, ToolReviewStatus, ToolReviewContext} {
		spec := byName[name]
		if spec.Write || spec.Approval != toolapi.ApprovalNone {
			t.Fatalf("read tool %q must be read-only without approval: %+v", name, spec)
		}
	}
	for _, name := range []toolapi.Name{ToolReviewStart, ToolReviewRereview} {
		spec := byName[name]
		if !spec.Write || spec.Approval != toolapi.ApprovalAlways {
			t.Fatalf("paid tool %q must be write with always approval: %+v", name, spec)
		}
		if !strings.Contains(spec.Cost.Note, "Task/Generation") {
			t.Fatalf("paid tool %q cost note = %q", name, spec.Cost.Note)
		}
	}
	for _, name := range []toolapi.Name{ToolReviewCancel, ToolReviewRetry} {
		spec := byName[name]
		if !spec.Write || spec.Approval != toolapi.ApprovalByPolicy {
			t.Fatalf("state tool %q must be write with by-policy approval: %+v", name, spec)
		}
	}
}

func TestProviderInvokeReadTools(t *testing.T) {
	svc := &stubService{
		report:  api.ReportView{CritiqueReport: api.CritiqueReport{ID: "rep-1", Payload: json.RawMessage(samplePayload)}, Stale: true},
		reports: []api.ReportView{{CritiqueReport: api.CritiqueReport{ID: "rep-1"}}},
		review:  api.ReviewView{Review: api.ReviewJob{ID: "job-1", Status: api.ReviewRunning}},
		reviews: []api.ReviewJob{{ID: "job-1"}},
	}
	p, _ := New(svc)
	res, err := p.Invoke(context.Background(), call(ToolReportRead, "u1", `{"report_id":"rep-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if svc.lastCaller.UserID != "u1" || svc.lastReport != "rep-1" || len(res.Content) != 1 ||
		res.Content[0].Kind != "json" || !strings.Contains(res.Content[0].Text, `"rep-1"`) {
		t.Fatalf("report read result = %+v caller=%+v report=%q", res, svc.lastCaller, svc.lastReport)
	}
	res, err = p.Invoke(context.Background(), call(ToolReportSuggestions, "u1", `{"report_id":"rep-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content[0].Text, `"suggestions"`) || !strings.Contains(res.Content[0].Text, `"adjust"`) ||
		!strings.Contains(res.Content[0].Text, `"stale":true`) {
		t.Fatalf("suggestions result = %s", res.Content[0].Text)
	}
	res, err = p.Invoke(context.Background(), call(ToolReviewStatus, "u1", `{"review_id":"job-1"}`))
	if err != nil || !strings.Contains(res.Content[0].Text, `"job-1"`) || svc.lastJobID != "job-1" {
		t.Fatalf("status result = %+v err=%v", res, err)
	}
	if svc.calls[len(svc.calls)-1] != "GetReview" {
		t.Fatal("review.status must be a pure read (GetReview, not a sync)")
	}
	res, err = p.Invoke(context.Background(), call(ToolReviewContext, "u1", `{"scope_id":"asset-1","object_id":"asset-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content[0].Text, `"reports"`) || !strings.Contains(res.Content[0].Text, `"reviews"`) ||
		svc.lastSource.Scope.Type != api.ScopeTypeAsset || svc.lastSource.Kind != api.SourceKindImage ||
		svc.lastSource.ObjectID != "asset-1" {
		t.Fatalf("context result = %s source=%+v", res.Content[0].Text, svc.lastSource)
	}
}

func TestProviderInvokeWriteTools(t *testing.T) {
	svc := &stubService{review: api.ReviewView{Review: api.ReviewJob{ID: "job-1"}}}
	p, _ := New(svc)
	args := `{"scope_id":"asset-1","object_id":"asset-1","version":"3","goal":"更突出主体","instructions":"保持写实",` +
		`"idempotency_key":"k1","max_charge_microcredits":500,"rubric_version":""}`
	if _, err := p.Invoke(context.Background(), call(ToolReviewStart, "u1", args)); err != nil {
		t.Fatal(err)
	}
	got := svc.lastStart
	if got.Source.Scope.Type != api.ScopeTypeAsset || got.Source.Scope.ID != "asset-1" ||
		got.Source.ObjectID != "asset-1" || got.Source.Version != "3" || got.Source.Kind != api.SourceKindImage ||
		got.Intent.Goal != "更突出主体" || got.Intent.Instructions != "保持写实" ||
		got.IdempotencyKey != "k1" || got.MaxChargeMicrocredits != 500 {
		t.Fatalf("start args not mapped: %+v", got)
	}
	if _, err := p.Invoke(context.Background(), call(ToolReviewRereview, "u1", `{"report_id":"rep-1","idempotency_key":"k2"}`)); err != nil {
		t.Fatal(err)
	}
	if svc.lastReport != "rep-1" || svc.lastKey != "k2" {
		t.Fatalf("rereview args = %q %q", svc.lastReport, svc.lastKey)
	}
	if _, err := p.Invoke(context.Background(), call(ToolReviewCancel, "u1", `{"review_id":"job-1"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Invoke(context.Background(), call(ToolReviewRetry, "u1", `{"review_id":"job-1"}`)); err != nil {
		t.Fatal(err)
	}
	last := svc.calls[len(svc.calls)-2:]
	if last[0] != "CancelReview" || last[1] != "RetryReview" {
		t.Fatalf("write calls = %v", svc.calls)
	}
}

func TestProviderClassifiesErrorsAndRejectsBadArgs(t *testing.T) {
	p, _ := New(&stubService{})
	cases := []struct {
		name  string
		user  string
		args  string
		class toolapi.ErrorClass
	}{
		{"missing caller", "", `{"report_id":"r"}`, toolapi.ErrDenied},
		{"unknown field", "u1", `{"report_id":"r","extra":1}`, toolapi.ErrInvalid},
		{"missing args", "u1", ``, toolapi.ErrInvalid},
		{"bad json", "u1", `{`, toolapi.ErrInvalid},
	}
	for _, tc := range cases {
		_, err := p.Invoke(context.Background(), call(ToolReportRead, tc.user, tc.args))
		var te *toolapi.Error
		if !errors.As(err, &te) || te.Class != tc.class {
			t.Fatalf("%s: err = %v, want tool class %v", tc.name, err, tc.class)
		}
	}
	if _, err := p.Invoke(context.Background(), call("critique.unknown.tool", "u1", `{}`)); err == nil {
		t.Fatal("unknown tool accepted")
	}
	classCases := []struct {
		err   error
		class toolapi.ErrorClass
	}{
		{fmt.Errorf("%w: denied", api.ErrDenied), toolapi.ErrDenied},
		{fmt.Errorf("%w: task down", api.ErrUnavailable), toolapi.ErrUnavailable},
		{fmt.Errorf("%w: missing", api.ErrNotFound), toolapi.ErrInvalid},
	}
	for _, tc := range classCases {
		sp := &stubService{err: tc.err}
		provider, _ := New(sp)
		_, err := provider.Invoke(context.Background(), call(ToolReportRead, "u1", `{"report_id":"r"}`))
		var te *toolapi.Error
		if !errors.As(err, &te) || te.Class != tc.class {
			t.Fatalf("%v: err = %v, want class %v", tc.err, err, tc.class)
		}
	}
}
