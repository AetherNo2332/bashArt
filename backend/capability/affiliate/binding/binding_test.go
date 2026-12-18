package binding

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
)

// fake is a zero-IO profiles port: the subpackage proves both edges (port fake
// Deps here) without a database.
type fake struct {
	profiles map[string]struct {
		user string
		bps  int64
	}
	bindings map[string]string
	lookErr  error
	bindErr  error
}

func newFake() *fake {
	return &fake{
		profiles: map[string]struct {
			user string
			bps  int64
		}{"promo": {user: "owner-1", bps: 1500}},
		bindings: map[string]string{},
	}
}

func (f *fake) Lookup(_ context.Context, code string) (string, int64, error) {
	if f.lookErr != nil {
		return "", 0, f.lookErr
	}
	p, ok := f.profiles[code]
	if !ok {
		return "", 0, nil
	}
	return p.user, p.bps, nil
}

func (f *fake) Bind(_ context.Context, code, referredUserID string, _ time.Time) (string, bool, error) {
	if f.bindErr != nil {
		return "", false, f.bindErr
	}
	p, ok := f.profiles[code]
	if !ok {
		return "", false, nil
	}
	if _, exists := f.bindings[referredUserID]; exists {
		return p.user, false, nil
	}
	f.bindings[referredUserID] = p.user
	return p.user, true, nil
}

func (f *fake) Binding(_ context.Context, referredUserID string) (string, int64, error) {
	owner, ok := f.bindings[referredUserID]
	if !ok {
		return "", 0, nil
	}
	return owner, 1500, nil
}

func newBinding(t *testing.T) (*T, *fake) {
	t.Helper()
	f := newFake()
	inner, err := New(Deps{Profiles: f, Now: func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return inner, f
}

func TestBindNormalizesAndIsIdempotent(t *testing.T) {
	inner, f := newBinding(t)
	ctx := context.Background()
	promoter, err := inner.Bind(ctx, api.BindRequest{Code: "  PROMO ", ReferredUserID: "u1"})
	if err != nil || promoter != "owner-1" {
		t.Fatalf("bind = %q, %v; want owner-1", promoter, err)
	}
	again, err := inner.Bind(ctx, api.BindRequest{Code: "PROMO", ReferredUserID: "u1"})
	if err != nil || again != "owner-1" {
		t.Fatalf("idempotent bind = %q, %v; want owner-1", again, err)
	}
	if len(f.bindings) != 1 {
		t.Fatalf("bindings = %d, want 1", len(f.bindings))
	}
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "promo", ReferredUserID: "owner-1"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("self-bind error = %v, want ErrInvalidRequest", err)
	}
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "nope", ReferredUserID: "u2"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown code error = %v, want ErrNotFound", err)
	}
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "", ReferredUserID: "u2"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("blank code error = %v, want ErrInvalidRequest", err)
	}
}

func TestBindRejectsRebindToDifferentPromoter(t *testing.T) {
	inner, f := newBinding(t)
	ctx := context.Background()
	f.profiles["other"] = struct {
		user string
		bps  int64
	}{user: "owner-2", bps: 1000}
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "promo", ReferredUserID: "u1"}); err != nil {
		t.Fatalf("first bind: %v", err)
	}
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "other", ReferredUserID: "u1"}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("rebind error = %v, want ErrInvalidRequest", err)
	}
}

func TestBindWrapsStoreFailure(t *testing.T) {
	inner, f := newBinding(t)
	f.lookErr = errors.New("db down")
	if _, err := inner.Bind(context.Background(), api.BindRequest{Code: "promo", ReferredUserID: "u1"}); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store error = %v, want ErrStoreUnavailable", err)
	}
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("New error = %v, want ErrInvalidRequest", err)
	}
}

func TestBindingReadsPromoterAndRate(t *testing.T) {
	inner, f := newBinding(t)
	ctx := context.Background()
	if _, err := inner.Bind(ctx, api.BindRequest{Code: "promo", ReferredUserID: "u1"}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	promoter, bps, err := inner.Binding(ctx, "u1")
	if err != nil || promoter != "owner-1" || bps != 1500 {
		t.Fatalf("binding = %q %d %v", promoter, bps, err)
	}
	if promoter, _, err := inner.Binding(ctx, "nobody"); err != nil || promoter != "" {
		t.Fatalf("unbound = %q %v, want empty", promoter, err)
	}
	_ = f
}