package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/modules/critique/api"
)

func TestContextProviderReadOnlyFragments(t *testing.T) {
	source := api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1",
		Version: "4", Kind: api.SourceKindImage}
	reports := []api.ReportView{{
		CritiqueReport: api.CritiqueReport{ID: "rep-2", Version: 2, Status: api.ReportCurrent, Source: source,
			InputFingerprint: "sha256:fp4", RubricVersion: api.DefaultRubricVersion, Payload: json.RawMessage(samplePayload)},
		Stale: true, StaleReasons: []string{"source_version_changed"},
	}}
	reviews := []api.ReviewJob{{ID: "job-2", Status: api.ReviewSucceeded, Revision: 3, ReportID: "rep-2",
		Source: source, RubricVersion: api.DefaultRubricVersion}}
	svc := &stubService{reports: reports, reviews: reviews}
	p, err := NewContextProvider(svc)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != ContextProviderName || p.Requirement() != agentcontextapi.Optional {
		t.Fatalf("provider identity = %q/%v", p.Name(), p.Requirement())
	}
	turn := agentcontextapi.Turn{RunID: "run-1", SessionID: "sess-1", OwnerUserID: "u1",
		Scope: agentcontextapi.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}}
	frags, err := p.Fetch(context.Background(), turn)
	if err != nil {
		t.Fatal(err)
	}
	if len(frags) != 2 {
		t.Fatalf("fragments = %d", len(frags))
	}
	if frags[0].Provider != ContextProviderName || !strings.Contains(frags[0].Key, "rep-2") ||
		!strings.Contains(frags[0].Text, "版本 v2") || !strings.Contains(frags[0].Text, "已过期") ||
		!strings.Contains(frags[0].Text, "场景：portrait") || !strings.Contains(frags[0].Text, "结论：strong") {
		t.Fatalf("report fragment = %+v", frags[0])
	}
	if frags[0].Tokens <= 0 || frags[0].Tokens != len([]rune(frags[0].Text)) {
		t.Fatalf("report fragment tokens = %d", frags[0].Tokens)
	}
	if !strings.Contains(frags[1].Key, "job-2") || !strings.Contains(frags[1].Key, "succeeded") ||
		!strings.Contains(frags[1].Text, "批改任务 job-2") {
		t.Fatalf("review fragment = %+v", frags[1])
	}
	// Only the two read-only list calls happened; no review/start/retry or
	// approval-bearing write method was reached.
	if strings.Join(svc.calls, ",") != "ListReports,ListReviews" {
		t.Fatalf("context provider calls = %v", svc.calls)
	}
	if svc.lastCaller.UserID != "u1" || svc.lastSource.ObjectID != "asset-1" ||
		svc.lastSource.Kind != api.SourceKindImage {
		t.Fatalf("context source/caller = %+v / %+v", svc.lastSource, svc.lastCaller)
	}
}

func TestContextProviderScopeSelectionAndErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := NewContextProvider(nil); err == nil {
		t.Fatal("nil service accepted")
	}
	svc := &stubService{}
	p, _ := NewContextProvider(svc)
	// A non-asset scope with no asset selection yields no fragments and no IO.
	frags, err := p.Fetch(ctx, agentcontextapi.Turn{OwnerUserID: "u1",
		Scope: agentcontextapi.ScopeRef{Type: "run", ID: "run-1"}})
	if err != nil || len(frags) != 0 || len(svc.calls) != 0 {
		t.Fatalf("unrelated scope: frags=%d calls=%v err=%v", len(frags), svc.calls, err)
	}
	// A selection locates the asset but only the service authorization decides.
	_, err = p.Fetch(ctx, agentcontextapi.Turn{OwnerUserID: "u1",
		Scope:      agentcontextapi.ScopeRef{Type: "run", ID: "run-1"},
		Selections: []agentcontextapi.Selection{{ID: "asset-1", Kind: "asset_image"}}})
	if err != nil || svc.lastSource.Scope.Type != api.ScopeTypeAsset || svc.lastSource.ObjectID != "asset-1" {
		t.Fatalf("selection source = %+v err=%v", svc.lastSource, err)
	}
	// No trusted owner: fail closed before any service call.
	before := len(svc.calls)
	if _, err := p.Fetch(ctx, agentcontextapi.Turn{Scope: agentcontextapi.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing owner = %v, want ErrInvalid", err)
	}
	if len(svc.calls) != before {
		t.Fatal("missing owner reached the service")
	}
	// Authorization failure from the service fails closed.
	denied := &stubService{err: api.ErrDenied}
	p2, _ := NewContextProvider(denied)
	if _, err := p2.Fetch(ctx, agentcontextapi.Turn{OwnerUserID: "u1",
		Scope: agentcontextapi.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied context = %v, want ErrDenied", err)
	}
}
