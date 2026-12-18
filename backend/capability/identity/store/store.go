// Package store is the SQL persistence adapter of capability/identity. It owns
// the only write path to users, auth_sessions, user_identities, oauth_states,
// verification_codes and email_logs. It speaks a narrow DB port so every SQL
// branch is testable without a database.
//
// Two invariants need more than one statement and therefore a transaction:
// session issuance takes the account row lock before inserting, and a credential
// rotation writes the account row and purges every session in one unit. Atomic is
// the port for exactly those two.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/store/internal/query"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects the placeholder style and the locking statement. It is the
// shared pure foundation/sqltext vocabulary, aliased here so this store's Deps
// surface keeps its package-local name.
type Dialect = sqltext.Dialect

// The supported dialects.
const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// maxCodeAttempts mirrors the verification policy: a store-level guard so even a
// racing caller cannot exceed the attempt budget.
const maxCodeAttempts = 5

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the identity store.
type S struct {
	db      tx.DB
	dialect Dialect
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("identity/store: Deps.DB is required")

// EmailLog is one delivery-log row. The mail adapter writes it through the store
// so the 90-day retention sweep has exactly one owner.
type EmailLog struct {
	ID        string
	UserID    string
	ToAddress string
	Template  string
	Subject   string
	Status    string
	Error     string
	CreatedAt time.Time
}

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

// UserByID reads one account.
func (s *S) UserByID(ctx context.Context, userID string) (api.User, error) {
	return s.userBy(ctx, selectUserSQL+" WHERE id = ?", userID)
}

// UserByLogin reads the account whose username, email or phone matches login.
func (s *S) UserByLogin(ctx context.Context, login string) (api.User, error) {
	return s.userBy(ctx, selectUserSQL+" WHERE username = ? OR email = ? OR phone = ? LIMIT 1", login, login, login)
}

// HasAdmin reports whether any active administrator exists. The first-admin
// bootstrap gate reads it; the race itself is settled by the conditional insert.
func (s *S) HasAdmin(ctx context.Context) (bool, error) {
	rows, err := s.query(ctx, "SELECT COUNT(*) FROM users WHERE role = 'admin' AND status = 'active'")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	count := int64(0)
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return false, err
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return count > 0, nil
}

// UserCount reports how many accounts exist. Registration uses it to tell the
// first-account bootstrap (no switch or code needed) apart from self-registration.
func (s *S) UserCount(ctx context.Context) (int, error) {
	rows, err := s.query(ctx, "SELECT COUNT(*) FROM users")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := int64(0)
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return int(count), nil
}

// Create inserts one account. A uniqueness violation is reported as
// api.ErrConflict and any other failure as api.ErrUnavailable, so the capability
// can answer 409 vs 503 without reading driver text.
func (s *S) Create(ctx context.Context, user api.User) error {
	if _, err := s.exec(ctx, insertUserSQL, insertUserArgs(user, string(s.dialect))...); err != nil {
		return conflictOrUnavailable(err)
	}
	return nil
}

// CreateFirstAdmin inserts the administrator row only when no administrator
// exists yet. The decision is made by the database in one statement (plus a
// transactional advisory lock on Postgres), never by a process-local lock, so
// concurrent registrations across instances still yield exactly one admin.
func (s *S) CreateFirstAdmin(ctx context.Context, user api.User) (bool, error) {
	inserted := false
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		if s.dialect == Postgres {
			// A transaction-scoped advisory lock makes the check-then-insert
			// serializable across instances without a table-wide lock.
			if _, err := tx.Exec(ctx, s.rebind("SELECT pg_advisory_xact_lock(?)"), int64(7301)); err != nil {
				return err
			}
		}
		args := insertUserArgs(user, string(s.dialect))
		statement := s.rebind(`INSERT INTO users (` + userColumnNames + `)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin')`)
		affected, err := tx.Exec(ctx, statement, args...)
		if err != nil {
			return err
		}
		inserted = affected > 0
		return nil
	})
	if err != nil {
		return false, conflictOrUnavailable(err)
	}
	return inserted, nil
}

