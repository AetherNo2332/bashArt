package main

import (
	"strings"
	"testing"
)

// Fixtures for the route -> handler -> authorization observation channel
// (2026-12-25; demoted to advisory-only on 2026-12-28).
//
// The candidate scan walks the real route table (assembly out.Routes.Handle /
// mux.Handle, surface/http ServeHTTP dispatch) and asks whether every dispatch
// leaf reaches an authorization primitive. Every case is proved through the
// observation channel: an ungated dispatch leaf emits an
// `arch: observe: G5-OBS-ROUTE-AUTH: candidate ...` note with zero Findings,
// and the corrected fixture (gate added, ungated branch deleted, or a public
// ledger reason added) goes quiet with zero Findings. Public routes are never
// guessed by file name: they need an explicit ledger line with a reason.

// assertRouteAuthAdvisory loads files, runs the advisory channel and asserts
// the required observe notes and the absence of forbidden ones. The former
// hard rule is not registered in rules(), so the observation never produces a
// hard Finding or affects the exit code.
func assertRouteAuthAdvisory(t *testing.T, files map[string]string, want, forbidden []string) {
	t.Helper()
	for _, r := range rules() {
		if r.ID == ruleRouteAuth || r.ID == obsRouteAuth {
			t.Fatalf("route-auth id %s must not be registered in rules()", r.ID)
		}
	}
	p := fixture(t, files)
	out := captureObserve(t, func() { runRouteAuthAdvisory(p, "") })
	if len(want) > 0 {
		prefix := "arch: observe: " + obsRouteAuth + ": candidate"
		if !strings.Contains(out, prefix) {
			t.Fatalf("expected an observe note from %s, got:\n%s", obsRouteAuth, out)
		}
		for _, s := range want {
			if !strings.Contains(out, s) {
				t.Fatalf("expected observe output to contain %q, got:\n%s", s, out)
			}
		}
	}
	for _, s := range forbidden {
		if strings.Contains(out, s) {
			t.Fatalf("unexpected observe output containing %q:\n%s", s, out)
		}
	}
}

// assertRouteAuthQuiet proves a corrected fixture leaves no observation note
// and no candidate in the unregistered candidate projection either.
func assertRouteAuthQuiet(t *testing.T, files map[string]string) {
	t.Helper()
	assertRouteAuthAdvisory(t, files, nil, []string{obsRouteAuth})
	wantClean(t, g5RouteAuth(fixture(t, files)))
}

// raFixtureUngated is a minimal module: assembly registers a handler through
// out.Routes.Handle, the handler's ServeHTTP dispatches /api/demo/items to
// listItems, and listItems reaches no authorization primitive.
func raFixtureUngated() map[string]string {
	return map[string]string{
		"modules/demo/surface/http/handler.go": `package http

import "net/http"

// Handler serves demo items.
type Handler struct {
	userID func(r *http.Request) (string, error)
}

// New builds the demo handler.
func New() *Handler {
	return &Handler{}
}

// ServeHTTP dispatches one demo request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/demo/items":
		h.listItems(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("[]"))
}
`,
		"assembly/wire.go": `package assembly

import (
	nethttp "net/http"

	demohttp "example.test/backend/modules/demo/surface/http"
)

// Assembly owns the wired route table.
type Assembly struct {
	Routes *nethttp.ServeMux
}

// Wire registers the demo routes.
func Wire() *Assembly {
	out := &Assembly{Routes: nethttp.NewServeMux()}
	handler := demohttp.New()
	out.Routes.Handle("/api/demo/", handler)
	return out
}
`,
	}
}

// TestG5RouteAuth_ObservesUngatedHandlerAndGoesQuietWhenGated is the
// advisory-side fixture: the ungated dispatch leaf produces an observe note
// and zero Findings, adding the authorization primitive clears it, and
// deleting the ungated branch clears it too.
func TestG5RouteAuth_ObservesUngatedHandlerAndGoesQuietWhenGated(t *testing.T) {
	files := raFixtureUngated()
	assertRouteAuthAdvisory(t, files,
		[]string{"Handler.listItems", "branch:modules/demo/surface/http#Handler.listItems"}, nil)

	// Write the gate: the leaf reaches h.userID(r), so the observe note goes.
	gated := raFixtureUngated()
	gated["modules/demo/surface/http/handler.go"] = strings.Replace(
		gated["modules/demo/surface/http/handler.go"],
		"\tw.WriteHeader(http.StatusOK)\n",
		"\tif _, err := h.userID(r); err != nil {\n\t\thttp.Error(w, \"unauthorized\", http.StatusUnauthorized)\n\t\treturn\n\t}\n\tw.WriteHeader(http.StatusOK)\n",
		1,
	)
	assertRouteAuthQuiet(t, gated)

	// Delete the route and its handler: nothing is exposed, so the note goes.
	deleted := raFixtureUngated()
	delete(deleted, "modules/demo/surface/http/handler.go")
	deleted["assembly/wire.go"] = `package assembly

import (
	nethttp "net/http"
)

// Assembly owns the wired route table.
type Assembly struct {
	Routes *nethttp.ServeMux
}

// Wire registers the demo routes.
func Wire() *Assembly {
	return &Assembly{Routes: nethttp.NewServeMux()}
}
`
	assertRouteAuthQuiet(t, deleted)
}

