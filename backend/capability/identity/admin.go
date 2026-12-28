package identity

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/requestmeta"
)

// Administrator role and status values the directory writes.
const (
	// anonymousActor is the actor id recorded on an authentication failure that
	// names no existing account. The audit ledger requires a non-empty actor, so
	// an empty actor would make the failed attempt invisible in the login log.
	anonymousActor = "anonymous"
	// maxFingerprintBytes bounds the caller-controlled User-Agent recorded in
	// audit metadata.
	maxFingerprintBytes = 512
)

// List projects the administrator directory onto a paged summary result.
func (m *Module) List(ctx context.Context, query api.AdminUserQuery) (api.AdminUserPage, error) {
	page, err := m.deps.Admin.List(ctx, query)
	if err != nil {
		return api.AdminUserPage{}, classify(api.ErrUnavailable, err)
	}
	return page, nil
}

// Detail reads one account together with its provider bindings.
func (m *Module) Detail(ctx context.Context, userID string) (api.AdminUserDetail, error) {
	user, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return api.AdminUserDetail{}, accountReadFailure(err)
	}
	identities, err := m.deps.Identities.ListByUser(ctx, user.ID)
	if err != nil {
		return api.AdminUserDetail{}, classify(api.ErrUnavailable, err)
	}
	return adminDetail(user, identities), nil
}

