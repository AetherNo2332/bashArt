// axis: identity.api.action | root: ActionRegister

package api

// Audit action names owned by the identity capability. They are the closed
// vocabulary identity writes to the audit ledger; target_type / result /
// metadata keys come from foundation/audit and must not be duplicated here.
const (
	ActionRegister      = "identity.register"
	ActionLoginSuccess  = "identity.login_success"
	ActionLoginFailure  = "identity.login_failure"
	ActionOAuthLogin    = "identity.oauth_login"
	// ActionOAuthBind records an authenticated attach: a signed-in caller bound
	// another provider identity to the existing account. It is distinct from a
	// federated login (the account already existed and stayed the same).
	ActionOAuthBind     = "identity.oauth_bind"
	ActionLogout        = "identity.logout"
	// ActionAvatarPreset records a preset selection or a reset to the default
	// preset avatar. The selected preset id lives in metadata method.
	ActionAvatarPreset  = "identity.avatar_preset"
	ActionAdminCreate   = "identity.admin.create"
	ActionAdminUpdate   = "identity.admin.update"
	ActionAdminDisable  = "identity.admin.disable"
	// ActionSignupHookFailure records a committed registration whose best-effort
	// post-signup callback (affiliate bonus axis) failed. The registration itself
	// succeeded; the entry carries the hook error in Entry.Reason.
	ActionSignupHookFailure = "identity.signup_hook_failure"
)