// TestG5RouteAuth_LedgerClearsOnlyWithReason proves the public-route reason
// ledger is fail-closed: a key without a reason clears nothing, and a key with
// a reason clears exactly that public route from the observe channel.
func TestG5RouteAuth_LedgerClearsOnlyWithReason(t *testing.T) {
	files := raFixtureUngated()
	// Gate the private leaf so the only open route is the inline health probe.
	files["modules/demo/surface/http/handler.go"] = strings.Replace(
		files["modules/demo/surface/http/handler.go"],
		"\tw.WriteHeader(http.StatusOK)\n",
		"\tif _, err := h.userID(r); err != nil {\n\t\thttp.Error(w, \"unauthorized\", http.StatusUnauthorized)\n\t\treturn\n\t}\n\tw.WriteHeader(http.StatusOK)\n",
		1,
	)
	files["assembly/wire.go"] = strings.Replace(
		files["assembly/wire.go"],
		"\tout.Routes.Handle(\"/api/demo/\", handler)\n",
		"\tout.Routes.Handle(\"/api/demo/\", handler)\n\tout.Routes.HandleFunc(\"/healthz\", func(w nethttp.ResponseWriter, r *nethttp.Request) {\n\t\tw.WriteHeader(nethttp.StatusOK)\n\t\t_, _ = w.Write([]byte(\"ok\"))\n\t})\n",
		1,
	)

	// No ledger: the public probe produces an observe note.
	assertRouteAuthAdvisory(t, files, []string{"route:assembly/wire.go#/healthz"}, nil)

	// A key without a reason clears nothing (fail-closed).
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: route-auth-public ===\nroute:assembly/wire.go#/healthz\n"
	assertRouteAuthAdvisory(t, files, []string{"route:assembly/wire.go#/healthz", "/healthz"}, nil)

	// A key with a reason clears that public route from the observation.
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: route-auth-public ===\nroute:assembly/wire.go#/healthz unauthenticated liveness probe returning static ok\n"
	assertRouteAuthQuiet(t, files)
}

// TestG5RouteAuth_HelperChainCountsAndSimilarNameDoesNot proves the candidate
// scan follows same-package helpers to the primitive (an already-wrapped
// helper is not a false positive) and does not trust a name that merely looks
// like a gate.
func TestG5RouteAuth_HelperChainCountsAndSimilarNameDoesNot(t *testing.T) {
	files := map[string]string{
		"modules/demo/surface/http/handler.go": `package http

import "net/http"

type Handler struct {
	userID func(r *http.Request) (string, error)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/demo/items":
		h.listItems(w, r)
	case r.URL.Path == "/api/demo/admin-items":
		h.adminItems(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	if _, err := h.caller(r); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) caller(r *http.Request) (string, error) {
	return h.userID(r)
}

func (h *Handler) adminItems(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeLocal(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// authorizeLocal looks like a gate by name but calls no authorization primitive.
func (h *Handler) authorizeLocal(r *http.Request) bool {
	return r.Header.Get("X-Role") == "admin"
}
`,
		"assembly/wire.go": `package assembly

import (
	nethttp "net/http"

	demohttp "example.test/backend/modules/demo/surface/http"
)

type Assembly struct {
	Routes *nethttp.ServeMux
}

func Wire() *Assembly {
	out := &Assembly{Routes: nethttp.NewServeMux()}
	out.Routes.Handle("/api/demo/", &demohttp.Handler{})
	return out
}
`,
	}
	assertRouteAuthAdvisory(t, files, []string{"Handler.adminItems"}, []string{"Handler.listItems"})
}

