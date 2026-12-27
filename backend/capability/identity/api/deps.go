// axis: none

package api

import (
	"context"
	"io"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/outbound"
)

// Directory is the read side of the account table. UserByLogin accepts a
// username, an email address or a phone number so the login surface never has
// to guess which one the caller meant. UserCount lets registration tell the
// first-account bootstrap apart from an ordinary self-registration. A missing
// account is api.ErrUnauthenticated; any other read failure must be reported as
// a persistence error (api.ErrUnavailable), never as "not found".
type Directory interface {
	UserByID(ctx context.Context, userID string) (User, error)
	UserByLogin(ctx context.Context, login string) (User, error)
	HasAdmin(ctx context.Context) (bool, error)
	UserCount(ctx context.Context) (int, error)
	// CountActiveAdminsExcluding reports how many active administrators exist,
	// excluding one account id. The last-administrator protection reads it before
	// a role demotion, a disable or a bulk disable: zero means the excluded
	// account is the last admin and the action must be refused.
	CountActiveAdminsExcluding(ctx context.Context, excludeID string) (int, error)
	// CountUsersByGroupCode reports how many accounts hold the given user-group
	// code. It backs the group-side "in use" count owned by the group domain.
	CountUsersByGroupCode(ctx context.Context, code string) (int, error)
}

// Registrar is the write side of the account table. Update is deliberately one
// port call for the whole credential rotation: when revokeSessions is set the
// row write and the purge of every session of that user happen in one
// transaction, so a password change can never leave an old session alive.
//
// Update is a compare-and-swap on the credential snapshot: the caller passes
// the account row it read before mutating it, and the store writes only while
// the stored status, email and password_hash still equal that snapshot. A
// concurrent credential rotation therefore wins instead of being overwritten
// by a stale whole-row write; the losing caller gets api.ErrConflict (a
// missing account is api.ErrUnauthenticated).
type Registrar interface {
	Create(ctx context.Context, user User) error
	// CreateFirstAdmin inserts the user as administrator only if no active
	// administrator exists yet. The decision is made by the database (a
	// conditional insert), never by a process-local lock; the boolean reports
	// whether this call won the race.
	CreateFirstAdmin(ctx context.Context, user User) (created bool, err error)
	Update(ctx context.Context, user, snapshot User, revokeSessions bool) (revoked int64, err error)
}

// Sessions is the server-side session table. Issue receives the credential
// snapshot the caller authenticated in Session.User (status, email and password
// hash): the store takes the account row lock and inserts only while that
// snapshot still matches, so a login racing a password change cannot mint a
// session for the old credential. A missing account or a changed snapshot is
// api.ErrUnauthenticated.
type Sessions interface {
	Issue(ctx context.Context, session Session) error
	ByTokenHash(ctx context.Context, tokenHash string) (Session, error)
	// ByID reads a session by its row id. Profile credential changes need the
	// stored ReauthenticatedAt of the caller's own session, never a value the
	// transport hands in.
	ByID(ctx context.Context, sessionID string) (Session, error)
	RevokeForUser(ctx context.Context, userID string) (int64, error)
}

// Identities is the federated identity table: (provider, subject) is unique, so
// Upsert must never relink an existing binding to another account. An existing
// binding or a structured uniqueness violation is api.ErrConflict; every other
// failure is api.ErrUnavailable.
type Identities interface {
	FindByProvider(ctx context.Context, provider, subject string) (Identity, bool, error)
	Upsert(ctx context.Context, identity Identity) error
	ListByUser(ctx context.Context, userID string) ([]Identity, error)
}

// Codes is the verification-code table. Consume is the atomic attempt gate: it
// counts one attempt and, when matched is set, marks the code used at usedAt —
// but only while the row is unused and still has attempts left.
type Codes interface {
	Save(ctx context.Context, code Code) error
	Latest(ctx context.Context, target, purpose string) (Code, bool, error)
	Consume(ctx context.Context, id string, matched bool, usedAt time.Time) (admitted bool, err error)
}

// States is the one-shot OAuth/PKCE state table. ConsumeState marks the row used
// in one conditional statement and reports whether this call won.
type States interface {
	SaveState(ctx context.Context, state OAuthState) error
	ConsumeState(ctx context.Context, stateHash string, usedAt time.Time) (OAuthState, bool, error)
}

