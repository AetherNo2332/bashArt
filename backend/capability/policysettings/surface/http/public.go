// Package http is the HTTP surface of capability/policysettings. This file
// owns the public (anonymous) read axis: the branded appearance projection and
// the welcome-page gate. The administrative surface lives in handler.go and
// keeps its own admin authorization gate.
package http

import (
	"context"
	"errors"
	"net/http"

	"bashart/backend/capability/policysettings/api"
)

// AppearanceReader projects the public-safe appearance DTO.
type AppearanceReader interface {
	PublicAppearance(ctx context.Context) (api.PublicAppearance, error)
}

// WelcomeReader reports whether the welcome page is enabled.
type WelcomeReader interface {
	WelcomeEnabled(ctx context.Context) (bool, error)
}

// PublicDeps is the public surface's complete dependency statement.
type PublicDeps struct {
	Appearance AppearanceReader
	Welcome    WelcomeReader
}

// PublicHandler serves the anonymous public routes.
type PublicHandler struct {
	appearance AppearanceReader
	welcome    WelcomeReader
}

// NewPublic validates the ports.
func NewPublic(deps PublicDeps) (*PublicHandler, error) {
	if deps.Appearance == nil || deps.Welcome == nil {
		return nil, errors.New("policysettings/http: PublicDeps.Appearance and PublicDeps.Welcome are required")
	}
	return &PublicHandler{appearance: deps.Appearance, welcome: deps.Welcome}, nil
}

// ServeHTTP routes the public verbs and paths.
func (h *PublicHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
		return
	}
	switch r.URL.Path {
	case "/public/appearance":
		h.readAppearance(w, r)
	case "/public/welcome":
		h.readWelcome(w, r)
	default:
		writeError(w, http.StatusNotFound, "policysettings.route", "unknown public setting route")
	}
}

func (h *PublicHandler) readAppearance(w http.ResponseWriter, r *http.Request) {
	appearance, err := h.appearance.PublicAppearance(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, appearance)
}

func (h *PublicHandler) readWelcome(w http.ResponseWriter, r *http.Request) {
	enabled, err := h.welcome.WelcomeEnabled(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"welcome_enabled": enabled})
}
