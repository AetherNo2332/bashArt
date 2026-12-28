// axis: identity.api.registration | root: RegistrationPolicy

package api

// RegistrationPolicy is the access registration facts that govern both
// self-service registration admission and the public login settings projection.
// It is supplied by the policy source injected by assembly; identity never
// hardcodes a registration or login policy fact. RequireVerification implies
// RequireEmail (a verify_email code is bound to the address); a nil policy
// source fails closed to both true.
// seam: identity/registration / 注册策略源注入事实，不出 wire
type RegistrationPolicy struct {
	RequireEmail        bool
	RequireVerification bool
	LoginMode           string
	AgreementTitle      string
	AgreementContent    string
	LinuxDOEnabled      bool
}

// RegistrationPolicy setting-key vocabulary. Identity owns these registration
// policy facts; policysettings still reads and writes the same KV rows until the
// cleanup slot migrates its catalogue, so the literal values must stay
// byte-identical to the policysettings constants (one row key, one spelling).
// KeyLinuxDOConfig ("linuxdo_oauth", the OAuth client binding) is a configuration
// fact and is not part of this registration policy set.
const (
	// KeyRequireEmailOnRegister gates whether registration requires an email
	// address.
	KeyRequireEmailOnRegister = "require_email_on_register"
	// KeyVerificationCodeEnabled gates whether the registration verification
	// code is required.
	KeyVerificationCodeEnabled = "verification_code_enabled"
	// KeyLoginMode is the self-service login mode ("password" / "code").
	KeyLoginMode = "login_mode"
	// KeyAgreementTitle is the registration agreement title shown on the login
	// page.
	KeyAgreementTitle = "agreement_title"
	// KeyAgreementContent is the registration agreement body shown on the login
	// page.
	KeyAgreementContent = "agreement_content"
	// KeyLinuxDOEnabled gates the LinuxDO federated login entry.
	KeyLinuxDOEnabled = "linuxdo_enabled"
)
