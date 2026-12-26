package assembly

import (
	"context"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/audit"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/skills"
	skillsapi "bashart/backend/capability/skills/api"
	skillsstore "bashart/backend/capability/skills/store"
	skillssurface "bashart/backend/capability/skills/surface/http"
	foundationaudit "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

var (
	_ skillsapi.SkillCatalog    = (*skills.Module)(nil)
	_ skillsapi.SkillAdmin      = (*skills.Module)(nil)
	_ skillsapi.CurationService = (*skills.Module)(nil)
	_ skillsapi.DefaultsService = (*skills.Module)(nil)
	_ skillsapi.Authorizer      = (*identity.Module)(nil)
	_ skillsapi.AuthorDirectory = (*skillsAuthorDirectory)(nil)
)

// skillsAuthorDirectory projects identity display names for skills summaries.
// It is a thin forwarding adapter: identity remains the owner of account data
// and naming policy, while skills only batches owner IDs.
type skillsAuthorDirectory struct {
	auth *identity.Module
}

func (d *skillsAuthorDirectory) DisplayNames(ctx context.Context, userIDs []string) (map[string]string, error) {
	names := make(map[string]string, len(userIDs))
	if d == nil || d.auth == nil {
		return names, nil
	}
	seen := make(map[string]struct{}, len(userIDs))
	var firstErr error
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		profile, err := d.auth.Profile(ctx, id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if name := strings.TrimSpace(profile.DisplayName); name != "" {
			names[id] = name
		}
	}
	return names, firstErr
}

type skillsClock struct{ now func() time.Time }

func (c skillsClock) Now() time.Time { return c.now() }

type skillsIDGen struct{ newID func() (string, error) }

func (g skillsIDGen) NewID() (string, error) { return g.newID() }

// wireSkills builds the skills marketplace, curation and agent defaults module
// and mounts its HTTP surface with the bounded, SSRF-guarded RemoteFetcher for
// GitHub and ZIP installs.
func wireSkills(
	handle *sqldb.DB,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
	auditModule *audit.Module,
) (*skills.Module, http.Handler, error) {
	store, err := skillsstore.New(skillsstore.Deps{DB: handle})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.skills.store", "skills store wiring failed", err)
	}
	remoteFetcher, err := newSkillsRemoteFetcher()
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.skills.remote", "skills remote fetcher wiring failed", err)
	}
	var auditSink foundationaudit.Sink
	if auditModule != nil {
		auditSink = auditModule
	}
	directory := &skillsAuthorDirectory{auth: auth}
	module, err := skills.New(skillsapi.Deps{
		Store:            store,
		Clock:            skillsClock{now: now},
		IDGen:            skillsIDGen{newID: newID},
		Audit:            auditSink,
		Authorizer:       auth,
		RemoteFetcher:    remoteFetcher,
		PackageExtractor: remoteFetcher,
		AuthorDirectory:  directory,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.skills", "skills module wiring failed", err)
	}
	handler, err := skillssurface.New(skillssurface.Deps{
		Catalog:  module,
		Admin:    module,
		Curation: module,
		Defaults: module,
		User: func(r *http.Request) (identityapi.Principal, bool) {
			principal, err := resolveSessionPrincipal(auth, r.Context(), r)
			if err != nil || strings.TrimSpace(principal.UserID) == "" {
				return identityapi.Principal{}, false
			}
			return principal, true
		},
		AdminUser: func(r *http.Request) (identityapi.Principal, error) {
			return resolveAdminPrincipal(auth, r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.skills.surface", "skills http wiring failed", err)
	}
	return module, handler, nil
}

func resolveAdminPrincipal(auth *identity.Module, ctx context.Context, r *http.Request) (identityapi.Principal, error) {
	if auth == nil {
		return identityapi.Principal{}, errclass.NewError(errclass.ClassUnauthenticated, "assembly.skills", "identity is not wired")
	}
	principal, err := resolveSessionPrincipal(auth, ctx, r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		return identityapi.Principal{}, errclass.NewError(errclass.ClassUnauthenticated, "assembly.skills", "authentication is required")
	}
	if !isAdminPrincipal(principal) {
		return identityapi.Principal{}, errclass.NewError(errclass.ClassDenied, "assembly.skills", "administrator authorization is required")
	}
	return principal, nil
}
