// Package oauth owns the federated login flow: one provider table (OIDC and
// Linux.do are rows, not branches), PKCE S256, HTTPS-only endpoints, one-shot
// state and code exchange through the injected outbound client. It never merges
// accounts by email; that decision belongs to the identity module and is refused
// there by design.
package oauth

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/oauth/internal"
	"bashart/backend/foundation/outbound"
)

// States is the one-shot OAuth state table port.
type States interface {
	SaveState(ctx context.Context, state api.OAuthState) error
	ConsumeState(ctx context.Context, stateHash string, usedAt time.Time) (api.OAuthState, bool, error)
}

// BeginRequest starts one authorization-code flow.
type BeginRequest struct {
	Provider      string
	ReauthUserID  string
	NextPath      string
	AcceptedTerms bool
}

// ExchangeRequest finishes it.
type ExchangeRequest struct {
	Provider string
	Code     string
	State    string
}

// Result is the verified third-party profile plus the state context that must
// survive back to the caller.
type Result struct {
	Provider      string
	Subject       string
	Username      string
	Email         string
	EmailVerified bool
	AvatarURL     string
	ReauthUserID  string
	NextPath      string
	AcceptedTerms bool
}

// Deps is the OAuth subpackage's dependency statement: the one-shot state table,
// the hardened HTTP egress (foundation/outbound behind the neutral
// api.OutboundRequest value), the administrator gate that keeps federated login
// closed until the first admin exists, the provider table, the clock, ids and
// entropy.
type Deps struct {
	States    States
	Fetch     func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error)
	HasAdmin  func(ctx context.Context) (bool, error)
	Providers []api.Provider
	Now       func() time.Time
	NewID     func() (string, error)
	Rand      io.Reader
	TTL       time.Duration
}

// T is the OAuth facade. It holds no state beyond the immutable Deps.
type T struct {
	states    States
	fetch     func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error)
	hasAdmin  func(ctx context.Context) (bool, error)
	providers []api.Provider
	now       func() time.Time
	newID     func() (string, error)
	rnd       io.Reader
	ttl       time.Duration
}

// New validates the ports, the provider table and the state lifetime.
func New(deps Deps) (*T, error) {
	if deps.States == nil || deps.Fetch == nil || deps.HasAdmin == nil {
		return nil, fmt.Errorf("%w: oauth.Deps ports are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: oauth.Deps.Now and Deps.NewID are required", api.ErrInvalid)
	}
	providers := internal.NormalizeProviders(deps.Providers)
	if len(providers) == 0 {
		return nil, fmt.Errorf("%w: oauth needs at least one provider", api.ErrInvalid)
	}
	for _, provider := range providers {
		if err := internal.ValidateProvider(provider); err != nil {
			return nil, err
		}
	}
	rnd := deps.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = internal.StateTTL
	}
	if ttl > internal.MaxStateTTL {
		return nil, fmt.Errorf("%w: state TTL %s exceeds %s", api.ErrInvalid, ttl, internal.MaxStateTTL)
	}
	return &T{states: deps.States, fetch: deps.Fetch, hasAdmin: deps.HasAdmin, providers: providers,
		now: deps.Now, newID: deps.NewID, rnd: rnd, ttl: ttl}, nil
}

// Start builds the provider redirect and stores the one-shot PKCE state. The
// name is "Start" because Begin is the transaction token of the store layer:
// only store/ (or an explicit Atomic/Tx port) may own that word.
func (t *T) Start(ctx context.Context, request BeginRequest) (api.AuthURL, error) {
	provider, ok := internal.FindProvider(t.providers, request.Provider)
	if !ok {
		return api.AuthURL{}, fmt.Errorf("%w: provider %q is not configured", api.ErrDenied, request.Provider)
	}
	if err := t.adminGate(ctx); err != nil {
		return api.AuthURL{}, err
	}
	nextPath, err := internal.NextPath(request.NextPath)
	if err != nil {
		return api.AuthURL{}, err
	}
	state, verifier, challenge, err := internal.NewState(t.rnd)
	if err != nil {
		return api.AuthURL{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.AuthURL{}, fmt.Errorf("%w: state id: %v", api.ErrUnavailable, err)
	}
	now := t.now().UTC()
	row := api.OAuthState{
		ID:            id,
		Provider:      provider.Name,
		StateHash:     internal.Hash(state),
		CodeVerifier:  verifier,
		ReauthUserID:  request.ReauthUserID,
		NextPath:      nextPath,
		AcceptedTerms: request.AcceptedTerms,
		ExpiresAt:     now.Add(t.ttl),
		CreatedAt:     now,
	}
	if err := t.states.SaveState(ctx, row); err != nil {
		return api.AuthURL{}, internal.StoreError(err)
	}
	authURL, err := internal.AuthorizeURL(provider, state, challenge)
	if err != nil {
		return api.AuthURL{}, err
	}
	return api.AuthURL{URL: authURL, State: state, ExpiresAt: row.ExpiresAt}, nil
}

// Exchange consumes the one-shot state, redeems the code with the stored PKCE
// verifier and reads the provider profile.
func (t *T) Exchange(ctx context.Context, request ExchangeRequest) (Result, error) {
	provider, ok := internal.FindProvider(t.providers, request.Provider)
	if !ok {
		return Result{}, fmt.Errorf("%w: provider %q is not configured", api.ErrDenied, request.Provider)
	}
	if err := t.adminGate(ctx); err != nil {
		return Result{}, err
	}
	if request.Code == "" || request.State == "" {
		return Result{}, fmt.Errorf("%w: code and state are required", api.ErrInvalid)
	}
	row, found, err := t.states.ConsumeState(ctx, internal.Hash(request.State), t.now().UTC())
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	if !found {
		return Result{}, fmt.Errorf("%w: state is unknown or already used", api.ErrDenied)
	}
	if row.Provider != provider.Name {
		return Result{}, fmt.Errorf("%w: state belongs to another provider", api.ErrDenied)
	}
	if !t.now().UTC().Before(row.ExpiresAt) {
		return Result{}, fmt.Errorf("%w: state expired", api.ErrDenied)
	}
	token, err := internal.ExchangeCode(ctx, t.fetch, provider, request.Code, row.CodeVerifier)
	if err != nil {
		return Result{}, err
	}
	profile, err := internal.FetchProfile(ctx, t.fetch, provider, token)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Provider:      provider.Name,
		Subject:       profile.Subject,
		Username:      profile.Username,
		Email:         profile.Email,
		EmailVerified: profile.EmailVerified,
		AvatarURL:     profile.AvatarURL,
		ReauthUserID:  row.ReauthUserID,
		NextPath:      row.NextPath,
		AcceptedTerms: row.AcceptedTerms,
	}, nil
}

// adminGate refuses federated login until the first administrator exists: OAuth
// must never be able to bootstrap the account of last resort.
func (t *T) adminGate(ctx context.Context) error {
	admin, err := t.hasAdmin(ctx)
	if err != nil {
		return fmt.Errorf("%w: administrator gate unavailable", api.ErrUnavailable)
	}
	if !admin {
		return fmt.Errorf("%w: federated login is closed until the first administrator exists", api.ErrDenied)
	}
	return nil
}