// KV is the shared atomic primitives this capability needs from Redis: the
// verification throttle counter, the worker-grant nonce ledger and the control
// grant revocation markers. Every one of them lives outside the process so a
// second instance sees the same state.
type KV interface {
	// Increment bumps key and returns the new value, creating it with ttl when
	// absent.
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
	// Remember records key for ttl and reports whether this call created it
	// (true = first sighting, false = replay).
	Remember(ctx context.Context, key string, ttl time.Duration) (bool, error)
	// Exists reports whether key is currently recorded without consuming it
	// or extending its ttl. A read failure is an error, never "absent": the
	// control-grant revocation check fails closed on it.
	Exists(ctx context.Context, key string) (bool, error)
}

// Mail is the outbound delivery port of identity: verification codes leave the
// process only through Deliver, and EmailAllowed answers the recipient-domain
// admission policy. The method shapes match capability/mail's contract verbatim
// over the shared foundation/mail Delivery, so capability/mail.Module satisfies
// this port with zero adapter (assembly pins it with a compile-time assertion).
// Delivery-log storage and retention are owned by capability/mail, not identity.
type Mail interface {
	Deliver(ctx context.Context, delivery Delivery) error
	// EmailAllowed answers from the injected policy source (policysettings);
	// identity never reads configuration itself.
	EmailAllowed(ctx context.Context, email string) (bool, error)
}

// AuditRecorder appends one governance action or identity event to the audit
// ledger. The actor id comes from the admin gate or the resolved session, never a
// request field.
type AuditRecorder interface {
	Append(ctx context.Context, entry auditmodel.Entry) error
}

// AdminStore is the persistence port behind the administrator directory.
type AdminStore interface {
	List(ctx context.Context, query AdminUserQuery) (AdminUserPage, error)
	ApplyStatus(ctx context.Context, userID, status string, updatedAt time.Time) (bool, error)
	// BatchByIDs resolves summaries by id, omitting unknown ids. It backs the
	// read-only directory reader BatchByIDs.
	BatchByIDs(ctx context.Context, ids []string) ([]AdminUserSummary, error)
	// SearchIDs returns account ids matching the query, bounded by limit.
	SearchIDs(ctx context.Context, query string, limit int) ([]string, error)
	// OverviewTotals aggregates the account lifecycle counts owned by identity
	// for the administrator overview. It reads only the users table.
	OverviewTotals(ctx context.Context) (UserOverviewTotals, error)
}

// ActivityLedger is the persistence port of the identity login-activity daily
// ledger. It is optional (nil = the login path records no activity and the
// metrics reader serves an empty projection); the store behind it owns only
// the user_activity_days table and reads no other domain's rows.
//
// RecordLogin is an idempotent upsert keyed by (userID, day): the same day
// accumulates login_count, and first/last_active_at bracket that day's logins.
// CountActiveUsersInWindow returns COUNT(DISTINCT user_id) for the inclusive
// [startDay, endDay] day range. DailyActivity returns one row per calendar day
// present in the range, grouped by day; missing days are zero-filled by the
// module, never by the store.
type ActivityLedger interface {
	RecordLogin(ctx context.Context, userID, day string, now time.Time) error
	CountActiveUsersInWindow(ctx context.Context, startDay, endDay string) (int, error)
	DailyActivity(ctx context.Context, startDay, endDay string) ([]ActivityTrendDay, error)
}

// PromoterBinder forwards the affiliate code a registration carried to the
// affiliate capability. Identity never imports affiliate: assembly injects a
// narrow adapter. The port is optional (nil = no registration-time binding) and
// best-effort: a binding failure must never fail the registration.
type PromoterBinder interface {
	BindReferral(ctx context.Context, userID, code string) error
}

// SignupHook is the post-registration callback the affiliate bonus axis plugs
// into. It is optional (nil = no hook) and best-effort: a hook failure must
// never fail or roll back the registration, which has already committed. The
// hook owner is responsible for its own idempotency (reference_key signup:<id>).
type SignupHook interface {
	OnRegistered(ctx context.Context, userID string) error
}

// GroupCatalog answers whether a user-group code exists. The group definition
// lives outside identity; the port is optional (nil = the existence check is
// skipped) and fail-closed on a read failure once injected.
type GroupCatalog interface {
	GroupExists(ctx context.Context, code string) (bool, error)
}

// PolicySource reads the access registration facts owned by policysettings. The
// capability owns the public projection; this port only carries the policy facts
// so identity does not hardcode an agreement, login mode or email gate.
type PolicySource interface {
	RegistrationPolicy(ctx context.Context) (RegistrationPolicy, error)
}