// Create provisions a managed account. The acting account id comes from the admin
// gate; the request body can never name the actor.
func (m *Module) Create(ctx context.Context, actorID string, req api.AdminUserCreateRequest) (api.AdminUserDetail, error) {
	username := strings.TrimSpace(req.Username)
	email := normalizeEmail(req.Email)
	if username == "" || email == "" {
		return api.AdminUserDetail{}, fmt.Errorf("%w: username and email are required", api.ErrInvalid)
	}
	if err := m.passwords.Validate(username, req.Password); err != nil {
		return api.AdminUserDetail{}, err
	}
	if err := m.assertEmailAllowed(ctx, email); err != nil {
		return api.AdminUserDetail{}, err
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = roleMember
	}
	if !validAdminRole(role) {
		return api.AdminUserDetail{}, fmt.Errorf("%w: role must be %q, %q or %q", api.ErrInvalid, roleAdmin, roleMember, roleUser)
	}
	status := statusActive
	if req.Status != nil && strings.TrimSpace(*req.Status) != "" {
		status = strings.TrimSpace(*req.Status)
		if status != statusActive && status != statusDisabled {
			return api.AdminUserDetail{}, fmt.Errorf("%w: status must be %q or %q", api.ErrInvalid, statusActive, statusDisabled)
		}
	}
	group := strings.TrimSpace(req.UserGroup)
	if group == "" {
		group = userGroup
	}
	if err := m.assertGroupExists(ctx, group); err != nil {
		return api.AdminUserDetail{}, err
	}
	hash, err := m.passwords.Hash(req.Password)
	if err != nil {
		return api.AdminUserDetail{}, classify(api.ErrUnavailable, err)
	}
	id, err := m.deps.NewID()
	if err != nil {
		return api.AdminUserDetail{}, fmt.Errorf("%w: account id: %v", api.ErrUnavailable, err)
	}
	now := m.deps.Now().UTC()
	user := api.User{
		ID:           id,
		Username:     username,
		Email:        email,
		Phone:        strings.TrimSpace(req.Phone),
		DisplayName:  displayNameOf(req.DisplayName, username),
		AvatarMode:   api.AvatarModePreset,
		Role:         role,
		Status:       status,
		UserGroup:    group,
		IsPromoter:   req.IsPromoter,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := m.deps.Registrar.Create(ctx, user); err != nil {
		return api.AdminUserDetail{}, classify(api.ErrConflict, err)
	}
	if err := m.recordAdmin(ctx, actorID, api.ActionAdminCreate, user,
		fmt.Sprintf("created account %s (role: %s)", username, role),
		map[string]string{auditmodel.MetadataResult: auditmodel.ResultSuccess}); err != nil {
		return api.AdminUserDetail{}, classify(api.ErrUnavailable, err)
	}
	identities, err := m.deps.Identities.ListByUser(ctx, user.ID)
	if err != nil {
		return api.AdminUserDetail{}, classify(api.ErrUnavailable, err)
	}
	return adminDetail(user, identities), nil
}

// Update mutates a managed account's directory fields. Credential rotation and
// address changes stay on the self-service profile path.
func (m *Module) Update(ctx context.Context, actorID string, userID string, req api.AdminUserUpdateRequest) error {
	current, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return accountReadFailure(err)
	}
	self := current.ID == actorID
	if req.Role != nil {
		role := strings.TrimSpace(*req.Role)
		if !validAdminRole(role) {
			return fmt.Errorf("%w: role must be %q, %q or %q", api.ErrInvalid, roleAdmin, roleMember, roleUser)
		}
		if self && current.Role == roleAdmin && role != roleAdmin {
			return fmt.Errorf("%w: an administrator cannot remove their own admin role", api.ErrDenied)
		}
	}
	if req.Status != nil {
		status := strings.TrimSpace(*req.Status)
		if status != statusActive && status != statusDisabled {
			return fmt.Errorf("%w: status must be %q or %q", api.ErrInvalid, statusActive, statusDisabled)
		}
		if self && status == statusDisabled {
			return fmt.Errorf("%w: an administrator cannot disable their own account", api.ErrDenied)
		}
	}
	if req.UserGroup != nil {
		group := strings.TrimSpace(*req.UserGroup)
		if group != "" {
			if err := m.assertGroupExists(ctx, group); err != nil {
				return err
			}
		}
	}
	updated := current
	if req.DisplayName != nil {
		updated.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	if req.Role != nil {
		updated.Role = strings.TrimSpace(*req.Role)
	}
	if req.Status != nil {
		updated.Status = strings.TrimSpace(*req.Status)
	}
	if req.UserGroup != nil {
		updated.UserGroup = strings.TrimSpace(*req.UserGroup)
	}
	if req.IsPromoter != nil {
		updated.IsPromoter = *req.IsPromoter
	}
	// Last-administrator protection: an active administrator may not be demoted
	// when this account is the last active admin left.
	if current.Role == roleAdmin && updated.Role != roleAdmin {
		count, err := m.deps.Directory.CountActiveAdminsExcluding(ctx, current.ID)
		if err != nil {
			return classify(api.ErrUnavailable, err)
		}
		if count == 0 {
			return fmt.Errorf("%w: at least one administrator must remain", api.ErrDenied)
		}
	}
	updated.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, updated, current, false); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	if err := m.recordAdmin(ctx, actorID, api.ActionAdminUpdate, updated,
		fmt.Sprintf("updated account %s (role: %s, status: %s)", updated.Username, updated.Role, updated.Status),
		map[string]string{auditmodel.MetadataResult: auditmodel.ResultSuccess}); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// Disable suspends one account and revokes its sessions. A caller may not disable
// their own account; the last active administrator is protected.
func (m *Module) Disable(ctx context.Context, actorID string, userID string) error {
	current, err := m.deps.Directory.UserByID(ctx, strings.TrimSpace(userID))
	if err != nil {
		return accountReadFailure(err)
	}
	if current.ID == actorID {
		return fmt.Errorf("%w: an administrator cannot disable their own account", api.ErrDenied)
	}
	if current.Status == statusDisabled {
		return nil
	}
	if current.Role == roleAdmin {
		count, err := m.deps.Directory.CountActiveAdminsExcluding(ctx, current.ID)
		if err != nil {
			return classify(api.ErrUnavailable, err)
		}
		if count == 0 {
			return fmt.Errorf("%w: at least one administrator must remain", api.ErrDenied)
		}
	}
	changed, err := m.deps.Admin.ApplyStatus(ctx, current.ID, statusDisabled, m.deps.Now().UTC())
	if err != nil {
		return classify(api.ErrUnavailable, err)
	}
	if !changed {
		return fmt.Errorf("%w: account %q does not exist", api.ErrDenied, current.ID)
	}
	if err := m.recordAdmin(ctx, actorID, api.ActionAdminDisable, current,
		"disabled account "+current.Username, nil); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// BulkDisable suspends every active target that is not the acting account. Targets
// that are already disabled or that the gate protects are reported as skipped.
func (m *Module) BulkDisable(ctx context.Context, actorID string, userIDs []string) (api.BulkDisableResult, error) {
	result := api.BulkDisableResult{Disabled: []string{}, Skipped: []string{}}
	for _, raw := range userIDs {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			continue
		}
		current, err := m.deps.Directory.UserByID(ctx, userID)
		if err != nil {
			result.Skipped = append(result.Skipped, userID)
			continue
		}
		if current.ID == actorID || current.Status == statusDisabled {
			result.Skipped = append(result.Skipped, userID)
			continue
		}
		if current.Role == roleAdmin {
			count, err := m.deps.Directory.CountActiveAdminsExcluding(ctx, current.ID)
			if err != nil || count == 0 {
				result.Skipped = append(result.Skipped, userID)
				continue
			}
		}
		changed, err := m.deps.Admin.ApplyStatus(ctx, current.ID, statusDisabled, m.deps.Now().UTC())
		if err != nil || !changed {
			result.Skipped = append(result.Skipped, userID)
			continue
		}
		result.Disabled = append(result.Disabled, current.ID)
	}
	if err := m.recordAdmin(ctx, actorID, api.ActionAdminDisable, api.User{},
		fmt.Sprintf("bulk disabled %d account(s) (skipped %d)", len(result.Disabled), len(result.Skipped)),
		map[string]string{auditmodel.MetadataResult: auditmodel.ResultSuccess}); err != nil {
		return api.BulkDisableResult{}, classify(api.ErrUnavailable, err)
	}
	return result, nil
}

// BatchByIDs implements the read-only directory reader over the account store.
func (m *Module) BatchByIDs(ctx context.Context, ids []string) ([]api.AdminUserSummary, error) {
	summaries, err := m.deps.Admin.BatchByIDs(ctx, ids)
	if err != nil {
		return nil, classify(api.ErrUnavailable, err)
	}
	return summaries, nil
}

// SearchIDs implements the read-only directory reader search.
func (m *Module) SearchIDs(ctx context.Context, query string, limit int) ([]string, error) {
	ids, err := m.deps.Admin.SearchIDs(ctx, query, limit)
	if err != nil {
		return nil, classify(api.ErrUnavailable, err)
	}
	return ids, nil
}

// DisplayNames projects the directory name shape for the given ids.
func (m *Module) DisplayNames(ctx context.Context, ids []string) (map[string]api.NameProjection, error) {
	summaries, err := m.BatchByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]api.NameProjection, len(summaries))
	for _, summary := range summaries {
		out[summary.UserID] = api.NameProjection{
			UserName:    summary.Username,
			DisplayName: summary.DisplayName,
			Account:     summary.Email,
		}
	}
	return out, nil
}

