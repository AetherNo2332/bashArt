// axis: identity.oauth | root: Result

// Package oauth runs the federated login flow: one provider table (OIDC and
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
	"strings"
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
	Provider        string
	ReauthUserID    string
	ReauthSessionID string
	NextPath        string
	AcceptedTerms   bool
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
	DisplayName   string
	Email         string
	EmailVerified bool
	// EmailVerifiedAttested is true only when EmailVerified came from a
	// signature-verified OIDC id_token. The plain OAuth2 userinfo path carries
	// an unsigned profile (Linux.do has no email_verified field at all), so the
	// module must not apply the OIDC verified-email admission gate to it.
	EmailVerifiedAttested bool
	AvatarURL             string
	ReauthUserID          string
	// ReauthSessionID is the session the reauthentication OAuth flow began from;
	// the module only opens the five-minute window when both the user and this
	// session still match the account.
	ReauthSessionID string
	NextPath        string
	AcceptedTerms   bool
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
	Providers []api.OAuthProvider
	// ProviderSource, when set, resolves the provider table on every Start and
	// Exchange call (policy-driven rows such as Linux.do); nil keeps Providers.
	// A returned row that fails ValidateProvider is dropped: a broken policy row
	// disables that provider only and never takes the static rows down with it.
	ProviderSource func(ctx context.Context) ([]api.OAuthProvider, error)
	Now            func() time.Time
	NewID          func() (string, error)
	Rand           io.Reader
	TTL            time.Duration
}

// T is the OAuth facade. It holds no state beyond the immutable Deps.
type T struct {
	states         States
	fetch          func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error)
	hasAdmin       func(ctx context.Context) (bool, error)
	providers      []api.OAuthProvider
	providerSource func(ctx context.Context) ([]api.OAuthProvider, error)
	now            func() time.Time
	newID          func() (string, error)
	rnd            io.Reader
	ttl            time.Duration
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
		providerSource: deps.ProviderSource, now: deps.Now, newID: deps.NewID, rnd: rnd, ttl: ttl}, nil
}

// providersFor returns the provider table for one request. Without a source it
// is the construction-time table; with one, the source is consulted again so a
// policy edit takes effect on the next login. A source failure surfaces as
// ErrUnavailable; a dynamic row that fails validation is dropped (fail-closed
// for that provider) while the valid rows stay usable.
func (t *T) providersFor(ctx context.Context) ([]api.OAuthProvider, error) {
	if t.providerSource == nil {
		return t.providers, nil
	}
	rows, err := t.providerSource(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: provider policy is unavailable", api.ErrUnavailable)
	}
	resolved := internal.NormalizeProviders(rows)
	valid := make([]api.OAuthProvider, 0, len(resolved))
	for _, provider := range resolved {
		if err := internal.ValidateProvider(provider); err != nil {
			continue
		}
		valid = append(valid, provider)
	}
	return valid, nil
}

// Start builds the provider redirect and stores the one-shot PKCE state. The
// name is "Start" because Begin is the transaction token of the store layer:
// only store/ (or an explicit Atomic/Tx port) may own that word.
func (t *T) Start(ctx context.Context, request BeginRequest) (api.AuthURL, error) {
	providers, err := t.providersFor(ctx)
	if err != nil {
		return api.AuthURL{}, err
	}
	provider, ok := internal.FindProvider(providers, request.Provider)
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
	nonce, err := internal.NewNonce(t.rnd)
	if err != nil {
		return api.AuthURL{}, err
	}
	id, err := t.newID()
	if err != nil {
		return api.AuthURL{}, fmt.Errorf("%w: state id: %v", api.ErrUnavailable, err)
	}
	now := t.now().UTC()
	row := api.OAuthState{
		ID:              id,
		Provider:        provider.Name,
		StateHash:       internal.Hash(state),
		CodeVerifier:    verifier,
		Nonce:           nonce,
		ReauthUserID:    request.ReauthUserID,
		ReauthSessionID: request.ReauthSessionID,
		NextPath:        nextPath,
		AcceptedTerms:   request.AcceptedTerms,
		ExpiresAt:       now.Add(t.ttl),
		CreatedAt:       now,
	}
	if err := t.states.SaveState(ctx, row); err != nil {
		return api.AuthURL{}, internal.StoreError(err)
	}
	authorizeNonce := ""
	if internal.IsOIDC(provider) {
		authorizeNonce = nonce
	}
	authURL, err := internal.AuthorizeURLWithNonce(provider, state, challenge, authorizeNonce)
	if err != nil {
		return api.AuthURL{}, err
	}
	return api.AuthURL{URL: authURL, State: state, ExpiresAt: row.ExpiresAt}, nil
}

// Exchange consumes the one-shot state, redeems the code with the stored PKCE
// verifier and reads the provider profile.
func (t *T) Exchange(ctx context.Context, request ExchangeRequest) (Result, error) {
	providers, err := t.providersFor(ctx)
	if err != nil {
		return Result{}, err
	}
	provider, ok := internal.FindProvider(providers, request.Provider)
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
	tokens, err := internal.ExchangeCodeSet(ctx, t.fetch, provider, request.Code, row.CodeVerifier)
	if err != nil {
		return Result{}, err
	}
	if internal.IsOIDC(provider) {
		// OIDC mode trusts only claims inside a signature-verified id_token:
		// signature via JWKS, then iss/aud/nonce/exp. The userinfo endpoint is
		// not consulted, so an unverified address can never create an account.
		if strings.TrimSpace(tokens.IDToken) == "" {
			return Result{}, fmt.Errorf("%w: OIDC token response carries no id_token", api.ErrDenied)
		}
		claims, err := internal.VerifyIDToken(ctx, t.fetch, provider, tokens.IDToken, row.Nonce, t.now().UTC())
		if err != nil {
			return Result{}, err
		}
		return Result{
			Provider:              provider.Name,
			Subject:               claims.Subject,
			Username:              claims.Username,
			DisplayName:           claims.DisplayName,
			Email:                 claims.Email,
			EmailVerified:         claims.EmailVerified,
			EmailVerifiedAttested: true,
			AvatarURL:             claims.AvatarURL,
			ReauthUserID:          row.ReauthUserID,
			ReauthSessionID:       row.ReauthSessionID,
			NextPath:              row.NextPath,
			AcceptedTerms:         row.AcceptedTerms,
		}, nil
	}
	if strings.TrimSpace(tokens.IDToken) != "" {
		// Fail closed: an id_token from a row without issuer/JWKS configuration
		// was never verified, so it must not silently fall back to userinfo.
		return Result{}, fmt.Errorf("%w: provider returned an id_token but is not configured for OIDC", api.ErrDenied)
	}
	profile, err := internal.FetchProfile(ctx, t.fetch, provider, tokens.AccessToken)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Provider:        provider.Name,
		Subject:         profile.Subject,
		Username:        profile.Username,
		DisplayName:     profile.DisplayName,
		Email:           profile.Email,
		EmailVerified:   profile.EmailVerified,
		AvatarURL:       profile.AvatarURL,
		ReauthUserID:    row.ReauthUserID,
		ReauthSessionID: row.ReauthSessionID,
		NextPath:        row.NextPath,
		AcceptedTerms:   row.AcceptedTerms,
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
