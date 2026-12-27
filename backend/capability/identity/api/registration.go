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
