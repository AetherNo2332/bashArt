// Package skill owns the skill invariant: metadata lifecycle, immutable
// versions, package file optimistic concurrency (base_version_id / revision),
// Markdown & blank install parsing, personal library states/categories and
// effective skill snapshot resolution.
package skill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/skill/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type store interface {
	CreateSkill(ctx context.Context, skill api.SkillSummary, version api.SkillVersion, files []api.SkillPackageFile, then func(tx.Tx) error) (api.SkillDetail, error)
	GetSkill(ctx context.Context, id, callerUserID string) (api.SkillDetail, bool, error)
	GetSkillSummary(ctx context.Context, id string) (api.SkillSummary, bool, error)
	UpdateSkill(ctx context.Context, skill api.SkillSummary, expectedRevision int64, then func(tx.Tx) error) (api.SkillSummary, error)
	UpdateSkillStatus(ctx context.Context, id, status string, expectedRevision int64, updatedAt time.Time, then func(tx.Tx) error) (api.SkillSummary, error)
	DeleteSkill(ctx context.Context, id string, then func(tx.Tx) error) error
	ListSkills(ctx context.Context, callerUserID string, query api.ListSkillsQuery) ([]api.SkillSummary, int64, api.SkillCounts, error)
	AdminListSkills(ctx context.Context, query api.AdminSkillQuery) ([]api.SkillSummary, int64, error)
	ReadSkillFiles(ctx context.Context, skillID, versionID string) ([]api.SkillPackageFile, error)
	SaveSkillFiles(ctx context.Context, skillID, baseVersionID string, version api.SkillVersion, files []api.SkillPackageFile, updatedAt time.Time, then func(tx.Tx) error) (api.SaveSkillFilesResult, error)
	UpsertUserState(ctx context.Context, userID, skillID string, favorite, added *bool, updatedAt time.Time) (api.UserSkillState, error)
	AssignLibraryCategory(ctx context.Context, userID, skillID, categoryID string, updatedAt time.Time) (api.UserSkillState, error)
	ListCategories(ctx context.Context, userID string) ([]api.SkillLibraryCategory, error)
	CreateCategory(ctx context.Context, cat api.SkillLibraryCategory) (api.SkillLibraryCategory, error)
	DeleteCategory(ctx context.Context, userID, id string) error
	ListEnabledDefaults(ctx context.Context, scopes []string) ([]api.AgentSkillDefault, error)
	ListAddedSkillIDs(ctx context.Context, userID string) ([]string, error)
}

type clock interface {
	Now() time.Time
}

type idGen interface {
	NewID() (string, error)
}

type authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, request identity.AccessRequest) error
}

type remoteFetcher interface {
	FetchSkill(ctx context.Context, req api.RemoteFetchRequest) (api.RemoteSkillPackage, error)
}

type packageExtractor interface {
	ExtractZIP(archive []byte, opts api.ZIPExtractOptions) (api.RemoteSkillPackage, error)
	ExtractZIPBundle(archive []byte, filename, subdir string) ([]api.ZipBundlePackage, error)
}

// authorDirectory resolves owner account ids to display names in one batch.
// It is optional: nil or a failed lookup degrades to an empty author name.
type authorDirectory interface {
	DisplayNames(ctx context.Context, userIDs []string) (map[string]string, error)
}

// Deps is the skill subpackage's complete dependency statement.
type Deps struct {
	Store           store
	Clock           clock
	IDGen           idGen
	Audit           audit.Sink
	Authorizer      authorizer
	Remote          remoteFetcher
	Extractor       packageExtractor
	AuthorDirectory authorDirectory
}

// T is the skill invariant facade. All fields are immutable after New.
type T struct {
	store     store
	clock     clock
	idGen     idGen
	audit     audit.Sink
	authz     authorizer
	remote    remoteFetcher
	extractor packageExtractor
	directory authorDirectory
}

// New validates required ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("skill: Deps.Store is required")
	case deps.Clock == nil:
		return nil, internal.Invalid("skill: Deps.Clock is required")
	case deps.IDGen == nil:
		return nil, internal.Invalid("skill: Deps.IDGen is required")
	case deps.Authorizer == nil:
		return nil, internal.Invalid("skill: Deps.Authorizer is required")
	}
	return &T{
		store:     deps.Store,
		clock:     deps.Clock,
		idGen:     deps.IDGen,
		audit:     deps.Audit,
		authz:     deps.Authorizer,
		remote:    deps.Remote,
		extractor: deps.Extractor,
		directory: deps.AuthorDirectory,
	}, nil
}

// List returns one user catalog page with filter-independent scope counts.
func (t *T) List(ctx context.Context, principal identity.Principal, query api.ListSkillsQuery) (api.SkillListPage, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, ""); err != nil {
		return api.SkillListPage{}, err
	}
	scope, err := internal.NormalizeQueryScope(query.Scope)
	if err != nil {
		return api.SkillListPage{}, err
	}
	page, pageSize := internal.NormalizePagination(query.Page, query.PageSize)
	items, total, counts, err := t.store.ListSkills(ctx, principal.UserID, api.ListSkillsQuery{
		Scope:      scope,
		Keyword:    strings.TrimSpace(query.Keyword),
		CategoryID: strings.TrimSpace(query.CategoryID),
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		return api.SkillListPage{}, mapStoreErr(err)
	}
	if items == nil {
		items = []api.SkillSummary{}
	}
	t.fillListAuthorNames(ctx, items)
	return api.SkillListPage{
		Items:    items,
		Counts:   counts,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// Get returns one skill visible to principal.
func (t *T) Get(ctx context.Context, principal identity.Principal, id string) (api.SkillDetail, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, id); err != nil {
		return api.SkillDetail{}, err
	}
	detail, ok, err := t.store.GetSkill(ctx, strings.TrimSpace(id), principal.UserID)
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	if !ok || !internal.IsVisibleToCaller(detail.SkillSummary, principal.UserID) {
		return api.SkillDetail{}, api.ErrNotFound
	}
	normalizeDetailSlices(&detail)
	t.fillAuthorNames(ctx, []*api.SkillSummary{&detail.SkillSummary})
	return detail, nil
}

// Create creates a skill together with its initial version and files.
func (t *T) Create(ctx context.Context, principal identity.Principal, in api.CreateSkillInput) (api.SkillDetail, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, ""); err != nil {
		return api.SkillDetail{}, err
	}
	scope, err := internal.ValidateSkillScope(in.Scope)
	if err != nil {
		return api.SkillDetail{}, err
	}
	if scope != api.SkillScopeUser {
		if err := t.authorizeAdmin(ctx, principal, ""); err != nil {
			return api.SkillDetail{}, err
		}
	}
	status, err := internal.ValidateSkillStatus(in.Status)
	if err != nil {
		return api.SkillDetail{}, err
	}
	if status == api.StatusPublished && scope != api.SkillScopeUser {
		if err := t.authorizeAdmin(ctx, principal, ""); err != nil {
			return api.SkillDetail{}, err
		}
	}
	name, err := internal.ValidateName(in.Name)
	if err != nil {
		return api.SkillDetail{}, err
	}
	summary, err := internal.ValidateSummary(in.Summary)
	if err != nil {
		return api.SkillDetail{}, err
	}
	tags, err := internal.NormalizeTags(in.Tags)
	if err != nil {
		return api.SkillDetail{}, err
	}
	filesIn := in.Files
	if len(filesIn) == 0 {
		filesIn = []api.SkillFileInput{{
			Path:     internal.PrimaryEntryFile,
			Content:  internal.BlankMarkdown(name, summary),
			MimeType: internal.MarkdownMimeType,
		}}
	}
	return t.createWithFiles(ctx, principal, scope, status, in.Slug, name, summary, tags, in.IconResourceID, in.CategoryID, in.VersionLabel, filesIn, "skills.create")
}