// PolicyStore is the persistence slice for the identity rate-limit strategy
// document. The adapter is assembled by assembly over the policysettings typed
// settings key (KeyIdentityPolicy); identity never imports that sibling's
// implementation. A nil store, or a load failure, falls back to the built-in
// legacy defaults rather than failing authentication closed.
type PolicyStore interface {
	// Load reads the current policy document and its revision. An absent row
	// reports the built-in default at revision 0.
	Load(ctx context.Context) (IdentityPolicy, int64, error)
	// Save persists one normalized, validated policy under CAS.
	Save(ctx context.Context, actorID string, policy IdentityPolicy, expectedRevision int64) (int64, error)
	// Reset restores the built-in default policy under CAS.
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps is the complete dependency statement of the identity capability: eight
// ports, three injected funcs (clock, id and the hardened outbound client),
// the provider table, the registered authorization scopes and the optional
// registration gate (nil fails closed for every account after the first).
type Deps struct {
	Directory  Directory
	Registrar  Registrar
	Sessions   Sessions
	Identities Identities
	Codes      Codes
	States     States
	KV         KV
	Mail       Mail

	// PromoterBinder binds a newly registered account to the affiliate code the
	// registration carried. Optional; failure never fails registration.
	PromoterBinder PromoterBinder

	// SignupHook fires after the account has committed (password registration
	// and OAuth first registration). Optional; failure never fails registration.
	SignupHook SignupHook

	// Groups resolves the existence of a user-group code. Optional; when nil
	// the group-code existence check is skipped.
	Groups GroupCatalog

	// Policy is the registration/login policy source. Required: a missing policy
	// source fails closed at construction instead of admitting a registration or
	// projecting a hardcoded policy.
	Policy PolicySource

	// RatePolicy is the persistence port of the identity rate-limit strategy
	// (registerPerHour / emailCodePerHour / loginIPPerTenMinutes /
	// loginAccountPerTenMinutes). Optional: a nil store serves the built-in
	// legacy defaults.
	RatePolicy PolicyStore

	// Audit records administrator actions and identity events. Required: an admin
	// write that cannot record who acted must fail closed at construction.
	Audit AuditRecorder

	// Admin is the administrator directory persistence port.
	Admin AdminStore

	// Activity is the login-activity daily ledger persistence port. Optional:
	// when nil, successful logins record no activity and the metrics reader
	// serves an empty projection; a wiring gap never fails authentication.
	Activity ActivityLedger

	// Now is injected so every timestamp decision is deterministic in tests.
	Now func() time.Time
	// NewID mints row identities (UUIDv7 in production).
	NewID func() (string, error)
	// Fetch is the only HTTP egress. It takes the neutral OutboundRequest and
	// returns the bounded answer of the injected foundation/outbound client, so
	// SSRF checks, the no-redirect rule, the 1 MiB body cap and the 15 s timeout
	// are guaranteed by the client, not by this capability.
	Fetch func(ctx context.Context, request OutboundRequest) (*outbound.Response, error)
	// Rand is the entropy source for session tokens, codes and PKCE verifiers.
	Rand io.Reader
	// Providers is the threshold OAuth/OIDC table (OIDC and Linux.do rows).
	Providers []OAuthProvider
	// OAuthProviderSource, when set, resolves the provider table again on each
	// OAuth request instead of reading only the static Providers table. The
	// composition root uses it for policy-driven rows (Linux.do): an
	// administrator's saved connection and client auth method take effect on the
	// next login without a restart. A nil source keeps the static table. A
	// source error fails the login closed; a row that fails provider validation
	// is dropped rather than taking the other providers down with it.
	OAuthProviderSource func(ctx context.Context) ([]OAuthProvider, error)
	// Scopes is the registered target-kind allowlist of scopeauthz.
	Scopes []string
	// GrantKeys is the ordered worker-grant HMAC key set: the first entry signs,
	// every entry verifies. Key ids are derived from the secret, so rotation is
	// "publish a new first key, keep the old one in AcceptedGrantKeys".
	GrantKeys [][]byte
	// AcceptedGrantKeys are the rotating-out keys that still verify.
	AcceptedGrantKeys [][]byte
	// RegistrationGate answers whether self-registration is open; it is the
	// consumer of the sms_email_registration switch. The gate is deliberately
	// optional and fail-closed: when it is nil, every registration after the
	// first account is denied instead of silently reopening. The first account
	// is always allowed to bootstrap the administrator.
	RegistrationGate func(ctx context.Context) (bool, error)
}