// Update writes the account row only while its credential snapshot still
// matches (status, email and password_hash equal the caller's snapshot), and,
// when revokeSessions is set, deletes every session of that account in the same
// transaction. The boolean is the contract: a password or email change can
// never leave an old session alive. A stale snapshot is api.ErrConflict (the
// concurrent writer won), a missing account is api.ErrUnauthenticated.
func (s *S) Update(ctx context.Context, user, snapshot api.User, revokeSessions bool) (int64, error) {
	revoked := int64(0)
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		statement := s.rebind(`UPDATE users SET username = ?, email = ?, phone = ?,
			email_verified_at = ?, phone_verified_at = ?, display_name = ?, avatar_mode = ?,
			avatar_preset = ?, avatar_version = ?, avatar_object_key = ?, role = ?, status = ?,
			is_promoter = ?, user_group = ?, password_hash = ?, last_login_at = ?, updated_at = ?
			WHERE id = ? AND status = ? AND email = ? AND password_hash = ?`)
		args := append(updateUserArgs(user, string(s.dialect)),
			snapshot.Status, snapshot.Email, snapshot.PasswordHash)
		affected, err := tx.Exec(ctx, statement, args...)
		if err != nil {
			// A duplicate email/username is a 409, a dead connection is a 503:
			// the classification decision belongs to this adapter, not to the caller.
			return conflictOrUnavailable(err)
		}
		if affected == 0 {
			// Distinguish a vanished account from a lost CAS race: both write
			// nothing, but only one means "read the row again and retry".
			exists, err := rowExists(ctx, tx, s.rebind("SELECT COUNT(*) FROM users WHERE id = ?"), user.ID)
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("%w: account %q does not exist", api.ErrUnauthenticated, user.ID)
			}
			return fmt.Errorf("%w: account %q changed after it was read", api.ErrConflict, user.ID)
		}
		if !revokeSessions {
			return nil
		}
		count, err := tx.Exec(ctx, s.rebind("DELETE FROM auth_sessions WHERE user_id = ?"), user.ID)
		if err != nil {
			return err
		}
		revoked = count
		return nil
	})
	if err != nil {
		// Keep the adapter's own classifications (missing account, duplicate
		// address, dead pool); anything else is an unavailable store.
		if errors.Is(err, api.ErrUnauthenticated) || errors.Is(err, api.ErrConflict) || errors.Is(err, api.ErrUnavailable) {
			return 0, err
		}
		return 0, conflictOrUnavailable(err)
	}
	return revoked, nil
}

// Issue stores one session. It first takes the account row lock with a CAS on
// the credential snapshot the caller authenticated (Session.User), so concurrent
// issuance serializes and a login racing a password/email/status change cannot
// mint a session for the old credential. A missing account or a changed
// snapshot is api.ErrUnauthenticated (sign in again).
func (s *S) Issue(ctx context.Context, session api.Session) error {
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		expected := session.User
		if expected.Status != "active" {
			// The snapshot itself must say active: a suspended account can never
			// hold a session even when the row still equals the snapshot.
			return fmt.Errorf("%w: account %q cannot hold a session for this credential snapshot", api.ErrUnauthenticated, session.UserID)
		}
		locked, err := tx.Exec(ctx, s.rebind(
			"UPDATE users SET updated_at = ? WHERE id = ? AND status = 'active' AND email = ? AND password_hash = ?"),
			query.Time(session.UpdatedAt), session.UserID, expected.Email, expected.PasswordHash)
		if err != nil {
			return err
		}
		if locked == 0 {
			return fmt.Errorf("%w: account %q cannot hold a session for this credential snapshot", api.ErrUnauthenticated, session.UserID)
		}
		_, err = tx.Exec(ctx, s.rebind(`INSERT INTO auth_sessions
			(id, user_id, token_hash, reauthenticated_at, expires_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`),
			session.ID, session.UserID, session.TokenHash,
			query.NullableTime(session.ReauthenticatedAt),
			query.Time(session.ExpiresAt), query.Time(session.CreatedAt), query.Time(session.UpdatedAt))
		return err
	})
}