// Install creates a skill from markdown, blank starter, or a wired remote fetcher.
func (t *T) Install(ctx context.Context, principal identity.Principal, in api.InstallSkillInput) (api.SkillDetail, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, ""); err != nil {
		return api.SkillDetail{}, err
	}
	source := strings.TrimSpace(strings.ToLower(in.Source))
	var (
		name         = in.Name
		summary      = in.Summary
		slug         = in.Slug
		versionLabel string
		tags         = in.Tags
		filesIn      = in.Files
	)
	switch source {
	case api.InstallSourceMarkdown:
		parsed, err := internal.ParseMarkdownSkill(in.Content)
		if err != nil {
			return api.SkillDetail{}, err
		}
		if strings.TrimSpace(name) == "" {
			name = parsed.Name
		}
		if strings.TrimSpace(summary) == "" {
			summary = parsed.Summary
		}
		if strings.TrimSpace(slug) == "" {
			slug = parsed.Slug
		}
		if len(tags) == 0 {
			tags = parsed.Tags
		}
		versionLabel = parsed.VersionLabel
		if len(filesIn) == 0 {
			filesIn = []api.SkillFileInput{{
				Path:     internal.PrimaryEntryFile,
				Content:  parsed.Content,
				MimeType: internal.MarkdownMimeType,
			}}
		}
	case api.InstallSourceBlank:
		validName, err := internal.ValidateName(name)
		if err != nil {
			return api.SkillDetail{}, err
		}
		validSummary, err := internal.ValidateSummary(summary)
		if err != nil {
			return api.SkillDetail{}, err
		}
		name, summary = validName, validSummary
		if len(filesIn) == 0 {
			filesIn = []api.SkillFileInput{{
				Path:     internal.PrimaryEntryFile,
				Content:  internal.BlankMarkdown(name, summary),
				MimeType: internal.MarkdownMimeType,
			}}
		}
	case api.InstallSourceGitHub, api.InstallSourceZIP:
		if t.remote == nil {
			return api.SkillDetail{}, fmt.Errorf("%w: %s install requires a configured RemoteFetcher", api.ErrUnsupported, source)
		}
		if strings.TrimSpace(in.URL) == "" {
			return api.SkillDetail{}, internal.Invalid("url is required for %s install", source)
		}
		pkg, err := t.remote.FetchSkill(ctx, api.RemoteFetchRequest{
			Source: source,
			URL:    strings.TrimSpace(in.URL),
			Ref:    strings.TrimSpace(in.Ref),
			Path:   strings.TrimSpace(in.Path),
		})
		if err != nil {
			if errors.Is(err, api.ErrUnsupported) || errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
				return api.SkillDetail{}, err
			}
			return api.SkillDetail{}, fmt.Errorf("%w: remote fetch failed: %v", api.ErrStoreUnavailable, err)
		}
		if strings.TrimSpace(name) == "" {
			name = pkg.Name
		}
		if strings.TrimSpace(summary) == "" {
			summary = pkg.Summary
		}
		if strings.TrimSpace(slug) == "" {
			slug = pkg.Slug
		}
		if len(tags) == 0 {
			tags = pkg.Tags
		}
		versionLabel = pkg.VersionLabel
		filesIn = pkg.Files
	default:
		return api.SkillDetail{}, internal.Invalid("unsupported install source %q", in.Source)
	}

	validName, err := internal.ValidateName(name)
	if err != nil {
		return api.SkillDetail{}, err
	}
	validSummary, err := internal.ValidateSummary(summary)
	if err != nil {
		return api.SkillDetail{}, err
	}
	normTags, err := internal.NormalizeTags(tags)
	if err != nil {
		return api.SkillDetail{}, err
	}
	detail, err := t.createWithFiles(ctx, principal, api.SkillScopeUser, api.StatusDraft, slug, validName, validSummary, normTags, in.IconResourceID, in.CategoryID, versionLabel, filesIn, "skills.install")
	if err != nil {
		return api.SkillDetail{}, err
	}
	return t.markInstalledByOwner(ctx, principal, detail)
}

// InstallZip creates a user skill from an uploaded local ZIP archive using the
// injected PackageExtractor.
func (t *T) InstallZip(ctx context.Context, principal identity.Principal, in api.InstallSkillZipInput) (api.SkillDetail, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, ""); err != nil {
		return api.SkillDetail{}, err
	}
	if t.extractor == nil {
		return api.SkillDetail{}, fmt.Errorf("%w: zip upload install requires a configured PackageExtractor", api.ErrUnsupported)
	}
	if len(in.Archive) == 0 {
		return api.SkillDetail{}, internal.Invalid("zip archive is required")
	}
	if int64(len(in.Archive)) > api.MaxUploadedZipBytes {
		return api.SkillDetail{}, internal.Invalid("zip archive exceeds %d bytes", api.MaxUploadedZipBytes)
	}
	pkg, err := t.extractor.ExtractZIP(in.Archive, api.ZIPExtractOptions{
		Filename:   strings.TrimSpace(in.Filename),
		Subdir:     strings.TrimSpace(in.Path),
		Collection: in.Collection,
	})
	if err != nil {
		if errors.Is(err, api.ErrUnsupported) || errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
			return api.SkillDetail{}, err
		}
		return api.SkillDetail{}, fmt.Errorf("%w: zip extract failed: %v", api.ErrInvalidRequest, err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = pkg.Name
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		summary = pkg.Summary
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = pkg.Slug
	}
	tags := in.Tags
	if len(tags) == 0 {
		tags = pkg.Tags
	}
	validName, err := internal.ValidateName(name)
	if err != nil {
		return api.SkillDetail{}, err
	}
	validSummary, err := internal.ValidateSummary(summary)
	if err != nil {
		return api.SkillDetail{}, err
	}
	normTags, err := internal.NormalizeTags(tags)
	if err != nil {
		return api.SkillDetail{}, err
	}
	detail, err := t.createWithFiles(ctx, principal, api.SkillScopeUser, api.StatusDraft, slug, validName, validSummary, normTags, "", in.CategoryID, pkg.VersionLabel, pkg.Files, "skills.install.zip")
	if err != nil {
		return api.SkillDetail{}, err
	}
	return t.markInstalledByOwner(ctx, principal, detail)
}

