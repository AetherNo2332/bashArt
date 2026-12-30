package assembly

import (
	"context"
	"errors"
	"strings"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// linuxDOProviderName is the provider-table name the Linux.do login flow and
// the admin policy row share.
const linuxDOProviderName = "linuxdo"

// oauthProviderSource builds identity's per-request provider resolver. The
// static table decoded from BASHART_OAUTH_PROVIDERS_JSON keeps supplying the
// OIDC rows; a Linux.do connection saved through the admin policy is resolved
// again on every OAuth request, so an administrator's edit (client id, secret,
// endpoints, client auth method) takes effect on the next login without a
// restart and the secret never has to sit in the environment or a process-wide
// provider table.
//
//   - No linuxdo_oauth row: the static table is used unchanged (an
//     environment-configured linuxdo row keeps working until the admin saves one).
//   - A saved row replaces any static linuxdo row; the policy is the truth once
//     it exists. The returned row is still validated by identity's OAuth flow,
//     so an incomplete or non-HTTPS row disables Linux.do instead of falling
//     back to a stale environment row.
//   - A corrupt row fails closed for Linux.do only; other providers stay usable.
//   - A store failure is returned to the caller, which denies the login rather
//     than guessing with a stale table.
func oauthProviderSource(policy *policysettings.Module, static []identityapi.OAuthProvider) func(context.Context) ([]identityapi.OAuthProvider, error) {
	if policy == nil {
		return nil
	}
	return func(ctx context.Context) ([]identityapi.OAuthProvider, error) {
		connection, err := policy.LinuxDOConnection(ctx)
		switch {
		case err == nil:
			return replaceLinuxDOProvider(static, linuxDOProviderFromConnection(connection)), nil
		case errors.Is(err, policysettingsapi.ErrMissingKey):
			return append([]identityapi.OAuthProvider(nil), static...), nil
		case errors.Is(err, policysettingsapi.ErrInvalidValue):
			return withoutLinuxDOProvider(static), nil
		default:
			return nil, err
		}
	}
}

// linuxDOProviderFromConnection maps the policysettings runtime connection onto
// identity's provider DTO. The client secret is copied into the json:"-"
// field; it is only used for token endpoint authentication.
func linuxDOProviderFromConnection(connection policysettingsapi.LinuxDOConnection) identityapi.OAuthProvider {
	return identityapi.OAuthProvider{
		Name:             linuxDOProviderName,
		AuthorizeURL:     strings.TrimSpace(connection.AuthorizationURL),
		TokenURL:         strings.TrimSpace(connection.TokenURL),
		UserInfoURL:      strings.TrimSpace(connection.UserInfoURL),
		RedirectURL:      strings.TrimSpace(connection.RedirectURL),
		ClientID:         strings.TrimSpace(connection.ClientID),
		ClientSecret:     connection.ClientSecret,
		ClientAuthMethod: strings.TrimSpace(connection.ClientAuthMethod),
		Scopes:           strings.TrimSpace(connection.Scopes),
		SubjectField:     strings.TrimSpace(connection.SubjectField),
		UsernameField:    strings.TrimSpace(connection.UsernameField),
		DisplayNameField: strings.TrimSpace(connection.DisplayNameField),
		EmailField:       strings.TrimSpace(connection.EmailField),
		AvatarField:      strings.TrimSpace(connection.AvatarField),
	}
}

// replaceLinuxDOProvider drops every static row named linuxdo and appends the
// policy-resolved row.
func replaceLinuxDOProvider(static []identityapi.OAuthProvider, row identityapi.OAuthProvider) []identityapi.OAuthProvider {
	out := withoutLinuxDOProvider(static)
	return append(out, row)
}

// withoutLinuxDOProvider returns a copy of providers without any linuxdo row.
func withoutLinuxDOProvider(providers []identityapi.OAuthProvider) []identityapi.OAuthProvider {
	out := make([]identityapi.OAuthProvider, 0, len(providers))
	for _, provider := range providers {
		if strings.EqualFold(strings.TrimSpace(provider.Name), linuxDOProviderName) {
			continue
		}
		out = append(out, provider)
	}
	return out
}