// ByTokenHash reads one session by the only stored form of its token.
func (s *S) ByTokenHash(ctx context.Context, tokenHash string) (api.Session, error) {
	return s.sessionBy(ctx, `SELECT id, user_id, token_hash, COALESCE(reauthenticated_at, ''),
		expires_at, created_at, updated_at FROM auth_sessions WHERE token_hash = ?`, tokenHash)
}

// ByID reads one session by its row id. Profile credential changes read the
// stored ReauthenticatedAt here instead of trusting a value from the transport.
func (s *S) ByID(ctx context.Context, sessionID string) (api.Session, error) {
	return s.sessionBy(ctx, `SELECT id, user_id, token_hash, COALESCE(reauthenticated_at, ''),
		expires_at, created_at, updated_at FROM auth_sessions WHERE id = ?`, sessionID)
}

func (s *S) sessionBy(ctx context.Context, statement, arg string) (api.Session, error) {
	var session api.Session
	rows, err := s.query(ctx, s.rebind(statement), arg)
	if err != nil {
		return api.Session{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Session{}, err
		}
		return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
	}
	var reauthenticated, expires, created, updated string
	if err := rows.Scan(&session.ID, &session.UserID, &session.TokenHash, &reauthenticated,
		&expires, &created, &updated); err != nil {
		return api.Session{}, err
	}
	if err := assignTimes(&session.ReauthenticatedAt, reauthenticated, &session.ExpiresAt, expires,
		&session.CreatedAt, created, &session.UpdatedAt, updated); err != nil {
		return api.Session{}, err
	}
	return session, nil
}

// RevokeForUser deletes every session of one account and returns how many.
func (s *S) RevokeForUser(ctx context.Context, userID string) (int64, error) {
	return s.exec(ctx, s.rebind("DELETE FROM auth_sessions WHERE user_id = ?"), userID)
}

// FindByProvider reads the binding of (provider, subject).
func (s *S) FindByProvider(ctx context.Context, provider, subject string) (api.Identity, bool, error) {
	rows, err := s.query(ctx, s.rebind(`SELECT id, user_id, provider, subject, provider_username,
		avatar_url, created_at, updated_at FROM user_identities WHERE provider = ? AND subject = ?`), provider, subject)
	if err != nil {
		return api.Identity{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Identity{}, false, err
		}
		return api.Identity{}, false, nil
	}
	identity, err := scanIdentity(rows)
	if err != nil {
		return api.Identity{}, false, err
	}
	return identity, true, nil
}

// Upsert inserts one binding. An existing (provider, subject) keeps its account:
// DO NOTHING plus the unique index means a binding is never re-linked by a race.
// The conflict target repeats the index predicate: the unique index on
// (provider, subject) is partial (only non-empty subjects), and both Postgres and
// SQLite refuse to infer a partial index from a bare column list.
func (s *S) Upsert(ctx context.Context, identity api.Identity) error {
	affected, err := s.exec(ctx, s.rebind(`INSERT INTO user_identities
		(id, user_id, provider, subject, provider_username, avatar_url, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, subject) WHERE subject <> '' DO NOTHING`),
		identity.ID, identity.UserID, identity.Provider, identity.Subject,
		identity.ProviderUsername, identity.AvatarURL,
		query.Time(identity.CreatedAt), query.Time(identity.UpdatedAt))
	if err != nil {
		// ON CONFLICT DO NOTHING normally turns a duplicate binding into
		// affected == 0 below; any error that reaches here is still classified
		// from the driver's structured code so a genuine unique violation stays
		// a conflict and every other failure is unavailable.
		return conflictOrUnavailable(err)
	}
	if affected == 0 {
		return fmt.Errorf("%w: identity %s/%s is already bound", api.ErrConflict, identity.Provider, identity.Subject)
	}
	return nil
}

