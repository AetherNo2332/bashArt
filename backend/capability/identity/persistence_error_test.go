package identity

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/oauth"
)

// A directory read failure must not be reported as a missing account or a bad
// credential. Missing accounts keep the uniform unauthenticated answer; every
// other failure (a closed connection, a timeout, a broken query) is unavailable.
func TestIdentity_DirectoryUnavailableIsNotUnauthenticated(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	account, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	backend.userByIDErr = errors.New("sql: connection refused")

	cases := []struct {
		name string
		call func() error
	}{
		{name: "task_principal", call: func() error {
			_, err := module.TaskPrincipal(ctx, account.UserID)
			return err
		}},
		{name: "change_password", call: func() error {
			_, err := module.ChangePassword(ctx, account.UserID, "alice-password-1", "alice-password-2")
			return err
		}},
		{name: "profile", call: func() error {
			_, err := module.Profile(ctx, account.UserID)
			return err
		}},
		{name: "update_avatar", call: func() error {
			_, err := module.UpdateAvatar(ctx, account.UserID, []byte("not-an-image"))
			return err
		}},
		{name: "select_preset", call: func() error {
			_, err := module.SelectAvatarPreset(ctx, account.UserID, "cat")
			return err
		}},
		{name: "reset_avatar", call: func() error {
			_, err := module.ResetAvatar(ctx, account.UserID)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if !errors.Is(err, api.ErrUnavailable) {
				t.Fatalf("%s with a failed directory = %v, want ErrUnavailable", tc.name, err)
			}
			if errors.Is(err, api.ErrUnauthenticated) {
				t.Fatalf("%s reported a store failure as unauthenticated: %v", tc.name, err)
			}
		})
	}
	backend.userByIDErr = nil
	if _, err := module.TaskPrincipal(ctx, "ghost-user"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account TaskPrincipal = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.Profile(ctx, "ghost-user"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account Profile = %v, want ErrUnauthenticated", err)
	}
}

// Login accepts a username, email or phone. An address-shaped login is
// normalized like the stored email, and a failed directory read is unavailable
// rather than the uniform credential refusal.
func TestIdentity_LoginNormalizesEmailAndPreservesUnavailable(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	if _, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := module.Login(ctx, "  Alice@Example.COM  ", "alice-password-1", api.RequestFingerprint{}); err != nil {
		t.Fatalf("mixed-case email login: %v", err)
	}

	backend.userByLoginErr = errors.New("sql: connection refused")
	_, err := module.Login(ctx, "alice@example.com", "alice-password-1", api.RequestFingerprint{})
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("login with failed directory = %v, want ErrUnavailable", err)
	}
	if errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("login store failure reported as unauthenticated: %v", err)
	}
	backend.userByLoginErr = nil

	if _, err := module.Login(ctx, "ghost@example.com", "whatever-password", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("unknown login = %v, want ErrUnauthenticated", err)
	}
}

// LoginWithCode canonicalizes an email target exactly like RequestCode binds
// it, and a directory failure after a successful code redemption stays
// unavailable instead of masquerading as invalid credentials.
func TestIdentity_LoginWithCodeNormalizesEmailAndPreservesUnavailable(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	account, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := module.Register(ctx, "bob", "bob@example.com", "bob-password-1", "Bob"); err != nil {
		t.Fatalf("register bob: %v", err)
	}
	if _, err := module.RequestCode(ctx, "Alice@Example.COM", "email", "login", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request login code: %v", err)
	}
	if _, err := module.RequestCode(ctx, "bob@example.com", "email", "login", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request bob login code: %v", err)
	}
	backend.userByLoginErr = errors.New("sql: connection refused")
	bobCode := codeFor(t, backend, "bob@example.com", "login")
	if _, err := module.LoginWithCode(ctx, " BOB@example.com ", "email", bobCode, api.RequestFingerprint{}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("LoginWithCode with failed directory = %v, want ErrUnavailable", err)
	} else if errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("LoginWithCode store failure reported as unauthenticated: %v", err)
	}
	backend.userByLoginErr = nil

	code := codeFor(t, backend, "alice@example.com", "login")
	session, err := module.LoginWithCode(ctx, "  ALICE@Example.com  ", "email", code, api.RequestFingerprint{})
	if err != nil {
		t.Fatalf("mixed-case LoginWithCode: %v", err)
	}
	if session.UserID != account.UserID {
		t.Fatalf("LoginWithCode session user = %q, want %q", session.UserID, account.UserID)
	}

	if _, err := module.RequestCode(ctx, "ghost@example.com", "email", "login", api.RequestFingerprint{}); err != nil {
		t.Fatalf("request code for unknown address: %v", err)
	}
	ghostCode := codeFor(t, backend, "ghost@example.com", "login")
	if _, err := module.LoginWithCode(ctx, "ghost@example.com", "email", ghostCode, api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("LoginWithCode for missing account = %v, want ErrUnauthenticated", err)
	}
}

