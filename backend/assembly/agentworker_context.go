package assembly

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/agentgateway"
	identityapi "bashart/backend/capability/identity/api"
	agentcontextapi "bashart/backend/foundation/turncontext"
	critiqueapi "bashart/backend/modules/critique/api"
	dramaapi "bashart/backend/modules/drama/api"
)

type agentWorkerContextSelection struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

type agentWorkerContextFetchRequest struct {
	OwnerUserID string                        `json:"owner_user_id"`
	Scope       *agentWorkerScopeRef          `json:"scope"`
	Selections  []agentWorkerContextSelection `json:"selections"`
}

// agentWorkerContextFragmentView is the neutral fragment shape returned to
// Node. Go does not merge, dedupe, trim or budget fragments: ordering, token
// accounting and selection are Node's responsibility.
type agentWorkerContextFragmentView struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Tokens   int    `json:"tokens"`
}

type agentWorkerContextErrorView struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type agentWorkerContextProviderView struct {
	Name        string                           `json:"name"`
	Requirement string                           `json:"requirement"`
	Fragments   []agentWorkerContextFragmentView `json:"fragments"`
	Error       *agentWorkerContextErrorView     `json:"error"`
}

type agentWorkerContextFetchResponse struct {
	Providers []agentWorkerContextProviderView `json:"providers"`
}

// serveAgentWorkerContextFetch reads each business context provider
// individually for the delegated owner and the requested scope/selections.
// Selections are positional locators only: every provider re-authorizes the
// read through its own domain authorizer, and provider errors are reduced to
// a minimal class without echoing domain payloads.
func (h *AgentWorkerPlatform) serveAgentWorkerContextFetch(w http.ResponseWriter, r *http.Request) {
	claims, err := h.authenticate(r)
	if err != nil {
		agentgateway.WritePlatformError(w, err)
		return
	}
	var req agentWorkerContextFetchRequest
	if err := agentWorkerDecodeJSON(r, agentWorkerMaxContextBodyBytes, &req); err != nil {
		agentgateway.WritePlatformError(w, err)
		return
	}
	owner := strings.TrimSpace(req.OwnerUserID)
	if owner == "" {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id is required", false))
		return
	}
	if err := agentgateway.RequireDelegatedOwner(claims, owner); err != nil {
		agentgateway.WritePlatformError(w, err)
		return
	}
	if req.Scope == nil || strings.TrimSpace(req.Scope.Type) == "" || strings.TrimSpace(req.Scope.ID) == "" {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusBadRequest, "invalid", "scope.type and scope.id are required", false))
		return
	}
	scope := agentWorkerScopeRef{Type: strings.TrimSpace(req.Scope.Type), ID: strings.TrimSpace(req.Scope.ID)}
	if len(scope.Type) > 64 || len(scope.ID) > agentWorkerMaxScopeIDLength {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusBadRequest, "invalid", "scope is invalid", false))
		return
	}
	if !agentWorkerScopeEnabled(scope.Type) {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusForbidden, "scope_not_enabled", "scope type is not enabled for context", false))
		return
	}
	if len(req.Selections) > agentWorkerMaxContextSelections {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusBadRequest, "invalid", "too many context selections", false))
		return
	}
	selections := make([]agentcontextapi.Selection, 0, len(req.Selections))
	for _, selection := range req.Selections {
		id := strings.TrimSpace(selection.ID)
		kind := strings.TrimSpace(selection.Kind)
		ref := strings.TrimSpace(selection.Ref)
		// id + kind locate the selection; ref may be omitted because the
		// existing providers fall back to id as the locator. Every present
		// value stays bounded so a malformed selection is rejected before any
		// provider read.
		if id == "" || kind == "" ||
			len(id) > agentWorkerMaxSelectionIDLength || len(kind) > agentWorkerMaxSelectionKindLength ||
			len(ref) > agentWorkerMaxSelectionRefLength {
			agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusBadRequest, "invalid", "context selection is invalid", false))
			return
		}
		selections = append(selections, agentcontextapi.Selection{ID: id, Kind: kind, Ref: ref})
	}

	// Live owner state is checked before any provider read; the providers
	// still authorize the concrete scope and selections for this same owner.
	principal, oerr := h.owners.TaskPrincipal(r.Context(), owner)
	if oerr != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(oerr, identityapi.ErrDenied) || errors.Is(oerr, identityapi.ErrUnauthenticated) {
			agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
			return
		}
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusServiceUnavailable, "unavailable", "owner directory is unavailable", true))
		return
	}
	if principal.Status != "active" || principal.UserID != owner {
		agentgateway.WritePlatformError(w, agentgateway.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
		return
	}

	turn := agentcontextapi.Turn{
		OwnerUserID: owner,
		Scope:       agentcontextapi.ScopeRef{Type: scope.Type, ID: scope.ID},
		Selections:  selections,
	}
	views := make([]agentWorkerContextProviderView, 0, len(h.contextProviders))
	for _, provider := range h.contextProviders {
		if provider == nil {
			continue
		}
		view := agentWorkerContextProviderView{
			Name:        strings.TrimSpace(provider.Name()),
			Requirement: "optional",
			Fragments:   []agentWorkerContextFragmentView{},
		}
		if provider.Requirement() == agentcontextapi.Required {
			view.Requirement = "required"
		}
		fragments, ferr := provider.Fetch(r.Context(), turn)
		if ferr != nil {
			view.Error = classifyAgentWorkerContextError(ferr)
			views = append(views, view)
			continue
		}
		for _, fragment := range fragments {
			view.Fragments = append(view.Fragments, agentWorkerContextFragmentView{
				ID: fragment.ID, Key: fragment.Key, Provider: fragment.Provider,
				Title: fragment.Title, Text: fragment.Text, Tokens: fragment.Tokens,
			})
		}
		views = append(views, view)
	}
	agentgateway.WritePlatformJSON(w, http.StatusOK, agentWorkerContextFetchResponse{Providers: views})
}

// classifyAgentWorkerContextError reduces any domain/provider error to the
// minimal contract class (invalid|denied|unavailable) with a generic message.
// Raw error prose is never forwarded because it can carry domain titles, ids
// or internal details; Node only needs the class to apply required/optional
// handling and never treats a context error as a successful empty read.
func classifyAgentWorkerContextError(err error) *agentWorkerContextErrorView {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return &agentWorkerContextErrorView{Code: "unavailable", Message: "context provider is unavailable"}
	case errors.Is(err, agentcontextapi.ErrInvalid),
		errors.Is(err, critiqueapi.ErrInvalid), errors.Is(err, critiqueapi.ErrNotFound), errors.Is(err, critiqueapi.ErrInvalidOutput),
		errors.Is(err, dramaapi.ErrInvalid), errors.Is(err, dramaapi.ErrNotFound), errors.Is(err, dramaapi.ErrCrossWork):
		return &agentWorkerContextErrorView{Code: "invalid", Message: "context request is invalid"}
	case errors.Is(err, agentcontextapi.ErrRequiredMissing),
		errors.Is(err, critiqueapi.ErrDenied), errors.Is(err, dramaapi.ErrDenied), errors.Is(err, dramaapi.ErrFeatureDisabled):
		return &agentWorkerContextErrorView{Code: "denied", Message: "context access is denied"}
	default:
		return &agentWorkerContextErrorView{Code: "unavailable", Message: "context provider is unavailable"}
	}
}