// CountUsersByGroupCode reports how many accounts hold the given group code,
// backing the group-domain "in use" count.
func (m *Module) CountUsersByGroupCode(ctx context.Context, code string) (int, error) {
	count, err := m.deps.Directory.CountUsersByGroupCode(ctx, strings.TrimSpace(code))
	if err != nil {
		return 0, classify(api.ErrUnavailable, err)
	}
	return count, nil
}

// UserOverviewTotals implements the administrator overview read-only port over
// the account facts owned by identity.
func (m *Module) UserOverviewTotals(ctx context.Context) (api.UserOverviewTotals, error) {
	totals, err := m.deps.Admin.OverviewTotals(ctx)
	if err != nil {
		return api.UserOverviewTotals{}, classify(api.ErrUnavailable, err)
	}
	return totals, nil
}

// assertGroupExists checks the group code against the injected catalog. A nil
// catalog skips the check (the group domain is wired by assembly); a read
// failure fails closed.
func (m *Module) assertGroupExists(ctx context.Context, code string) error {
	if m.deps.Groups == nil {
		return nil
	}
	exists, err := m.deps.Groups.GroupExists(ctx, code)
	if err != nil {
		return fmt.Errorf("%w: group catalog unavailable", api.ErrUnavailable)
	}
	if !exists {
		return fmt.Errorf("%w: unknown user group %q", api.ErrInvalid, code)
	}
	return nil
}

// recordAdmin appends one administrator action to the audit ledger. The actor id
// is the resolved session behind the admin gate; a request field can never name it.
func (m *Module) recordAdmin(ctx context.Context, actorID, action string, target api.User, summary string, metadata map[string]string) error {
	entryID, err := m.deps.NewID()
	if err != nil {
		return err
	}
	entry := auditmodel.Entry{
		ID:          entryID,
		ActorUserID: actorID,
		Action:      action,
		TargetType:  auditmodel.TargetTypeIdentityUser,
		TargetID:    target.ID,
		Summary:     summary,
		Metadata:    metadata,
		CreatedAt:   m.deps.Now().UTC(),
	}
	if target.ID != "" {
		entry.SnapshotUsername = target.Username
		entry.SnapshotDisplayName = target.DisplayName
		entry.SnapshotAccount = accountSnapshot(target)
	}
	attachRequestMeta(ctx, &entry)
	return m.deps.Audit.Append(ctx, entry)
}

