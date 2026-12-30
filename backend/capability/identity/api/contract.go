// axis: none

// Package api is the only public surface of capability/identity: principals and
// session resolution, target authorization, worker grants and the account
// workflows (local credentials, verification codes, federated login, profile and
// avatar). It declares value types and four consumer-facing contracts plus the
// ports the capability needs. It imports the standard library and foundation/
// vocabulary only: shared pure values live there so this contract surface can
// name them without an api→api import edge (G2), while the SSRF-hardened
// outbound client is the contract of HTTP egress, so a substitution cannot
// silently bypass it.
//
// This file is the orientation of the package: every capability axis lives in
// its own file, and each file answers "which axis do I own":
//
//	principal.go           authorization subject vocabulary axis
//	principalissuer.go     principal issuing axis
//	targetauthorizer.go    target authorization and control-grant axis
//	workgrantmanager.go    worker grant axis
//	grant.go               grant vocabulary axis
//	requestfingerprint.go  request evidence axis
//	authenticator.go       account workflow axis
//	user.go                account row axis
//	session.go             server-side session axis
//	identity.go            federated binding row axis
//	code.go                verification code axis
//	delivery.go            outbound delivery envelope axis
//	oauthstate.go          one-shot PKCE state axis
//	oauth.go               federated login axis
//	publicauth.go          public login projection axis
//	registration.go        registration admission policy axis
//	policy.go              rate-limit policy axis
//	admindirectory.go      administrator user directory axis
//	outbound.go            egress request axis
//	profile.go             self-service profile axis
//	avatar.go              avatar preset and upload mode axis
package api