// ListByUser reads every binding of one account, oldest first.
func (s *S) ListByUser(ctx context.Context, userID string) ([]api.Identity, error) {
	rows, err := s.query(ctx, s.rebind(`SELECT id, user_id, provider, subject, provider_username,
		avatar_url, created_at, updated_at FROM user_identities WHERE user_id = ? ORDER BY created_at ASC, id ASC`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Identity
	for rows.Next() {
		identity, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, identity)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Save stores one verification code.
func (s *S) Save(ctx context.Context, code api.Code) error {
	_, err := s.exec(ctx, s.rebind(`INSERT INTO verification_codes
		(id, user_id, session_id, target, channel, purpose, code_hash, credential_hash,
		 attempts, expires_at, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		code.ID, code.UserID, code.SessionID, code.Target, code.Channel, code.Purpose,
		code.CodeHash, code.CredentialHash, int64(code.Attempts),
		query.Time(code.ExpiresAt), query.NullableTime(code.UsedAt), query.Time(code.CreatedAt))
	return err
}

// Latest reads the newest live code of one target+purpose pair.
func (s *S) Latest(ctx context.Context, target, purpose string) (api.Code, bool, error) {
	rows, err := s.query(ctx, s.rebind(`SELECT `+codeColumns+`
		FROM verification_codes WHERE target = ? AND purpose = ?
		ORDER BY created_at DESC, id DESC LIMIT 1`), target, purpose)
	if err != nil {
		return api.Code{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Code{}, false, err
		}
		return api.Code{}, false, nil
	}
	code, err := scanCode(rows)
	if err != nil {
		return api.Code{}, false, err
	}
	return code, true, nil
}

// Consume spends one attempt atomically. When matched is set the same statement
// marks the row used, guarded by used_at IS NULL and the attempt budget, so two
// racing redemptions cannot both win.
func (s *S) Consume(ctx context.Context, id string, matched bool, usedAt time.Time) (bool, error) {
	var (
		statement string
		args      []any
	)
	if matched {
		statement = `UPDATE verification_codes SET attempts = attempts + 1, used_at = ?
			WHERE id = ? AND used_at IS NULL AND attempts < ?`
		args = []any{query.Time(usedAt), id, maxCodeAttempts}
	} else {
		statement = `UPDATE verification_codes SET attempts = attempts + 1
			WHERE id = ? AND used_at IS NULL AND attempts < ?`
		args = []any{id, maxCodeAttempts}
	}
	affected, err := s.exec(ctx, s.rebind(statement), args...)
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SaveState stores one one-shot OAuth state row.
func (s *S) SaveState(ctx context.Context, state api.OAuthState) error {
	_, err := s.exec(ctx, s.rebind(`INSERT INTO oauth_states
		(id, provider, state_hash, code_verifier, nonce, reauth_user_id, reauth_session_id,
		 next_path, accepted_terms, expires_at, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		state.ID, state.Provider, state.StateHash, state.CodeVerifier, state.Nonce,
		state.ReauthUserID, state.ReauthSessionID, state.NextPath,
		query.BoolParam(state.AcceptedTerms, string(s.dialect)), query.Time(state.ExpiresAt),
		query.NullableTime(state.UsedAt), query.Time(state.CreatedAt))
	return err
}

// ConsumeState marks one state row used in a single conditional statement and
// returns it. The second caller gets found=false: the state is one-shot.
func (s *S) ConsumeState(ctx context.Context, stateHash string, usedAt time.Time) (api.OAuthState, bool, error) {
	affected, err := s.exec(ctx, s.rebind(
		"UPDATE oauth_states SET used_at = ? WHERE state_hash = ? AND used_at IS NULL"),
		query.Time(usedAt), stateHash)
	if err != nil {
		return api.OAuthState{}, false, err
	}
	if affected == 0 {
		return api.OAuthState{}, false, nil
	}
	state, err := s.stateByHash(ctx, stateHash)
	if err != nil {
		return api.OAuthState{}, false, err
	}
	return state, true, nil
}

// LogDelivery appends one delivery-log row.
func (s *S) LogDelivery(ctx context.Context, entry EmailLog) error {
	_, err := s.exec(ctx, s.rebind(`INSERT INTO email_logs
		(id, user_id, to_address, template, subject, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
		entry.ID, entry.UserID, entry.ToAddress, entry.Template, entry.Subject,
		entry.Status, entry.Error, query.Time(entry.CreatedAt))
	return err
}

// PurgeLogs deletes delivery-log rows older than before and returns the count.
func (s *S) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, s.rebind("DELETE FROM email_logs WHERE created_at < ?"), query.Time(before))
}

func (s *S) userBy(ctx context.Context, statement string, args ...any) (api.User, error) {
	rows, err := s.query(ctx, s.rebind(statement), args...)
	if err != nil {
		return api.User{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.User{}, err
		}
		return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return scanUser(rows)
}

// rowExists runs a COUNT(*) query through the transaction's own port. It is the
// only extra read Update needs to tell a vanished account apart from a lost CAS
// race after an UPDATE matched no row.
func rowExists(ctx context.Context, tx tx.Tx, statement string, args ...any) (bool, error) {
	rows, err := tx.Query(ctx, statement, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return false, err
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *S) stateByHash(ctx context.Context, stateHash string) (api.OAuthState, error) {
	rows, err := s.query(ctx, s.rebind(`SELECT id, provider, state_hash, code_verifier, nonce,
		reauth_user_id, reauth_session_id, next_path,
		CASE WHEN accepted_terms THEN 1 ELSE 0 END, expires_at, COALESCE(used_at, ''), created_at
		FROM oauth_states WHERE state_hash = ?`), stateHash)
	if err != nil {
		return api.OAuthState{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.OAuthState{}, err
		}
		return api.OAuthState{}, fmt.Errorf("%w: state not found", api.ErrDenied)
	}
	var (
		state                    api.OAuthState
		accepted                 any
		expires, used, createdAt string
	)
	if err := rows.Scan(&state.ID, &state.Provider, &state.StateHash, &state.CodeVerifier, &state.Nonce,
		&state.ReauthUserID, &state.ReauthSessionID, &state.NextPath, &accepted, &expires, &used, &createdAt); err != nil {
		return api.OAuthState{}, err
	}
	flag, err := query.Bool(accepted)
	if err != nil {
		return api.OAuthState{}, err
	}
	state.AcceptedTerms = flag
	if err := assignTimes(&state.ExpiresAt, expires, &state.UsedAt, used, &state.CreatedAt, createdAt); err != nil {
		return api.OAuthState{}, err
	}
	return state, nil
}

func scanUser(rows Rows) (api.User, error) {
	var (
		user                         api.User
		promoter                     any
		emailVerified, phoneVerified string
		lastLogin, created, updated  string
	)
	if err := rows.Scan(&user.ID, &user.Username, &user.Email, &user.Phone, &emailVerified, &phoneVerified,
		&user.DisplayName, &user.AvatarMode, &user.AvatarPreset, &user.AvatarVersion, &user.AvatarObjectKey,
		&user.Role, &user.Status, &promoter, &user.UserGroup, &user.PasswordHash,
		&lastLogin, &created, &updated); err != nil {
		return api.User{}, err
	}
	flag, err := query.Bool(promoter)
	if err != nil {
		return api.User{}, err
	}
	user.IsPromoter = flag
	if err := assignTimes(&user.EmailVerifiedAt, emailVerified, &user.PhoneVerifiedAt, phoneVerified,
		&user.LastLoginAt, lastLogin, &user.CreatedAt, created, &user.UpdatedAt, updated); err != nil {
		return api.User{}, err
	}
	return user, nil
}

func scanIdentity(rows Rows) (api.Identity, error) {
	var (
		identity         api.Identity
		created, updated string
	)
	if err := rows.Scan(&identity.ID, &identity.UserID, &identity.Provider, &identity.Subject,
		&identity.ProviderUsername, &identity.AvatarURL, &created, &updated); err != nil {
		return api.Identity{}, err
	}
	if err := assignTimes(&identity.CreatedAt, created, &identity.UpdatedAt, updated); err != nil {
		return api.Identity{}, err
	}
	return identity, nil
}

func scanCode(rows Rows) (api.Code, error) {
	var (
		code          api.Code
		attempts      int64
		expires, used string
		created       string
	)
	if err := rows.Scan(&code.ID, &code.UserID, &code.SessionID, &code.Target, &code.Channel,
		&code.Purpose, &code.CodeHash, &code.CredentialHash, &attempts, &expires, &used, &created); err != nil {
		return api.Code{}, err
	}
	code.Attempts = int(attempts)
	if err := assignTimes(&code.ExpiresAt, expires, &code.UsedAt, used, &code.CreatedAt, created); err != nil {
		return api.Code{}, err
	}
	return code, nil
}

// assignTimes parses pairs of (target, raw) timestamps.
func assignTimes(pairs ...any) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		target, ok := pairs[i].(*time.Time)
		if !ok {
			return fmt.Errorf("identity/store: invalid time target %T", pairs[i])
		}
		raw, ok := pairs[i+1].(string)
		if !ok {
			return fmt.Errorf("identity/store: invalid time source %T", pairs[i+1])
		}
		parsed, err := query.ParseTime(raw)
		if err != nil {
			return err
		}
		*target = parsed
	}
	return nil
}

func insertUserArgs(user api.User, dialect string) []any {
	return []any{
		user.ID, user.Username, user.Email, user.Phone,
		query.NullableTime(user.EmailVerifiedAt), query.NullableTime(user.PhoneVerifiedAt),
		user.DisplayName, user.AvatarMode, user.AvatarPreset, user.AvatarVersion, user.AvatarObjectKey,
		user.Role, user.Status, query.BoolParam(user.IsPromoter, dialect), user.UserGroup, user.PasswordHash,
		query.NullableTime(user.LastLoginAt), query.Time(user.CreatedAt), query.Time(user.UpdatedAt),
	}
}

func updateUserArgs(user api.User, dialect string) []any {
	return []any{
		user.Username, user.Email, user.Phone,
		query.NullableTime(user.EmailVerifiedAt), query.NullableTime(user.PhoneVerifiedAt),
		user.DisplayName, user.AvatarMode, user.AvatarPreset, user.AvatarVersion, user.AvatarObjectKey,
		user.Role, user.Status, query.BoolParam(user.IsPromoter, dialect), user.UserGroup, user.PasswordHash,
		query.NullableTime(user.LastLoginAt), query.Time(user.UpdatedAt), user.ID,
	}
}

func (s *S) rebind(statement string) string { return sqltext.Rebind(statement, string(s.dialect)) }

func (s *S) exec(ctx context.Context, statement string, args ...any) (int64, error) {
	return s.db.Exec(ctx, s.rebind(statement), args...)
}

func (s *S) query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.db.Query(ctx, s.rebind(statement), args...)
}

// userColumnNames is the writable column list: plain identifiers only, because
// it appears in INSERT and UPDATE statements.
const userColumnNames = `id, username, email, phone, email_verified_at, phone_verified_at,
	display_name, avatar_mode, avatar_preset, avatar_version, avatar_object_key, role, status,
	is_promoter, user_group, password_hash, last_login_at, created_at, updated_at`

// userColumns is the read projection: nullable timestamps are coalesced so Scan
// never sees NULL, and the boolean is normalised to 0/1 for both dialects.
const userColumns = `id, username, email, phone, COALESCE(email_verified_at, ''), COALESCE(phone_verified_at, ''),
	display_name, avatar_mode, avatar_preset, avatar_version, avatar_object_key, role, status,
	CASE WHEN is_promoter THEN 1 ELSE 0 END, user_group, password_hash, COALESCE(last_login_at, ''),
	created_at, updated_at`

const selectUserSQL = `SELECT ` + userColumns + ` FROM users`

const insertUserSQL = `INSERT INTO users (` + userColumnNames + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const codeColumns = `id, user_id, session_id, target, channel, purpose, code_hash,
	credential_hash, attempts, expires_at, COALESCE(used_at, ''), created_at`

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md). Drivers are registered by cmd/, never here.
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. The closure receives the neutral transaction view, so
// identity's writes and any caller then-hook share one unit of work.
func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

// sqlTx is the transactional handle satisfied by *sql.Tx.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)

// conflictOrUnavailable classifies a write failure from the driver's structured
// error code: a uniqueness violation is a conflict (the caller answered 409);
// anything else, including NOT NULL / CHECK / FOREIGN KEY failures, is an
// unavailable store (the caller answered 503). Text is never inspected.
func conflictOrUnavailable(err error) error {
	if sqltext.IsUniqueViolation(err) {
		return fmt.Errorf("%w: %v", api.ErrConflict, err)
	}
	return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
}