// recordEvent appends one identity event (login / logout / registration) to the
// audit ledger together with the request fingerprint. Identity events are
// observability: a recording failure must not fail the flow, so the append error
// is absorbed here. The failure reason lives in Entry.Reason (a first-class
// field, never a metadata key); the snapshot freezes the account the event
// concerns at append time.
func (m *Module) recordEvent(ctx context.Context, actorID, action, targetType, targetID, summary, account string, snapshot *api.User, fingerprint api.RequestFingerprint, reason string, metadata map[string]string) {
	entryID, err := m.deps.NewID()
	if err != nil {
		return
	}
	entry := auditmodel.Entry{
		ID:          entryID,
		ActorUserID: actorID,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     summary,
		Reason:      reason,
		Metadata:    eventMetadata(metadata, fingerprint),
		CreatedAt:   m.deps.Now().UTC(),
	}
	switch {
	case snapshot != nil:
		entry.SnapshotUsername = snapshot.Username
		entry.SnapshotDisplayName = snapshot.DisplayName
		entry.SnapshotAccount = accountSnapshot(*snapshot)
	case account != "":
		entry.SnapshotAccount = account
	}
	attachRequestMeta(ctx, &entry)
	_ = m.deps.Audit.Append(ctx, entry)
}

// signupHookBestEffort fires the post-registration callback after the account
// has committed. A hook failure never rolls back the registration; the hook
// owner carries its own idempotency (reference_key signup:<id>). A failed hook
// is still recorded in the audit ledger as a signup-hook failure, with the
// error in Entry.Reason and the account snapshot frozen at append time.
func (m *Module) signupHookBestEffort(ctx context.Context, user api.User) {
	if m.deps.SignupHook == nil {
		return
	}
	if err := m.deps.SignupHook.OnRegistered(ctx, user.ID); err != nil {
		m.recordEvent(ctx, user.ID, api.ActionSignupHookFailure,
			auditmodel.TargetTypeIdentityUser, user.ID, "signup post-registration hook failed",
			accountSnapshot(user), &user, api.RequestFingerprint{}, err.Error(),
			map[string]string{auditmodel.MetadataResult: auditmodel.ResultFailure})
	}
}

// validAdminRole accepts the role vocabulary the identity store can hold: the
// two administrator directory values and the plain self-registered user role.
func validAdminRole(role string) bool {
	return role == roleAdmin || role == roleMember || role == roleUser
}

// attachRequestMeta copies the request/trace id bound to the request context
// onto the audit entry. requestmeta is the single source for inbound
// correlation ids: identity never parses headers or mints an id here. A
// non-empty value already on the entry wins; an unbound context leaves both
// fields empty.
func attachRequestMeta(ctx context.Context, entry *auditmodel.Entry) {
	requestID, traceID := requestmeta.From(ctx)
	if entry.RequestID == "" {
		entry.RequestID = requestID
	}
	if entry.TraceID == "" {
		entry.TraceID = traceID
	}
}

// eventMetadata merges the event's own metadata with the non-empty request
// fingerprint fields the audit read axis filters on (ip / user_agent /
// session_ref).
func eventMetadata(base map[string]string, fingerprint api.RequestFingerprint) map[string]string {
	metadata := make(map[string]string, len(base)+3)
	for key, value := range base {
		metadata[key] = value
	}
	if ip := strings.TrimSpace(fingerprint.IP); ip != "" {
		metadata[auditmodel.MetadataIP] = ip
	}
	if userAgent := boundedFingerprint(fingerprint.UserAgent); userAgent != "" {
		metadata[auditmodel.MetadataUserAgent] = userAgent
	}
	if ref := strings.TrimSpace(fingerprint.SessionRef); ref != "" {
		metadata[auditmodel.MetadataSessionRef] = ref
	}
	return metadata
}

// boundedFingerprint trims and bounds caller-controlled request text. The cut is
// on a valid UTF-8 boundary so the metadata JSON stays clean.
func boundedFingerprint(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= maxFingerprintBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxFingerprintBytes], "")
}

// withSessionRef attaches the session an event produced or ended.
func withSessionRef(fingerprint api.RequestFingerprint, sessionID string) api.RequestFingerprint {
	fingerprint.SessionRef = strings.TrimSpace(sessionID)
	return fingerprint
}

func accountSnapshot(user api.User) string {
	if user.Email != "" {
		return user.Email
	}
	return user.Username
}

func adminDetail(user api.User, identities []api.Identity) api.AdminUserDetail {
	detail := api.AdminUserDetail{
		AdminUserSummary: api.AdminUserSummary{
			UserID:        user.ID,
			Username:      user.Username,
			Email:         user.Email,
			DisplayName:   user.DisplayName,
			Role:          user.Role,
			Status:        user.Status,
			UserGroup:     user.UserGroup,
			IsPromoter:    user.IsPromoter,
			EmailVerified: !user.EmailVerifiedAt.IsZero(),
			CreatedAt:     user.CreatedAt,
			LastLoginAt:   user.LastLoginAt,
		},
		Phone:      user.Phone,
		Identities: identities,
	}
	if len(identities) > 0 {
		detail.Provider = identities[0].Provider
	}
	if detail.Identities == nil {
		detail.Identities = []api.Identity{}
	}
	return detail
}