// InspectZipBundle discovers the skill roots of an uploaded ZIP archive and
// reports one preview row per candidate root. Archive-level structural or
// security failures reject the whole request; a per-skill limit or validation
// failure only marks that candidate invalid so its siblings stay installable.
func (t *T) InspectZipBundle(ctx context.Context, principal identity.Principal, in api.InspectSkillZipBundleInput) (api.SkillZipBundlePreview, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, ""); err != nil {
		return api.SkillZipBundlePreview{}, err
	}
	pkgs, err := t.extractZipBundle(in.Archive, in.Filename, in.Path)
	if err != nil {
		return api.SkillZipBundlePreview{}, err
	}
	items := make([]api.SkillZipBundleItem, 0, len(pkgs))
	for _, pkg := range pkgs {
		items = append(items, bundlePreviewItem(pkg))
	}
	return api.SkillZipBundlePreview{Items: items}, nil
}

// InstallZipBundle installs the selected skill roots of one uploaded ZIP
// archive. Each selected root is created through its own atomic store
// transaction; one root's failure is reported on its result item and never
// rolls back another root that already succeeded.
func (t *T) InstallZipBundle(ctx context.Context, principal identity.Principal, in api.InstallSkillZipBundleInput) (api.InstallSkillZipBundleResult, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, ""); err != nil {
		return api.InstallSkillZipBundleResult{}, err
	}
	selected := make([]string, 0, len(in.Paths))
	hasPath := false
	for _, raw := range in.Paths {
		p := strings.TrimSpace(raw)
		selected = append(selected, p)
		if p != "" {
			hasPath = true
		}
	}
	if len(selected) == 0 || !hasPath {
		return api.InstallSkillZipBundleResult{}, internal.Invalid("at least one skill path is required")
	}
	inputTags := in.Tags
	if len(inputTags) > 0 {
		normTags, err := internal.NormalizeTags(inputTags)
		if err != nil {
			return api.InstallSkillZipBundleResult{}, err
		}
		inputTags = normTags
	}
	pkgs, err := t.extractZipBundle(in.Archive, in.Filename, in.Path)
	if err != nil {
		return api.InstallSkillZipBundleResult{}, err
	}
	byPath := make(map[string]api.ZipBundlePackage, len(pkgs))
	for _, pkg := range pkgs {
		byPath[pkg.Path] = pkg
	}
	categoryID := strings.TrimSpace(in.CategoryID)
	result := api.InstallSkillZipBundleResult{Items: make([]api.SkillZipBundleInstallItem, 0, len(selected))}
	seen := make(map[string]bool, len(selected))
	for _, rawPath := range selected {
		item := api.SkillZipBundleInstallItem{SkillZipBundleItem: api.SkillZipBundleItem{Path: rawPath}}
		switch {
		case rawPath == "":
			item.Error = "skill path is required"
		case !validBundleRootPath(rawPath):
			item.Error = fmt.Sprintf("invalid skill path %q", rawPath)
		case seen[rawPath]:
			if pkg, ok := byPath[rawPath]; ok {
				item.SkillZipBundleItem = bundlePreviewItem(pkg)
			}
			item.Error = fmt.Sprintf("duplicate selected path %q", rawPath)
		default:
			seen[rawPath] = true
			pkg, ok := byPath[rawPath]
			if !ok {
				item.Error = fmt.Sprintf("unknown skill path %q", rawPath)
				break
			}
			item.SkillZipBundleItem = bundlePreviewItem(pkg)
			if !item.Valid {
				if item.Error == "" {
					item.Error = "skill root is invalid"
				}
				break
			}
			tags := inputTags
			if len(in.Tags) == 0 {
				tags = pkg.Package.Tags
			}
			detail, installErr := t.createWithFiles(
				ctx, principal, api.SkillScopeUser, api.StatusDraft,
				pkg.Package.Slug, item.Name, item.Summary, tags,
				"", categoryID, pkg.Package.VersionLabel, pkg.Package.Files,
				"skills.install.zip.bundle",
			)
			if installErr != nil {
				item.Error = installErr.Error()
				break
			}
			detail, installErr = t.markInstalledByOwner(ctx, principal, detail)
			if installErr != nil {
				item.Error = installErr.Error()
				break
			}
			item.Success = true
			item.SkillID = detail.ID
		}
		if item.Success {
			result.Succeeded++
		} else {
			result.Failed++
		}
		result.Items = append(result.Items, item)
	}
	return result, nil
}

