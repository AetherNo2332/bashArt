package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/foundation/toolapi"
	"bashart/backend/modules/drama/api"
)

type fakeReader struct {
	works    []api.Work
	episodes []api.Episode
	view     api.EpisodeContext
	err      error
	calls    int
}

func (f *fakeReader) ListWorks(_ context.Context, _ api.Caller) ([]api.Work, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.works, nil
}

func (f *fakeReader) ListEpisodes(_ context.Context, _ api.Caller, workID string) ([]api.Episode, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.episodes, nil
}

func (f *fakeReader) EpisodeContext(_ context.Context, _ api.Caller, workID, episodeID string) (api.EpisodeContext, error) {
	f.calls++
	if f.err != nil {
		return api.EpisodeContext{}, f.err
	}
	return f.view, nil
}

func TestProviderToolsAreReadOnly(t *testing.T) {
	p, err := New(Deps{Reader: &fakeReader{}})
	if err != nil {
		t.Fatal(err)
	}
	specs := p.Tools()
	if len(specs) != 4 {
		t.Fatalf("expected 4 read tools, got %d", len(specs))
	}
	for _, s := range specs {
		if s.Write {
			t.Fatalf("tool %s must be read-only", s.Name)
		}
		if s.Approval != toolapi.ApprovalNone {
			t.Fatalf("read tool %s needs no approval", s.Name)
		}
		if s.Version < 1 || len(s.InputSchema) == 0 {
			t.Fatalf("tool %s has an incomplete spec", s.Name)
		}
	}
}

func TestProviderToolsDeclareWorkAndEpisodeScopesExplicitly(t *testing.T) {
	p, err := New(Deps{Reader: &fakeReader{}})
	if err != nil {
		t.Fatal(err)
	}
	// Both runtime scopes are declared explicitly on every Drama tool: a
	// work-scoped ("drama") and an episode-scoped ("drama_episode") session
	// expose the same read-only catalog, without implicit scope inheritance.
	wantScopes := []string{"drama", "drama_episode"}
	wantNames := []string{ToolWorkList, ToolEpisodeList, ToolEpisodeRead, ToolShotList}
	specs := p.Tools()
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, string(s.Name))
		if !reflect.DeepEqual(s.Scopes, wantScopes) {
			t.Fatalf("tool %s scopes = %v, want explicit %v", s.Name, s.Scopes, wantScopes)
		}
	}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("tool names = %v, want %v", names, wantNames)
	}
}

func TestProviderInvokeChecksCallerAndArguments(t *testing.T) {
	reader := &fakeReader{episodes: []api.Episode{{ID: "e1", WorkID: "w1", Index: 1, Title: "第1集"}}}
	p, _ := New(Deps{Reader: reader})
	call := toolapi.Call{Name: toolapi.Name(ToolEpisodeList), Args: json.RawMessage(`{"work_id":"w1"}`),
		Caller: toolapi.PrincipalView{UserID: "u1"}}
	res, err := p.Invoke(context.Background(), call)
	if err != nil {
		t.Fatalf("authorized list failed: %v", err)
	}
	if len(res.Content) != 1 || res.Content[0].Kind != "json" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if reader.calls != 1 {
		t.Fatal("reader must be called on every invocation")
	}

	// Unknown arg is rejected before touching the reader.
	bad := call
	bad.Args = json.RawMessage(`{"work_id":"w1","write_script":true}`)
	before := reader.calls
	_, err = p.Invoke(context.Background(), bad)
	var te *toolapi.Error
	if !errors.As(err, &te) || te.Class != toolapi.ErrInvalid {
		t.Fatalf("unknown args field must be invalid, got %v", err)
	}
	if reader.calls != before {
		t.Fatal("invalid args must not reach the reader")
	}

	// No caller -> denied.
	noCaller := call
	noCaller.Caller = toolapi.PrincipalView{}
	_, err = p.Invoke(context.Background(), noCaller)
	if !errors.As(err, &te) || te.Class != toolapi.ErrDenied {
		t.Fatalf("missing caller must be denied, got %v", err)
	}
}

func TestProviderInvokeReauthorizesAndClassifies(t *testing.T) {
	reader := &fakeReader{err: api.ErrDenied}
	p, _ := New(Deps{Reader: reader})
	_, err := p.Invoke(context.Background(), toolapi.Call{
		Name: toolapi.Name(ToolEpisodeRead), Args: json.RawMessage(`{"work_id":"w1","episode_id":"e1"}`),
		Caller: toolapi.PrincipalView{UserID: "u1"},
	})
	var te *toolapi.Error
	if !errors.As(err, &te) || te.Class != toolapi.ErrDenied {
		t.Fatalf("denied work must surface as tool denied, got %v", err)
	}
	// A resumed session re-reads the same authorization: a second call hits the
	// reader again and fails closed again when access changed.
	_, err = p.Invoke(context.Background(), toolapi.Call{
		Name: toolapi.Name(ToolShotList), Args: json.RawMessage(`{"work_id":"w1","episode_id":"e1"}`),
		Caller: toolapi.PrincipalView{UserID: "u1"},
	})
	if !errors.As(err, &te) || te.Class != toolapi.ErrDenied || reader.calls != 2 {
		t.Fatalf("every call must re-authorize, got calls=%d err=%v", reader.calls, err)
	}
}

func TestAnalysisInputIsReadOnlyPayload(t *testing.T) {
	reader := &fakeReader{view: api.EpisodeContext{WorkID: "w1", Episode: api.Episode{ID: "e1"}}}
	p, _ := New(Deps{Reader: reader})
	in, err := p.AnalysisInput(context.Background(), api.Caller{UserID: "u1"}, "w1", "e1")
	if err != nil || in.Instruction == "" || in.Context.Episode.ID != "e1" {
		t.Fatalf("analysis input failed: %+v %v", in, err)
	}
}

func TestProviderWorkListUsesTrustedCallerAndStrictArgs(t *testing.T) {
	reader := &fakeReader{works: []api.Work{{ID: "w1", Settings: api.WorkSettings{Title: "剧"}}}}
	p, _ := New(Deps{Reader: reader})
	res, err := p.Invoke(context.Background(), toolapi.Call{
		Name: toolapi.Name(ToolWorkList), Args: json.RawMessage(`{}`), Caller: toolapi.PrincipalView{UserID: "u1"},
	})
	if err != nil || len(res.Content) != 1 || !strings.Contains(res.Content[0].Text, `"w1"`) {
		t.Fatalf("work list failed: %+v %v", res, err)
	}
	before := reader.calls
	_, err = p.Invoke(context.Background(), toolapi.Call{
		Name: toolapi.Name(ToolWorkList), Args: json.RawMessage(`{"all":true}`), Caller: toolapi.PrincipalView{UserID: "u1"},
	})
	var te *toolapi.Error
	if !errors.As(err, &te) || te.Class != toolapi.ErrInvalid || reader.calls != before {
		t.Fatalf("unknown work-list args must be rejected before the reader: %v", err)
	}
	_, err = p.Invoke(context.Background(), toolapi.Call{
		Name: toolapi.Name(ToolWorkList), Args: json.RawMessage(`{}`),
	})
	if !errors.As(err, &te) || te.Class != toolapi.ErrDenied {
		t.Fatalf("work list without a caller must be denied: %v", err)
	}
}
