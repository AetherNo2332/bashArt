package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/modules/drama/api"
)

func TestContextProviderNameAndRequirement(t *testing.T) {
	reader := &fakeReader{}
	p, err := NewContextProvider(reader)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != ContextProviderName || p.Requirement() != agentcontextapi.Optional {
		t.Fatalf("unexpected provider identity: %s %v", p.Name(), p.Requirement())
	}
	if _, err := NewContextProvider(nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("nil reader must be refused, got %v", err)
	}
}

func TestContextProviderFetchReturnsVersionedFragment(t *testing.T) {
	reader := &fakeReader{view: api.EpisodeContext{
		WorkID: "w1",
		Episode: api.Episode{ID: "e1", WorkID: "w1", Index: 2, Title: "第二集", Stage: api.StagePrompt,
			Status: api.EpisodeInProgress, PromptFingerprint: "pfp1", ConfirmedFingerprint: "", CharCount: 12},
		Shots:      []api.Shot{{ID: "s1", Index: 1, DurationSeconds: 5, Status: "pending"}},
		Prompts:    []api.Version{{SubjectKind: api.VersionPrompt, SubjectID: "s1", Version: 2, ContentHash: "ph1"}},
		Cuts:       []api.Cut{{Kind: api.CutClip, State: api.CutStale}},
		ScriptHash: "script-hash",
	}}
	p, _ := NewContextProvider(reader)
	turn := agentcontextapi.Turn{
		OwnerUserID: "u1",
		Scope:       agentcontextapi.ScopeRef{Type: "drama", ID: "w1"},
		Selections:  []agentcontextapi.Selection{{Kind: "drama_episode", Ref: "e1"}},
	}
	frags, err := p.Fetch(context.Background(), turn)
	if err != nil || len(frags) != 1 {
		t.Fatalf("fetch failed: %v %v", frags, err)
	}
	f := frags[0]
	if f.Provider != ContextProviderName || f.ID != "drama.episode.e1" || !strings.Contains(f.Title, "第2集") {
		t.Fatalf("unexpected fragment identity: %+v", f)
	}
	if f.Tokens <= 0 || !strings.Contains(f.Text, "e1") || !strings.Contains(f.Text, "镜头 #1") || !strings.Contains(f.Text, "prompt v2") {
		t.Fatalf("fragment text is incomplete: %+v", f)
	}
	if !strings.Contains(f.Key, ":prompt:pfp1:") {
		t.Fatalf("fragment key must bind stage and prompt fingerprint: %s", f.Key)
	}
	if reader.calls != 1 {
		t.Fatalf("reader calls = %d, want 1", reader.calls)
	}
	// Same version yields the same dedupe key; a changed stage yields a new one.
	again, err := p.Fetch(context.Background(), turn)
	if err != nil || again[0].Key != f.Key {
		t.Fatalf("same context must dedupe to the same key: %v", err)
	}
	reader.view.Episode.Stage = api.StageVideo
	changed, err := p.Fetch(context.Background(), turn)
	if err != nil || changed[0].Key == f.Key {
		t.Fatalf("changed episode stage must change the fragment key: %v", err)
	}
	if reader.calls != 3 {
		t.Fatalf("fetch must re-authorize through the reader each time, calls=%d", reader.calls)
	}
}

func TestContextProviderSkipsTurnWithoutCompleteLocator(t *testing.T) {
	reader := &fakeReader{view: api.EpisodeContext{WorkID: "w1", Episode: api.Episode{ID: "e1"}}}
	p, _ := NewContextProvider(reader)
	// Scope only: no episode locator → no fragment and no reader call.
	frags, err := p.Fetch(context.Background(), agentcontextapi.Turn{OwnerUserID: "u1", Scope: agentcontextapi.ScopeRef{Type: "drama", ID: "w1"}})
	if err != nil || len(frags) != 0 || reader.calls != 0 {
		t.Fatalf("an incomplete locator must produce no fragment: %v %v calls=%d", frags, err, reader.calls)
	}
	// Episode scope + work selection works too.
	frags, err = p.Fetch(context.Background(), agentcontextapi.Turn{OwnerUserID: "u1",
		Scope:      agentcontextapi.ScopeRef{Type: "drama_episode", ID: "e1"},
		Selections: []agentcontextapi.Selection{{Kind: "work", Ref: "w1"}}})
	if err != nil || len(frags) != 1 {
		t.Fatalf("episode scope plus work selection must resolve: %v %v", frags, err)
	}
	if _, err := p.Fetch(context.Background(), agentcontextapi.Turn{Scope: agentcontextapi.ScopeRef{Type: "drama", ID: "w1"}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing owner must fail closed, got %v", err)
	}
}

func TestContextProviderReauthorizesAndFailsClosed(t *testing.T) {
	reader := &fakeReader{err: api.ErrDenied}
	p, _ := NewContextProvider(reader)
	turn := agentcontextapi.Turn{OwnerUserID: "u1", Scope: agentcontextapi.ScopeRef{Type: "drama", ID: "w1"},
		Selections: []agentcontextapi.Selection{{Kind: "episode", Ref: "e1"}}}
	if _, err := p.Fetch(context.Background(), turn); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("denied read must fail closed, got %v", err)
	}
	// A restored attempt re-reads the same authorization: it hits the reader
	// again and keeps failing closed while access is denied.
	if _, err := p.Fetch(context.Background(), turn); !errors.Is(err, api.ErrDenied) || reader.calls != 2 {
		t.Fatalf("every fetch must re-authorize: calls=%d err=%v", reader.calls, err)
	}
}

func TestContextProviderBoundsLargeShotLists(t *testing.T) {
	shots := make([]api.Shot, 80)
	for i := range shots {
		shots[i] = api.Shot{ID: "s", Index: i + 1}
	}
	reader := &fakeReader{view: api.EpisodeContext{WorkID: "w1", Episode: api.Episode{ID: "e1", Index: 1}, Shots: shots}}
	p, _ := NewContextProvider(reader)
	frags, err := p.Fetch(context.Background(), agentcontextapi.Turn{OwnerUserID: "u1",
		Scope:      agentcontextapi.ScopeRef{Type: "drama", ID: "w1"},
		Selections: []agentcontextapi.Selection{{Kind: "drama_episode", Ref: "e1"}}})
	if err != nil || len(frags) != 1 || !strings.Contains(frags[0].Text, "其余 20 个镜头未列出") {
		t.Fatalf("large shot list must be bounded: %v", err)
	}
}