// extractZipBundle runs the shared upload gates and package extraction for
// both bundle preview and bundle install. The extractor reports per-root
// problems inside each ZipBundlePackage.Error; only archive-level failures
// come back as an error here.
func (t *T) extractZipBundle(archive []byte, filename, subdir string) ([]api.ZipBundlePackage, error) {
	if t.extractor == nil {
		return nil, fmt.Errorf("%w: zip bundle install requires a configured PackageExtractor", api.ErrUnsupported)
	}
	if len(archive) == 0 {
		return nil, internal.Invalid("zip archive is required")
	}
	if int64(len(archive)) > api.MaxUploadedZipBytes {
		return nil, internal.Invalid("zip archive exceeds %d bytes", api.MaxUploadedZipBytes)
	}
	pkgs, err := t.extractor.ExtractZIPBundle(archive, strings.TrimSpace(filename), strings.TrimSpace(subdir))
	if err != nil {
		if errors.Is(err, api.ErrUnsupported) || errors.Is(err, api.ErrInvalidRequest) || errors.Is(err, api.ErrNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: zip extract failed: %v", api.ErrInvalidRequest, err)
	}
	if len(pkgs) == 0 {
		return nil, internal.Invalid("zip archive contains no skill roots")
	}
	return pkgs, nil
}

// bundlePreviewItem projects one parsed skill root onto its preview row. A
// root is valid only when the extractor reported no package-level problem and
// the package passes the same metadata, slug and file rules used by create.
func bundlePreviewItem(pkg api.ZipBundlePackage) api.SkillZipBundleItem {
	item := api.SkillZipBundleItem{
		Path:       pkg.Path,
		Name:       pkg.Package.Name,
		Slug:       strings.TrimSpace(pkg.Package.Slug),
		Summary:    pkg.Package.Summary,
		FileCount:  len(pkg.Package.Files),
		TotalBytes: filesTotalBytes(pkg.Package.Files),
	}
	if pkg.Error != "" {
		item.Error = pkg.Error
		return item
	}
	name, summary, err := validateBundlePackage(pkg.Package)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Name = name
	item.Summary = summary
	item.Valid = true
	return item
}

// validateBundlePackage applies the single-skill create rules to one bundle
// root so the preview's Valid flag matches what install would accept.
func validateBundlePackage(pkg api.RemoteSkillPackage) (string, string, error) {
	name, err := internal.ValidateName(pkg.Name)
	if err != nil {
		return "", "", err
	}
	summary, err := internal.ValidateSummary(pkg.Summary)
	if err != nil {
		return "", "", err
	}
	if _, err := internal.NormalizeTags(pkg.Tags); err != nil {
		return "", "", err
	}
	if _, err := internal.NormalizeSlug(pkg.Slug, name, "bundle"); err != nil {
		return "", "", err
	}
	if _, _, err := internal.ValidateFiles(pkg.Files); err != nil {
		return "", "", err
	}
	return name, summary, nil
}

func filesTotalBytes(files []api.SkillFileInput) int64 {
	var total int64
	for _, f := range files {
		total += int64(len(f.Content))
	}
	return total
}

// validBundleRootPath accepts "." (the archive root) or a clean relative POSIX
// directory path. Anything else is a failed selection item, not an install.
func validBundleRootPath(p string) bool {
	if p == "." {
		return true
	}
	if len(p) >= 2 && p[1] == ':' {
		return false
	}
	clean, err := internal.SanitizeFilePath(p)
	return err == nil && clean == p
}

// Update updates metadata for a skill owned by principal.
func (t *T) Update(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillInput) (api.SkillDetail, error) {
	if in.ExpectedRevision < 0 {
		return api.SkillDetail{}, internal.Invalid("expected_revision must not be negative")
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillDetail{}, api.ErrNotFound
	}
	if err := t.authorizeOwner(ctx, principal, existing.OwnerUserID, existing.ID); err != nil {
		return api.SkillDetail{}, err
	}
	return t.applyMetadataUpdate(ctx, principal, existing, in, "skills.update")
}

// UpdateMyStatus lets an owner unpublish or publish their own user-scoped
// skill. Owner transitions are limited to draft <-> published; disabling and
// re-enabling a disabled skill remain administrator decisions.
func (t *T) UpdateMyStatus(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillStatusInput) (api.SkillSummary, error) {
	status, err := validateStatusInput(in)
	if err != nil {
		return api.SkillSummary{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SkillSummary{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	if err := t.authorizeOwner(ctx, principal, existing.OwnerUserID, existing.ID); err != nil {
		return api.SkillSummary{}, err
	}
	return t.applyStatusTransition(ctx, principal, existing, status, in.ExpectedRevision, true, "skills.status")
}

// Delete removes a skill owned by principal.
func (t *T) Delete(ctx context.Context, principal identity.Principal, id string) error {
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapStoreErr(err)
	}
	if !ok {
		return api.ErrNotFound
	}
	if err := t.authorizeOwner(ctx, principal, existing.OwnerUserID, existing.ID); err != nil {
		return err
	}
	then := t.auditFn(ctx, principal.UserID, "skills.delete", existing.ID, "delete skill")
	return mapStoreErr(t.store.DeleteSkill(ctx, existing.ID, then))
}

// MarkFavorite updates the caller's favorite flag for a visible skill.
func (t *T) MarkFavorite(ctx context.Context, principal identity.Principal, id string, favorite bool) (api.UserSkillState, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, id); err != nil {
		return api.UserSkillState{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.UserSkillState{}, mapStoreErr(err)
	}
	if !ok || !internal.IsVisibleToCaller(existing, principal.UserID) {
		return api.UserSkillState{}, api.ErrNotFound
	}
	state, err := t.store.UpsertUserState(ctx, principal.UserID, existing.ID, &favorite, nil, t.nowUTC())
	return state, mapStoreErr(err)
}

// MarkAdded updates the caller's added flag for a visible skill.
func (t *T) MarkAdded(ctx context.Context, principal identity.Principal, id string, added bool) (api.UserSkillState, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, id); err != nil {
		return api.UserSkillState{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.UserSkillState{}, mapStoreErr(err)
	}
	if !ok || !internal.IsVisibleToCaller(existing, principal.UserID) {
		return api.UserSkillState{}, api.ErrNotFound
	}
	state, err := t.store.UpsertUserState(ctx, principal.UserID, existing.ID, nil, &added, t.nowUTC())
	return state, mapStoreErr(err)
}

// ListCategories returns the caller's personal library categories.
func (t *T) ListCategories(ctx context.Context, principal identity.Principal) ([]api.SkillLibraryCategory, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, ""); err != nil {
		return nil, err
	}
	cats, err := t.store.ListCategories(ctx, principal.UserID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if cats == nil {
		cats = []api.SkillLibraryCategory{}
	}
	return cats, nil
}

// AssignLibraryCategory assigns the caller's personal library category for one
// visible skill; an empty categoryID clears it. The skill must be visible to
// the caller (same rule as favorite/added) and the category must belong to the
// caller (checked atomically by the store).
func (t *T) AssignLibraryCategory(ctx context.Context, principal identity.Principal, id string, categoryID string) (api.UserSkillState, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, id); err != nil {
		return api.UserSkillState{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.UserSkillState{}, mapStoreErr(err)
	}
	if !ok || !internal.IsVisibleToCaller(existing, principal.UserID) {
		return api.UserSkillState{}, api.ErrNotFound
	}
	state, err := t.store.AssignLibraryCategory(ctx, principal.UserID, existing.ID, strings.TrimSpace(categoryID), t.nowUTC())
	return state, mapStoreErr(err)
}

// CreateCategory adds one personal library category owned by principal.
func (t *T) CreateCategory(ctx context.Context, principal identity.Principal, in api.CreateCategoryInput) (api.SkillLibraryCategory, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, ""); err != nil {
		return api.SkillLibraryCategory{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return api.SkillLibraryCategory{}, internal.Invalid("category name is required")
	}
	if len([]rune(name)) > internal.MaxNameLength {
		return api.SkillLibraryCategory{}, internal.Invalid("category name exceeds %d characters", internal.MaxNameLength)
	}
	catID, err := t.idGen.NewID()
	if err != nil {
		return api.SkillLibraryCategory{}, err
	}
	now := t.nowUTC()
	created, err := t.store.CreateCategory(ctx, api.SkillLibraryCategory{
		ID:        catID,
		UserID:    principal.UserID,
		Name:      name,
		SortOrder: in.SortOrder,
		CreatedAt: now,
		UpdatedAt: now,
	})
	return created, mapStoreErr(err)
}

// DeleteCategory removes a personal library category owned by principal.
func (t *T) DeleteCategory(ctx context.Context, principal identity.Principal, id string) error {
	if err := t.authorizeSelf(ctx, principal, identity.CapWrite, id); err != nil {
		return err
	}
	catID := strings.TrimSpace(id)
	if catID == "" {
		return internal.Invalid("category id is required")
	}
	return mapStoreErr(t.store.DeleteCategory(ctx, principal.UserID, catID))
}

// ReadFiles returns the current version and files for a visible skill.
func (t *T) ReadFiles(ctx context.Context, principal identity.Principal, id string) (api.SaveSkillFilesResult, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, id); err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if !ok || !internal.IsVisibleToCaller(existing, principal.UserID) {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	return t.readFilesResult(ctx, existing)
}

// ReadVersionFiles returns the immutable file snapshot of one historical skill
// version. Owners, administrators and callers who can see a published public
// skill may read it; a non-visible draft is reported as not found. The version
// must belong to the skill, and nothing is written by this read.
func (t *T) ReadVersionFiles(ctx context.Context, principal identity.Principal, skillID, versionID string) (api.SaveSkillFilesResult, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, skillID); err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	id := strings.TrimSpace(skillID)
	detail, ok, err := t.store.GetSkill(ctx, id, principal.UserID)
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if !ok {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	if !internal.IsVisibleToCaller(detail.SkillSummary, principal.UserID) {
		// Administrators may read history for any skill, including drafts.
		// Everyone else gets the same not-found answer as a non-visible skill.
		if err := t.authorizeAdmin(ctx, principal, id); err != nil {
			return api.SaveSkillFilesResult{}, api.ErrNotFound
		}
	}
	version, found := findSkillVersion(detail.Versions, strings.TrimSpace(versionID))
	if !found {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	files, err := t.store.ReadSkillFiles(ctx, detail.ID, version.ID)
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if files == nil {
		files = []api.SkillPackageFile{}
	}
	var totalBytes int64
	for _, f := range files {
		totalBytes += int64(len(f.Content))
	}
	return api.SaveSkillFilesResult{
		SkillID:      detail.ID,
		VersionID:    version.ID,
		VersionLabel: version.VersionLabel,
		Revision:     detail.Revision,
		FileCount:    len(files),
		TotalBytes:   totalBytes,
		Files:        files,
	}, nil
}

// SaveFiles creates a new package version guarded by base_version_id CAS (owner only).
func (t *T) SaveFiles(ctx context.Context, principal identity.Principal, id string, in api.SaveSkillFilesInput) (api.SaveSkillFilesResult, error) {
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if !ok {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	if err := t.authorizeOwner(ctx, principal, existing.OwnerUserID, existing.ID); err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	return t.saveFilesVersion(ctx, principal, existing, in, "skills.files.save")
}

// Resolve computes the effective enabled skills with primary instruction text
// for Agent runtime snapshot injection.
func (t *T) Resolve(ctx context.Context, principal identity.Principal, scope string) (api.ResolvedSkillsSnapshot, error) {
	if err := t.authorizeSelf(ctx, principal, identity.CapRead, ""); err != nil {
		return api.ResolvedSkillsSnapshot{}, err
	}
	normScope, err := internal.NormalizeResolveScope(scope)
	if err != nil {
		return api.ResolvedSkillsSnapshot{}, err
	}
	scopes := []string{api.DefaultScopeGlobal}
	if normScope != api.DefaultScopeGlobal {
		scopes = append(scopes, normScope)
	}
	defaults, err := t.store.ListEnabledDefaults(ctx, scopes)
	if err != nil {
		return api.ResolvedSkillsSnapshot{}, mapStoreErr(err)
	}
	// Later scope overrides earlier scope for the same skill_id.
	type candidate struct {
		skillID   string
		versionID string
		source    string
		sortOrder int
	}
	order := make([]string, 0, len(defaults))
	byID := make(map[string]candidate, len(defaults))
	for _, s := range scopes {
		for _, d := range defaults {
			if d.Scope != s || !d.Enabled {
				continue
			}
			if _, exists := byID[d.SkillID]; !exists {
				order = append(order, d.SkillID)
			}
			byID[d.SkillID] = candidate{
				skillID:   d.SkillID,
				versionID: d.VersionID,
				source:    api.ResolvedSourceDefault,
				sortOrder: d.SortOrder,
			}
		}
	}
	addedIDs, err := t.store.ListAddedSkillIDs(ctx, principal.UserID)
	if err != nil {
		return api.ResolvedSkillsSnapshot{}, mapStoreErr(err)
	}
	for i, skillID := range addedIDs {
		if _, exists := byID[skillID]; exists {
			continue
		}
		order = append(order, skillID)
		byID[skillID] = candidate{
			skillID:   skillID,
			source:    api.ResolvedSourceUser,
			sortOrder: 10000 + i,
		}
	}

	items := make([]api.ResolvedSkill, 0, len(order))
	var totalBytes, totalTokens int64
	for _, skillID := range order {
		cand := byID[skillID]
		summary, ok, err := t.store.GetSkillSummary(ctx, skillID)
		if err != nil {
			return api.ResolvedSkillsSnapshot{}, mapStoreErr(err)
		}
		if !ok || !internal.IsResolvableForCaller(summary, principal.UserID, cand.source) {
			continue
		}
		versionID := strings.TrimSpace(cand.versionID)
		if versionID == "" {
			versionID = summary.CurrentVersionID
		}
		files, err := t.store.ReadSkillFiles(ctx, summary.ID, versionID)
		if err != nil {
			return api.ResolvedSkillsSnapshot{}, mapStoreErr(err)
		}
		if len(files) == 0 && versionID != summary.CurrentVersionID {
			versionID = summary.CurrentVersionID
			files, err = t.store.ReadSkillFiles(ctx, summary.ID, versionID)
			if err != nil {
				return api.ResolvedSkillsSnapshot{}, mapStoreErr(err)
			}
		}
		entryPath, instructions := internal.PickEntryFile(files)
		nBytes := int64(len(instructions))
		tokens := internal.EstimateTokens(nBytes)
		totalBytes += nBytes
		totalTokens += tokens
		items = append(items, api.ResolvedSkill{
			SkillID:         summary.ID,
			Slug:            summary.Slug,
			Name:            summary.Name,
			Summary:         summary.Summary,
			CategoryID:      summary.CategoryID,
			Scope:           summary.Scope,
			Source:          cand.source,
			VersionID:       versionID,
			VersionLabel:    summary.VersionLabel,
			EntryPath:       entryPath,
			Instructions:    instructions,
			Files:           internal.ReadableTextFilePaths(files),
			Bytes:           nBytes,
			EstimatedTokens: tokens,
			SortOrder:       cand.sortOrder,
		})
	}
	return api.ResolvedSkillsSnapshot{
		Scope:           normScope,
		Items:           items,
		TotalBytes:      totalBytes,
		EstimatedTokens: totalTokens,
	}, nil
}

// ---------------------------------------------------------------------------
// Admin operations
// ---------------------------------------------------------------------------

// AdminList returns one unfiltered-by-owner page of skills.
func (t *T) AdminList(ctx context.Context, principal identity.Principal, query api.AdminSkillQuery) (api.AdminSkillPage, error) {
	if err := t.authorizeAdmin(ctx, principal, ""); err != nil {
		return api.AdminSkillPage{}, err
	}
	page, pageSize := internal.NormalizePagination(query.Page, query.PageSize)
	items, total, err := t.store.AdminListSkills(ctx, api.AdminSkillQuery{
		Keyword:  strings.TrimSpace(query.Keyword),
		Status:   strings.TrimSpace(query.Status),
		Scope:    strings.TrimSpace(query.Scope),
		Tag:      strings.TrimSpace(query.Tag),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return api.AdminSkillPage{}, mapStoreErr(err)
	}
	if items == nil {
		items = []api.SkillSummary{}
	}
	t.fillListAuthorNames(ctx, items)
	return api.AdminSkillPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminGet returns full detail for any skill.
func (t *T) AdminGet(ctx context.Context, principal identity.Principal, id string) (api.SkillDetail, error) {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return api.SkillDetail{}, err
	}
	detail, ok, err := t.store.GetSkill(ctx, strings.TrimSpace(id), principal.UserID)
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillDetail{}, api.ErrNotFound
	}
	normalizeDetailSlices(&detail)
	t.fillAuthorNames(ctx, []*api.SkillSummary{&detail.SkillSummary})
	return detail, nil
}

// AdminUpdate updates metadata for any skill (admin only).
func (t *T) AdminUpdate(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillInput) (api.SkillDetail, error) {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return api.SkillDetail{}, err
	}
	if in.ExpectedRevision < 0 {
		return api.SkillDetail{}, internal.Invalid("expected_revision must not be negative")
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillDetail{}, api.ErrNotFound
	}
	return t.applyMetadataUpdate(ctx, principal, existing, in, "skills.admin.update")
}

// AdminUpdateStatus transitions a skill's lifecycle status (admin only).
func (t *T) AdminUpdateStatus(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillStatusInput) (api.SkillSummary, error) {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return api.SkillSummary{}, err
	}
	status, err := validateStatusInput(in)
	if err != nil {
		return api.SkillSummary{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SkillSummary{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillSummary{}, api.ErrNotFound
	}
	return t.applyStatusTransition(ctx, principal, existing, status, in.ExpectedRevision, false, "skills.admin.status")
}

// AdminDelete deletes any skill (admin only).
func (t *T) AdminDelete(ctx context.Context, principal identity.Principal, id string) error {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return mapStoreErr(err)
	}
	if !ok {
		return api.ErrNotFound
	}
	then := t.auditFn(ctx, principal.UserID, "skills.admin.delete", existing.ID, "admin delete skill")
	return mapStoreErr(t.store.DeleteSkill(ctx, existing.ID, then))
}

// AdminReadFiles returns the current files for any skill (admin only).
func (t *T) AdminReadFiles(ctx context.Context, principal identity.Principal, id string) (api.SaveSkillFilesResult, error) {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if !ok {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	return t.readFilesResult(ctx, existing)
}

// AdminSaveFiles saves a new version guarded by base_version_id CAS (admin only).
func (t *T) AdminSaveFiles(ctx context.Context, principal identity.Principal, id string, in api.SaveSkillFilesInput) (api.SaveSkillFilesResult, error) {
	if err := t.authorizeAdmin(ctx, principal, id); err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	existing, ok, err := t.store.GetSkillSummary(ctx, strings.TrimSpace(id))
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if !ok {
		return api.SaveSkillFilesResult{}, api.ErrNotFound
	}
	return t.saveFilesVersion(ctx, principal, existing, in, "skills.admin.files.save")
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// validateStatusInput is the shared payload validation for every skill status
// write on both the admin and owner axes.
func validateStatusInput(in api.UpdateSkillStatusInput) (string, error) {
	if in.ExpectedRevision < 0 {
		return "", internal.Invalid("expected_revision must not be negative")
	}
	return internal.ValidateSkillStatus(in.Status)
}

// applyStatusTransition performs the shared status write for both axes:
// expected_revision CAS (0 means the current revision), the audited store
// transition, and author-name projection. ownerAxis adds the owner-only
// narrowing to draft <-> published on user-scoped skills.
func (t *T) applyStatusTransition(
	ctx context.Context,
	principal identity.Principal,
	existing api.SkillSummary,
	targetStatus string,
	expectedRevision int64,
	ownerAxis bool,
	auditAction string,
) (api.SkillSummary, error) {
	if ownerAxis {
		if err := internal.ValidateOwnerStatusTransition(existing, targetStatus); err != nil {
			return api.SkillSummary{}, err
		}
	}
	expected := expectedRevision
	if expected == 0 {
		expected = existing.Revision
	} else if existing.Revision != expected {
		return api.SkillSummary{}, api.ErrRevisionConflict
	}
	then := t.auditFn(ctx, principal.UserID, auditAction, existing.ID, "update skill status to "+targetStatus)
	updated, err := t.store.UpdateSkillStatus(ctx, existing.ID, targetStatus, expected, t.nowUTC(), then)
	if err != nil {
		return api.SkillSummary{}, mapStoreErr(err)
	}
	t.fillAuthorNames(ctx, []*api.SkillSummary{&updated})
	return updated, nil
}

// fillListAuthorNames resolves display names for a whole page in one batch.
func (t *T) fillListAuthorNames(ctx context.Context, items []api.SkillSummary) {
	if t.directory == nil || len(items) == 0 {
		return
	}
	ptrs := make([]*api.SkillSummary, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	t.fillAuthorNames(ctx, ptrs)
}

// fillAuthorNames resolves display names for the unique non-empty owner ids in
// one directory batch and projects them onto summaries. The directory is
// optional: a nil port, a failed lookup or a partial map leave names empty (or
// partially filled) without failing the catalog operation. Names echoing the
// owner id are ignored so the owner UUID is never exposed as an author name.
func (t *T) fillAuthorNames(ctx context.Context, summaries []*api.SkillSummary) {
	if t.directory == nil || len(summaries) == 0 {
		return
	}
	ids := make([]string, 0, len(summaries))
	seen := make(map[string]struct{}, len(summaries))
	for _, s := range summaries {
		if s == nil {
			continue
		}
		owner := strings.TrimSpace(s.OwnerUserID)
		if owner == "" {
			continue
		}
		if _, ok := seen[owner]; ok {
			continue
		}
		seen[owner] = struct{}{}
		ids = append(ids, owner)
	}
	if len(ids) == 0 {
		return
	}
	// A failed lookup may still carry a partial map; apply whatever resolved.
	names, _ := t.directory.DisplayNames(ctx, ids)
	for _, s := range summaries {
		if s == nil {
			continue
		}
		owner := strings.TrimSpace(s.OwnerUserID)
		name := strings.TrimSpace(names[owner])
		if name == "" || strings.EqualFold(name, owner) {
			continue
		}
		s.AuthorName = name
	}
}

func findSkillVersion(versions []api.SkillVersion, versionID string) (api.SkillVersion, bool) {
	if versionID == "" {
		return api.SkillVersion{}, false
	}
	for _, v := range versions {
		if v.ID == versionID {
			return v, true
		}
	}
	return api.SkillVersion{}, false
}

func (t *T) createWithFiles(
	ctx context.Context,
	principal identity.Principal,
	scope, status, rawSlug, name, summary string,
	tags []string,
	iconResourceID, categoryID, versionLabel string,
	filesIn []api.SkillFileInput,
	auditAction string,
) (api.SkillDetail, error) {
	normFiles, totalBytes, err := internal.ValidateFiles(filesIn)
	if err != nil {
		return api.SkillDetail{}, err
	}
	skillID, err := t.idGen.NewID()
	if err != nil {
		return api.SkillDetail{}, err
	}
	versionID, err := t.idGen.NewID()
	if err != nil {
		return api.SkillDetail{}, err
	}
	slug, err := internal.NormalizeSlug(rawSlug, name, skillID)
	if err != nil {
		return api.SkillDetail{}, err
	}
	now := t.nowUTC()
	vLabel := internal.NextVersionLabel(versionLabel, 1)

	pkgFiles := make([]api.SkillPackageFile, 0, len(normFiles))
	for _, f := range normFiles {
		fid, err := t.idGen.NewID()
		if err != nil {
			return api.SkillDetail{}, err
		}
		pkgFiles = append(pkgFiles, api.SkillPackageFile{
			ID:        fid,
			SkillID:   skillID,
			VersionID: versionID,
			Path:      f.Path,
			Content:   f.Content,
			MimeType:  f.MimeType,
			SizeBytes: int64(len(f.Content)),
			CreatedAt: now,
			UpdatedAt: now,
		})
	}
	sk := api.SkillSummary{
		ID:               skillID,
		Slug:             slug,
		OwnerUserID:      principal.UserID,
		Scope:            scope,
		Name:             name,
		Summary:          summary,
		Status:           status,
		Tags:             tags,
		IconResourceID:   strings.TrimSpace(iconResourceID),
		CategoryID:       strings.TrimSpace(categoryID),
		CurrentVersionID: versionID,
		VersionLabel:     vLabel,
		FileCount:        len(pkgFiles),
		TotalBytes:       totalBytes,
		Revision:         1,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	ver := api.SkillVersion{
		ID:           versionID,
		SkillID:      skillID,
		VersionLabel: vLabel,
		Summary:      summary,
		CreatedBy:    principal.UserID,
		CreatedAt:    now,
	}
	then := t.auditFn(ctx, principal.UserID, auditAction, skillID, "create skill "+slug)
	detail, err := t.store.CreateSkill(ctx, sk, ver, pkgFiles, then)
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	normalizeDetailSlices(&detail)
	t.fillAuthorNames(ctx, []*api.SkillSummary{&detail.SkillSummary})
	return detail, nil
}

// markInstalledByOwner adds a newly installed user skill to the installer's
// library so it is immediately selectable by the Agent without manual toggling.
func (t *T) markInstalledByOwner(ctx context.Context, principal identity.Principal, detail api.SkillDetail) (api.SkillDetail, error) {
	added := true
	if _, err := t.store.UpsertUserState(ctx, principal.UserID, detail.ID, nil, &added, t.nowUTC()); err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	detail.IsAdded = true
	return detail, nil
}

func (t *T) applyMetadataUpdate(ctx context.Context, principal identity.Principal, existing api.SkillSummary, in api.UpdateSkillInput, auditAction string) (api.SkillDetail, error) {
	expected := in.ExpectedRevision
	if expected == 0 {
		expected = existing.Revision
	} else if existing.Revision != expected {
		return api.SkillDetail{}, api.ErrRevisionConflict
	}
	if in.Name != nil {
		n, err := internal.ValidateName(*in.Name)
		if err != nil {
			return api.SkillDetail{}, err
		}
		existing.Name = n
	}
	if in.Summary != nil {
		s, err := internal.ValidateSummary(*in.Summary)
		if err != nil {
			return api.SkillDetail{}, err
		}
		existing.Summary = s
	}
	if in.Tags != nil {
		tags, err := internal.NormalizeTags(*in.Tags)
		if err != nil {
			return api.SkillDetail{}, err
		}
		existing.Tags = tags
	}
	if in.IconResourceID != nil {
		existing.IconResourceID = strings.TrimSpace(*in.IconResourceID)
	}
	if in.CategoryID != nil {
		existing.CategoryID = strings.TrimSpace(*in.CategoryID)
	}
	existing.Revision = expected + 1
	existing.UpdatedAt = t.nowUTC()

	then := t.auditFn(ctx, principal.UserID, auditAction, existing.ID, "update skill metadata")
	if _, err := t.store.UpdateSkill(ctx, existing, expected, then); err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	detail, ok, err := t.store.GetSkill(ctx, existing.ID, principal.UserID)
	if err != nil {
		return api.SkillDetail{}, mapStoreErr(err)
	}
	if !ok {
		return api.SkillDetail{}, api.ErrNotFound
	}
	normalizeDetailSlices(&detail)
	t.fillAuthorNames(ctx, []*api.SkillSummary{&detail.SkillSummary})
	return detail, nil
}

func (t *T) readFilesResult(ctx context.Context, existing api.SkillSummary) (api.SaveSkillFilesResult, error) {
	files, err := t.store.ReadSkillFiles(ctx, existing.ID, existing.CurrentVersionID)
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if files == nil {
		files = []api.SkillPackageFile{}
	}
	return api.SaveSkillFilesResult{
		SkillID:      existing.ID,
		VersionID:    existing.CurrentVersionID,
		VersionLabel: existing.VersionLabel,
		Revision:     existing.Revision,
		FileCount:    existing.FileCount,
		TotalBytes:   existing.TotalBytes,
		Files:        files,
	}, nil
}

func (t *T) saveFilesVersion(ctx context.Context, principal identity.Principal, existing api.SkillSummary, in api.SaveSkillFilesInput, auditAction string) (api.SaveSkillFilesResult, error) {
	baseVersionID := strings.TrimSpace(in.BaseVersionID)
	if baseVersionID == "" {
		return api.SaveSkillFilesResult{}, internal.Invalid("base_version_id is required")
	}
	if existing.CurrentVersionID != baseVersionID {
		return api.SaveSkillFilesResult{}, api.ErrRevisionConflict
	}
	normFiles, _, err := internal.ValidateFiles(in.Files)
	if err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	versionID, err := t.idGen.NewID()
	if err != nil {
		return api.SaveSkillFilesResult{}, err
	}
	now := t.nowUTC()
	vLabel := internal.NextVersionLabel(in.VersionLabel, existing.Revision+1)
	pkgFiles := make([]api.SkillPackageFile, 0, len(normFiles))
	for _, f := range normFiles {
		fid, err := t.idGen.NewID()
		if err != nil {
			return api.SaveSkillFilesResult{}, err
		}
		pkgFiles = append(pkgFiles, api.SkillPackageFile{
			ID:        fid,
			SkillID:   existing.ID,
			VersionID: versionID,
			Path:      f.Path,
			Content:   f.Content,
			MimeType:  f.MimeType,
			SizeBytes: int64(len(f.Content)),
			CreatedAt: now,
			UpdatedAt: now,
		})
	}
	ver := api.SkillVersion{
		ID:           versionID,
		SkillID:      existing.ID,
		VersionLabel: vLabel,
		Summary:      strings.TrimSpace(in.Summary),
		CreatedBy:    principal.UserID,
		CreatedAt:    now,
	}
	then := t.auditFn(ctx, principal.UserID, auditAction, existing.ID, "save skill files "+vLabel)
	res, err := t.store.SaveSkillFiles(ctx, existing.ID, baseVersionID, ver, pkgFiles, now, then)
	if err != nil {
		return api.SaveSkillFilesResult{}, mapStoreErr(err)
	}
	if res.Files == nil {
		res.Files = []api.SkillPackageFile{}
	}
	return res, nil
}

func (t *T) authorizeSelf(ctx context.Context, principal identity.Principal, cap identity.Capability, targetID string) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return api.ErrUnauthenticated
	}
	err := t.authz.Authorize(ctx, principal, identity.AccessRequest{
		Kind:       api.AuthzKind,
		Capability: cap,
		Owners:     []string{principal.UserID},
		TargetID:   targetID,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", api.ErrForbidden, err)
	}
	return nil
}

func (t *T) authorizeOwner(ctx context.Context, principal identity.Principal, ownerUserID, targetID string) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return api.ErrUnauthenticated
	}
	err := t.authz.Authorize(ctx, principal, identity.AccessRequest{
		Kind:       api.AuthzKind,
		Capability: identity.CapWrite,
		Owners:     []string{ownerUserID},
		TargetID:   targetID,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", api.ErrForbidden, err)
	}
	return nil
}

func (t *T) authorizeAdmin(ctx context.Context, principal identity.Principal, targetID string) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return api.ErrUnauthenticated
	}
	err := t.authz.Authorize(ctx, principal, identity.AccessRequest{
		Kind:       api.AuthzKind,
		Capability: identity.CapAdmin,
		Owners:     []string{principal.UserID},
		TargetID:   targetID,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", api.ErrForbidden, err)
	}
	return nil
}

func (t *T) auditFn(ctx context.Context, actor, action, targetID, summary string) func(tx.Tx) error {
	if t.audit == nil {
		return nil
	}
	return func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, audit.Entry{
			ActorUserID: actor,
			Action:      action,
			TargetType:  api.AuditTargetSkill,
			TargetID:    targetID,
			Summary:     summary,
		})
	}
}

func (t *T) nowUTC() time.Time { return t.clock.Now().UTC() }

func normalizeDetailSlices(d *api.SkillDetail) {
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.Versions == nil {
		d.Versions = []api.SkillVersion{}
	}
	if d.Files == nil {
		d.Files = []api.SkillPackageFile{}
	}
}

func mapStoreErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, api.ErrNotFound):
		return api.ErrNotFound
	case errors.Is(err, api.ErrConflict):
		return api.ErrConflict
	case errors.Is(err, api.ErrRevisionConflict):
		return api.ErrRevisionConflict
	case errors.Is(err, api.ErrInvalidRequest):
		return api.ErrInvalidRequest
	case errors.Is(err, api.ErrForbidden):
		return api.ErrForbidden
	case errors.Is(err, api.ErrUnauthenticated):
		return api.ErrUnauthenticated
	case errors.Is(err, api.ErrUnsupported):
		return api.ErrUnsupported
	default:
		return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
}