// TestG5RouteAuth_RegistrationFormsResolve proves the non-assembly route table
// forms are walked too: a surface handler's own mux.HandleFunc with a method
// reference, http.HandlerFunc wrapping a method, and Guard.Wrap(handler) whose
// wrapped handler is still judged on its dispatch leaves.
func TestG5RouteAuth_RegistrationFormsResolve(t *testing.T) {
	// (1) surface-owned mux: m.HandleFunc("GET ...", h.listItems)
	muxFiles := map[string]string{
		"modules/demo/surface/http/handler.go": `package http

import "net/http"

type Handler struct {
	mux    *http.ServeMux
	userID func(r *http.Request) (string, error)
}

func New() *Handler {
	h := &Handler{mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) routes() {
	m := h.mux
	m.HandleFunc("GET /api/demo/items", h.listItems)
	m.HandleFunc("GET /api/demo/safe", h.safeItems)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) safeItems(w http.ResponseWriter, r *http.Request) {
	if _, err := h.userID(r); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.WriteHeader(http.StatusOK)
}
`,
	}
	assertRouteAuthAdvisory(t, muxFiles, []string{"Handler.listItems"}, []string{"Handler.safeItems"})

	// (2) Guard.Wrap(handler): the wrapper is unwrapped, the wrapped handler's
	// leaves are still judged.
	wrapFiles := raFixtureUngated()
	wrapFiles["assembly/wire.go"] = `package assembly

import (
	nethttp "net/http"

	demohttp "example.test/backend/modules/demo/surface/http"
)

type guard struct{}

func (guard) Wrap(next nethttp.Handler) nethttp.Handler { return next }

var demoGuard guard

type Assembly struct {
	Routes *nethttp.ServeMux
}

func Wire() *Assembly {
	out := &Assembly{Routes: nethttp.NewServeMux()}
	handler := demohttp.New()
	out.Routes.Handle("/api/demo/", demoGuard.Wrap(handler))
	return out
}
`
	assertRouteAuthAdvisory(t, wrapFiles, []string{"Handler.listItems"}, nil)
}

// TestG5RouteAuth_EarlyPublicBranchDoesNotTaintPostGateDispatch proves the
// logicalmodel shape: an inline public read branch that serves and returns is
// the only candidate; the admin dispatch that runs AFTER h.authorize (and the
// actor-taking helper it calls) is covered by that gate and is not reported.
func TestG5RouteAuth_EarlyPublicBranchDoesNotTaintPostGateDispatch(t *testing.T) {
	files := map[string]string{
		"modules/demo/surface/http/handler.go": `package http

import (
	"context"
	"net/http"
)

type Handler struct {
	authorize func(ctx context.Context, r *http.Request) (string, error)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/api/demo/public" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	actor, err := h.authorize(r.Context(), r)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "demo.forbidden")
		return
	}
	h.adminRequest(w, r, path, actor)
}

func (h *Handler) adminRequest(w http.ResponseWriter, r *http.Request, path, actor string) {
	switch {
	case path == "/api/demo/admin/simulate":
		h.simulate(w, r, actor)
	}
}

func (h *Handler) simulate(w http.ResponseWriter, r *http.Request, actor string) {
	w.WriteHeader(http.StatusOK)
}
`,
	}
	assertRouteAuthAdvisory(t, files,
		[]string{"branch:modules/demo/surface/http#Handler.ServeHTTP"},
		[]string{"Handler.simulate", "adminRequest"})

	// Listing the inline public branch in the ledger clears the only candidate.
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: route-auth-public ===\nbranch:modules/demo/surface/http#Handler.ServeHTTP GET /api/demo/public is a public demo read\n"
	assertRouteAuthQuiet(t, files)
}

// TestRouteAuthAdvisory_EmitsObserveNotesOnly proves the advisory channel
// (G5-OBS-ROUTE-AUTH) reports the same candidates as `arch: observe:` notes,
// never as Findings, honours the scope filter, and that neither the advisory
// id nor the former hard id is registered in rules().
func TestRouteAuthAdvisory_EmitsObserveNotesOnly(t *testing.T) {
	p := fixture(t, raFixtureUngated())
	out := captureObserve(t, func() { runRouteAuthAdvisory(p, "") })
	if !strings.Contains(out, "arch: observe: "+obsRouteAuth+": candidate") {
		t.Fatalf("expected an observe note from %s, got:\n%s", obsRouteAuth, out)
	}
	if !strings.Contains(out, "branch:modules/demo/surface/http#Handler.listItems") {
		t.Fatalf("expected the open leaf ledger key in the advisory note, got:\n%s", out)
	}
	// Neither the advisory id nor the demoted hard id is in rules().
	for _, r := range rules() {
		if r.ID == obsRouteAuth || r.ID == ruleRouteAuth {
			t.Fatalf("route-auth id %s must not be registered in rules()", r.ID)
		}
	}
	// Scope filter: a capability/ scope excludes the modules/ candidate.
	if notes := routeAuthAdvisoryNotes(p, "capability/"); len(notes) != 0 {
		t.Fatalf("scope filter must exclude modules/ candidates, got %v", notes)
	}
}
