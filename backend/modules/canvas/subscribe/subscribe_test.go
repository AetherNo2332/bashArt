package subscribe

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/write"
)

type testSource struct {
	mu   sync.Mutex
	wake chan struct{}
	err  error
}

func newTestSource() *testSource {
	return &testSource{wake: make(chan struct{}, 1)}
}

func (s *testSource) Watch(_ context.Context, _ string) (<-chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return s.wake, nil
}

func (s *testSource) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type fixture struct {
	t      *testing.T
	ctx    context.Context
	cancel context.CancelFunc
	store  *contracttest.MemoryStore
	writer *write.Applier
	source *testSource
	sub    *Subscriber
	canvas string
	seq    int
	authz  api.Authorizer
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	store := contracttest.NewMemoryStore()
	canvasID := "c_" + t.Name()
	store.SeedCanvas(canvasID, "u1", 0)
	writer, err := write.New(write.Deps{Store: store, Authorizer: contracttest.AllowAll{}, ChangeSink: &contracttest.RecordingSink{}})
	if err != nil {
		t.Fatalf("write.New: %v", err)
	}
	source := newTestSource()
	return &fixture{t: t, ctx: ctx, cancel: cancel, store: store, writer: writer, source: source,
		canvas: canvasID, authz: contracttest.AllowAll{}}
}

func (f *fixture) build(authz api.Authorizer) *Subscriber {
	f.t.Helper()
	if authz == nil {
		authz = f.authz
	}
	sub, err := New(Deps{Store: f.store, Authorizer: authz, Source: f.source})
	if err != nil {
		f.t.Fatalf("subscribe.New: %v", err)
	}
	return sub
}

func (f *fixture) writeCommand() {
	f.t.Helper()
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvas, Surface: api.SurfaceUser, OpID: "op-" + strconv.Itoa(f.seq) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10),
		BaseRevision: f.store.Revision("u1", f.canvas),
		Creates:      []api.NodeCreate{{Type: "text", Fields: map[string]json.RawMessage{"content": json.RawMessage(`"hi"`)}}},
	}
	if _, err := f.writer.Apply(f.ctx, identity.Principal{UserID: "u1"}, cmd); err != nil {
		f.t.Fatalf("Apply: %v", err)
	}
	f.source.poke()
}

func recv(t *testing.T, ch <-chan api.Change) (api.Change, bool) {
	t.Helper()
	select {
	case c, ok := <-ch:
		return c, ok
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for change frame")
		return api.Change{}, false
	}
}

func TestChangesReplaysFromCursorThenLive(t *testing.T) {
	f := newFixture(t)
	defer f.cancel()
	f.writeCommand()
	f.writeCommand()
	sub := f.build(nil)
	p := identity.Principal{UserID: "u1"}
	ch, err := sub.Changes(f.ctx, p, f.canvas, api.NewCursor(0))
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	// Two replayed commands (rev 1, 2), then watermark for rev 2.
	c1, ok := recv(t, ch)
	if !ok || c1.Revision != 1 || len(c1.Ops) != 1 || !c1.Final || c1.Cursor != api.NewCursor(1) {
		t.Fatalf("frame1 = %+v (ok=%v)", c1, ok)
	}
	c2, _ := recv(t, ch)
	if c2.Revision != 2 || len(c2.Ops) != 1 {
		t.Fatalf("frame2 = %+v", c2)
	}
	wm, _ := recv(t, ch)
	if wm.Revision != 2 || len(wm.Ops) != 0 || wm.Cursor != api.NewCursor(2) || !wm.Final {
		t.Fatalf("watermark = %+v, want revision 2 with empty ops", wm)
	}
	// Live: a new command wakes the stream and replays from the last cursor.
	f.writeCommand()
	c3, _ := recv(t, ch)
	if c3.Revision != 3 || len(c3.Ops) != 1 {
		t.Fatalf("live frame = %+v, want rev 3", c3)
	}
	wm3, _ := recv(t, ch)
	if wm3.Revision != 3 || len(wm3.Ops) != 0 {
		t.Fatalf("live watermark = %+v", wm3)
	}
	// Cancel closes the channel.
	f.cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("channel delivered a frame after cancel")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("channel not closed after cancel")
	}
}

func TestChangesEmptyCursorStartsAtHeadWithoutReplay(t *testing.T) {
	f := newFixture(t)
	defer f.cancel()
	f.writeCommand()
	f.writeCommand()
	sub := f.build(nil)
	ch, err := sub.Changes(f.ctx, identity.Principal{UserID: "u1"}, f.canvas, "")
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	wm, _ := recv(t, ch)
	if wm.Revision != 2 || len(wm.Ops) != 0 {
		t.Fatalf("first frame = %+v, want watermark at head 2 (no replay)", wm)
	}
	f.writeCommand()
	next, _ := recv(t, ch)
	if next.Revision != 3 || len(next.Ops) != 1 {
		t.Fatalf("live frame = %+v, want rev 3", next)
	}
}

func TestChangesRejectsBadCursorAndMissingCanvas(t *testing.T) {
	f := newFixture(t)
	defer f.cancel()
	f.writeCommand()
	sub := f.build(nil)
	p := identity.Principal{UserID: "u1"}
	if _, err := sub.Changes(f.ctx, p, f.canvas, "bogus"); api.ReasonOf(err) != api.ReasonInvalidCommand || api.SubcodeOf(err) != api.SubcodeCursorInvalid {
		t.Fatalf("bad cursor err = %v, want invalid_command/cursor_invalid", err)
	}
	if _, err := sub.Changes(f.ctx, p, f.canvas, api.NewCursor(99)); api.SubcodeOf(err) != api.SubcodeCursorInvalid {
		t.Fatalf("ahead cursor err = %v, want cursor_invalid", err)
	}
	if _, err := sub.Changes(f.ctx, p, "missing", ""); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("missing canvas err = %v, want entity_deleted", err)
	}
	denied := f.build(contracttest.Policy{DenyRead: true})
	if _, err := denied.Changes(f.ctx, p, f.canvas, ""); api.ReasonOf(err) != api.ReasonEntityDeleted {
		t.Fatalf("denied err = %v, want entity_deleted", err)
	}
}
