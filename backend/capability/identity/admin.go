package identity

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
)

// Administrator directory action names recorded in the audit ledger.
const (
	adminActionCreate  = "identity.admin.create"
	adminActionUpdate  = "identity.admin.update"
	adminActionDisable = "identity.admin.disable"
)

// Administrator role and status values the directory writes.
const (
	roleMember     = "member"
	statusDisabled = "disabled"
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
		AvatarMode:   avatarPreset,
		Role:         role,
		Status:       statusActive,
		UserGroup:    strings.TrimSpace(req.UserGroup),
		IsPromoter:   req.IsPromoter,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := m.deps.Registrar.Create(ctx, user); err != nil {
		return api.AdminUserDetail{}, classify(api.ErrConflict, err)
	}
	if err := m.recordAdmin(ctx, actorID, adminActionCreate, user.ID,
		"created account "+username, map[string]string{"role": role}); err != nil {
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
	if current.ID == actorID {
		return fmt.Errorf("%w: an administrator cannot mutate their own account here", api.ErrDenied)
	}
	if req.Role != nil {
		role := strings.TrimSpace(*req.Role)
		if !validAdminRole(role) {
			return fmt.Errorf("%w: role must be %q, %q or %q", api.ErrInvalid, roleAdmin, roleMember, roleUser)
		}
	}
	if req.Status != nil {
		status := strings.TrimSpace(*req.Status)
		if status != statusActive && status != statusDisabled {
			return fmt.Errorf("%w: status must be %q or %q", api.ErrInvalid, statusActive, statusDisabled)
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
	updated.UpdatedAt = m.deps.Now().UTC()
	if _, err := m.deps.Registrar.Update(ctx, updated, current, false); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	if err := m.recordAdmin(ctx, actorID, adminActionUpdate, updated.ID,
		"updated account "+updated.Username, map[string]string{"role": updated.Role, "status": updated.Status}); err != nil {
		return classify(api.ErrUnavailable, err)
	}
	return nil
}

// Disable suspends one account and revokes its sessions. A caller may not disable
// their own account; the last active administrator is protected by the role gate
// the directory writes through.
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
	changed, err := m.deps.Admin.ApplyStatus(ctx, current.ID, statusDisabled, m.deps.Now().UTC())
	if err != nil {
		return classify(api.ErrUnavailable, err)
	}
	if !changed {
		return fmt.Errorf("%w: account %q does not exist", api.ErrDenied, current.ID)
	}
	if err := m.recordAdmin(ctx, actorID, adminActionDisable, current.ID,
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
		changed, err := m.deps.Admin.ApplyStatus(ctx, current.ID, statusDisabled, m.deps.Now().UTC())
		if err != nil || !changed {
			result.Skipped = append(result.Skipped, userID)
			continue
		}
		result.Disabled = append(result.Disabled, current.ID)
	}
	if err := m.recordAdmin(ctx, actorID, adminActionDisable, "",
		fmt.Sprintf("bulk disabled %d account(s)", len(result.Disabled)),
		map[string]string{"disabled": fmt.Sprintf("%d", len(result.Disabled)), "skipped": fmt.Sprintf("%d", len(result.Skipped))}); err != nil {
		return api.BulkDisableResult{}, classify(api.ErrUnavailable, err)
	}
	return result, nil
}

// recordAdmin appends one administrator action to the audit ledger. The actor id
// is the resolved session behind the admin gate; a request field can never name it.
func (m *Module) recordAdmin(ctx context.Context, actorID, action, targetID, summary string, metadata map[string]string) error {
	entryID, err := m.deps.NewID()
	if err != nil {
		return err
	}
	return m.deps.Audit.Append(ctx, auditmodel.Entry{
		ID:          entryID,
		ActorUserID: actorID,
		Action:      action,
		TargetType:  "identity_user",
		TargetID:    targetID,
		Summary:     summary,
		Metadata:    metadata,
		CreatedAt:   m.deps.Now().UTC(),
	})
}

// recordEvent appends one identity event (login / logout / registration) to the
// audit ledger together with the request fingerprint (IP, User-Agent, session
// reference). Identity events are observability: a recording failure must not
// fail the authentication flow, so the append error is absorbed here.
func (m *Module) recordEvent(ctx context.Context, actorID, action, targetType, targetID, summary string, metadata map[string]string, fingerprint api.RequestFingerprint) {
	entryID, err := m.deps.NewID()
	if err != nil {
		return
	}
	_ = m.deps.Audit.Append(ctx, auditmodel.Entry{
		ID:          entryID,
		ActorUserID: actorID,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     summary,
		Metadata:    eventMetadata(metadata, fingerprint),
		CreatedAt:   m.deps.Now().UTC(),
	})
}

// validAdminRole accepts the role vocabulary the identity store can hold: the
// two administrator directory values and the plain self-registered user role.
func validAdminRole(role string) bool {
	return role == roleAdmin || role == roleMember || role == roleUser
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
		metadata["ip"] = ip
	}
	if userAgent := boundedFingerprint(fingerprint.UserAgent); userAgent != "" {
		metadata["user_agent"] = userAgent
	}
	if ref := strings.TrimSpace(fingerprint.SessionRef); ref != "" {
		metadata["session_ref"] = ref
	}
	return metadata
}

// boundedFingerprint trims and bounds caller-controlled request text. The
// cut is on a valid UTF-8 boundary so the metadata JSON stays clean.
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
	if detail.Identities == nil {
		detail.Identities = []api.Identity{}
	}
	return detail
}
