// axis: drama.packages | root: none

package drama

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/catalog"
	"bashart/backend/modules/drama/delivery"
)

// ExportAssets collects the authorized asset references of the current cuts of
// a work. Only current cuts are included; stale cuts are never exported as
// deliverables.
func (m *dramaModule) ExportAssets(ctx context.Context, caller api.Caller, workID string) ([]api.ExportAssetRef, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionExport, "", false)
	if err != nil {
		return nil, err
	}
	episodes, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	out := []api.ExportAssetRef{}
	for _, ep := range episodes {
		cuts, err := m.store.Cuts(ctx, ep.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range cuts {
			if c.State != api.CutCurrent {
				continue
			}
			out = append(out, api.ExportAssetRef{
				AssetID: c.AssetID, AssetVersion: c.AssetVersion, ResourceID: c.ResourceID,
				Kind: c.Kind, Role: "cut:" + c.ID,
			})
		}
	}
	return out, nil
}

// StartExport records an export package and calls the injected Packager. A
// missing/failed real executor fails the package with an explicit error; Drama
// never fabricates an archive.
func (m *dramaModule) StartExport(ctx context.Context, caller api.Caller, manifest api.PackageManifest) (api.Package, error) {
	w, err := m.loadWork(ctx, caller, manifest.WorkID, api.ActionExport, "", false)
	if err != nil {
		return api.Package{}, err
	}
	if err := delivery.ValidateManifest(manifest); err != nil {
		return api.Package{}, err
	}
	assets, err := m.ExportAssets(ctx, caller, w.ID)
	if err != nil {
		return api.Package{}, err
	}
	manifest.WorkID = w.ID
	if manifest.Title == "" {
		manifest.Title = w.Settings.Title
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return api.Package{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.Package{}, err
	}
	now := m.now().UTC()
	pkg := api.Package{
		ID: id, WorkID: w.ID, OwnerUserID: w.OwnerUserID, Direction: api.PackageExport, State: api.PackagePending,
		ManifestJSON: string(raw), ZipBytes: manifest.ZipBytes, CoverBytes: manifest.CoverBytes,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.InsertPackage(ctx, pkg); err != nil {
		return api.Package{}, err
	}
	result, exportErr := m.packager.Export(ctx, api.ExportRequest{Caller: caller, Work: w, Manifest: manifest, Assets: assets})
	if exportErr != nil {
		pkg.State = api.PackageFailed
		pkg.ErrorText = exportErr.Error()
		pkg.UpdatedAt = m.now().UTC()
		pkg.FinishedAt = pkg.UpdatedAt
		_ = m.store.SavePackage(ctx, pkg)
		return pkg, fmt.Errorf("%w: real export executor: %w", api.ErrUnavailable, exportErr)
	}
	if err := delivery.ValidateZipBytes(result.ZipBytes); err != nil {
		pkg.State = api.PackageFailed
		pkg.ErrorText = err.Error()
		pkg.UpdatedAt = m.now().UTC()
		pkg.FinishedAt = pkg.UpdatedAt
		_ = m.store.SavePackage(ctx, pkg)
		return pkg, err
	}
	if err := delivery.ValidateCoverBytes(result.CoverBytes); err != nil {
		pkg.State = api.PackageFailed
		pkg.ErrorText = err.Error()
		pkg.UpdatedAt = m.now().UTC()
		pkg.FinishedAt = pkg.UpdatedAt
		_ = m.store.SavePackage(ctx, pkg)
		return pkg, err
	}
	pkg.State = api.PackageSucceeded
	pkg.ZipBytes = result.ZipBytes
	pkg.CoverBytes = result.CoverBytes
	if result.ManifestJSON != "" {
		pkg.ManifestJSON = result.ManifestJSON
	}
	pkg.UpdatedAt = m.now().UTC()
	pkg.FinishedAt = pkg.UpdatedAt
	if err := m.store.SavePackage(ctx, pkg); err != nil {
		return api.Package{}, err
	}
	for _, a := range assets {
		aid, err := m.newID()
		if err != nil {
			return api.Package{}, err
		}
		art := api.ExportArtifact{
			ID: aid, WorkID: w.ID, PackageID: pkg.ID, AssetID: a.AssetID, AssetVersion: a.AssetVersion,
			ResourceID: a.ResourceID, CreatedAt: m.now().UTC(),
		}
		// Link the artifact to the episode/cut when the asset came from a cut.
		if strings.HasPrefix(a.Role, "cut:") {
			art.CutID = strings.TrimPrefix(a.Role, "cut:")
		}
		if err := m.store.InsertExportArtifact(ctx, art); err != nil {
			return api.Package{}, err
		}
	}
	return pkg, nil
}

// GetPackage reads one package of an authorized work.
func (m *dramaModule) GetPackage(ctx context.Context, caller api.Caller, packageID string) (api.Package, error) {
	pkg, err := m.store.Package(ctx, packageID)
	if err != nil {
		return api.Package{}, err
	}
	if _, err := m.loadWork(ctx, caller, pkg.WorkID, api.ActionRead, "", false); err != nil {
		return api.Package{}, err
	}
	return pkg, nil
}

// ListPackages lists packages of an authorized work.
func (m *dramaModule) ListPackages(ctx context.Context, caller api.Caller, workID string) ([]api.Package, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionRead, "", false)
	if err != nil {
		return nil, err
	}
	return m.store.Packages(ctx, w.ID)
}

// PackageArtifacts lists the downloadable artifacts of an authorized package.
func (m *dramaModule) PackageArtifacts(ctx context.Context, caller api.Caller, packageID string) ([]api.ExportArtifact, error) {
	pkg, err := m.store.Package(ctx, packageID)
	if err != nil {
		return nil, err
	}
	if _, err := m.loadWork(ctx, caller, pkg.WorkID, api.ActionRead, "", false); err != nil {
		return nil, err
	}
	return m.store.ExportArtifacts(ctx, packageID)
}

// ImportWork imports an archive through the injected Packager and always
// allocates a new work owned by the caller. An existing work is never
// overwritten; a foreign target is refused before the executor runs.
func (m *dramaModule) ImportWork(ctx context.Context, caller api.Caller, manifest api.PackageManifest) (api.Package, api.Work, error) {
	if err := m.requireFeature(ctx); err != nil {
		return api.Package{}, api.Work{}, err
	}
	if err := m.requireCaller(caller); err != nil {
		return api.Package{}, api.Work{}, err
	}
	if err := delivery.ValidateImportManifest(manifest); err != nil {
		return api.Package{}, api.Work{}, err
	}
	if manifest.WorkID != "" {
		existing, err := m.store.Work(ctx, manifest.WorkID)
		if err == nil {
			if err := delivery.CheckImportOwner(caller.UserID, existing.OwnerUserID); err != nil {
				return api.Package{}, api.Work{}, err
			}
		} else if !isNotFound(err) {
			return api.Package{}, api.Work{}, err
		}
	}
	title := manifest.Title
	if strings.TrimSpace(title) == "" {
		title = "导入短剧"
	}
	settings, err := catalog.ValidateSettings(api.WorkSettings{Title: title})
	if err != nil {
		return api.Package{}, api.Work{}, err
	}
	now := m.now().UTC()
	workID, err := m.newID()
	if err != nil {
		return api.Package{}, api.Work{}, err
	}
	w := api.Work{
		ID: workID, OwnerUserID: caller.UserID, Settings: settings, Status: api.WorkDraft,
		Phase: "bible", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.CreateWork(ctx, w); err != nil {
		return api.Package{}, api.Work{}, err
	}
	pkgID, err := m.newID()
	if err != nil {
		return api.Package{}, api.Work{}, err
	}
	manifest.WorkID = workID
	raw, _ := json.Marshal(manifest)
	pkg := api.Package{
		ID: pkgID, WorkID: workID, OwnerUserID: caller.UserID, Direction: api.PackageImport,
		State: api.PackagePending, ManifestJSON: string(raw), CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.InsertPackage(ctx, pkg); err != nil {
		return api.Package{}, api.Work{}, err
	}
	result, importErr := m.packager.Import(ctx, api.ImportRequest{Caller: caller, Manifest: manifest, ZipResource: manifest.SourceResourceID})
	if importErr != nil {
		pkg.State = api.PackageFailed
		pkg.ErrorText = importErr.Error()
		pkg.UpdatedAt = m.now().UTC()
		pkg.FinishedAt = pkg.UpdatedAt
		_ = m.store.SavePackage(ctx, pkg)
		return pkg, w, fmt.Errorf("%w: real import executor: %w", api.ErrUnavailable, importErr)
	}
	pkg.State = api.PackageSucceeded
	if result.ManifestJSON != "" {
		pkg.ManifestJSON = result.ManifestJSON
	}
	pkg.UpdatedAt = m.now().UTC()
	pkg.FinishedAt = pkg.UpdatedAt
	if err := m.store.SavePackage(ctx, pkg); err != nil {
		return api.Package{}, api.Work{}, err
	}
	return pkg, w, nil
}