// Registration must not turn a raw persistence failure into a 409 conflict;
// only the adapter's explicit uniqueness sentinel is a conflict.
func TestIdentity_RegisterPersistenceFailureIsUnavailable(t *testing.T) {
	ctx := context.Background()

	t.Run("first admin create failure", func(t *testing.T) {
		module, backend := newModuleForTest(t)
		backend.createAdminErr = errors.New("sql: connection refused")
		_, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("first-admin insert failure = %v, want ErrUnavailable", err)
		}
		if errors.Is(err, api.ErrConflict) {
			t.Fatalf("persistence failure reported as conflict: %v", err)
		}
	})

	t.Run("ordinary create failure", func(t *testing.T) {
		module, backend := newModuleForTest(t)
		if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		backend.createErr = errors.New("sql: connection refused")
		_, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("create failure = %v, want ErrUnavailable", err)
		}
		if errors.Is(err, api.ErrConflict) {
			t.Fatalf("persistence failure reported as conflict: %v", err)
		}
	})

	t.Run("explicit conflict sentinel stays conflict", func(t *testing.T) {
		module, backend := newModuleForTest(t)
		if _, err := module.Register(ctx, "root", "root@example.com", "root-password-1", "Root"); err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		backend.createErr = fmt.Errorf("%w: duplicate email", api.ErrConflict)
		_, err := module.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
		if !errors.Is(err, api.ErrConflict) {
			t.Fatalf("explicit conflict = %v, want ErrConflict", err)
		}
	})
}

// The federated account creation path classifies each port failure separately:
// raw persistence failures are unavailable, an explicit uniqueness conflict is
// a conflict, and a concurrent winner's binding is reused as before.
func TestIdentity_FederatedAccountPersistenceClassification(t *testing.T) {
	ctx := context.Background()
	result := oauth.Result{
		Provider: "oidc", Subject: "sub-1", Username: "newbie", Email: "New@Example.com",
		EmailVerified: true, EmailVerifiedAttested: true, AcceptedTerms: true,
	}

	t.Run("email lookup unavailable", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.userByLoginErr = errors.New("sql: connection refused")
		_, err := module.createFederatedAccount(ctx, result)
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("email lookup failure = %v, want ErrUnavailable", err)
		}
		if errors.Is(err, api.ErrConflict) {
			t.Fatalf("email lookup failure reported as conflict: %v", err)
		}
	})

	t.Run("account create unavailable", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.createErr = errors.New("sql: connection refused")
		_, err := module.createFederatedAccount(ctx, result)
		if !errors.Is(err, api.ErrUnavailable) || errors.Is(err, api.ErrConflict) {
			t.Fatalf("account create failure = %v, want ErrUnavailable only", err)
		}
	})

	t.Run("binding upsert unavailable is not conflict", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.upsertErr = errors.New("sql: connection refused")
		_, err := module.createFederatedAccount(ctx, result)
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("upsert failure = %v, want ErrUnavailable", err)
		}
		if errors.Is(err, api.ErrConflict) {
			t.Fatalf("upsert persistence failure wrapped as conflict: %v", err)
		}
	})

	t.Run("binding re-read unavailable is not conflict", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.upsertErr = errors.New("sql: connection refused")
		backend.findProviderErr = errors.New("sql: connection refused")
		_, err := module.createFederatedAccount(ctx, result)
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("post-failure lookup = %v, want ErrUnavailable", err)
		}
		if errors.Is(err, api.ErrConflict) {
			t.Fatalf("failed re-read wrapped as conflict: %v", err)
		}
	})

	t.Run("explicit conflict without a binding", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.upsertErr = fmt.Errorf("%w: identity is already bound", api.ErrConflict)
		_, err := module.createFederatedAccount(ctx, result)
		if !errors.Is(err, api.ErrConflict) {
			t.Fatalf("explicit conflict = %v, want ErrConflict", err)
		}
	})

	t.Run("concurrent winner binding reuses its account", func(t *testing.T) {
		enabled := true
		module, backend := newGatedModule(t, &enabled)
		backend.seedUser(api.User{ID: "existing-account", Username: "existing", Email: "existing@example.com", Status: "active"})
		backend.bind(api.Identity{Provider: "oidc", Subject: "sub-1", UserID: "existing-account"})
		backend.upsertErr = fmt.Errorf("%w: identity is already bound", api.ErrConflict)
		user, err := module.createFederatedAccount(ctx, result)
		if err != nil {
			t.Fatalf("concurrent binding reuse: %v", err)
		}
		if user.ID != "existing-account" {
			t.Fatalf("reused account = %q, want existing-account", user.ID)
		}
	})
}

// The control-grant owner re-read keeps missing accounts unauthenticated while
// reporting a persistence failure as unavailable.
func TestControlGrant_OwnerLookupUnavailable(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 1)
	grant := env.issue(request)
	env.backend.userByIDErr = errors.New("sql: connection refused")
	claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("control-grant owner lookup failure = %v, want ErrUnavailable", err)
	}
	if errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("control-grant store failure reported as unauthenticated: %v", err)
	}
	if !reflect.DeepEqual(claims, api.Claims{}) {
		t.Fatalf("claims leaked on unavailable owner lookup: %+v", claims)
	}
}
