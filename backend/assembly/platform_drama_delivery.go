package assembly

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	assetsapi "bashart/backend/capability/assets/api"
	dramaapi "bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/delivery"
)

// platformDramaPackager is the real Drama package executor. It builds a
// deterministic ZIP from the authorized current cuts and stores the archive
// through the assets capability; import reads the stored ZIP back, validates
// every entry through delivery.ReadArchive and returns the canonical archive
// manifest. It never fabricates a package or bytes.
type platformDramaPackager struct {
	assets interface {
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
		PutBytes(ctx context.Context, request assetsapi.UploadRequest, data []byte) (assetsapi.Resource, error)
	}
	local interface {
		Read(ctx context.Context, path string) ([]byte, error)
	}
}

func dramaArchiveExtension(objectKey string) string {
	ext := path.Ext(objectKey)
	if len(ext) < 2 || len(ext) > 12 {
		return ""
	}
	for _, r := range ext[1:] {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return ""
		}
	}
	return strings.ToLower(ext)
}

// Export archives the current cut resources in the order Drama supplied them.
// Names are positional, so arbitrary cross-domain ids cannot leak into ZIP
// paths. The returned manifest JSON additionally carries zip_resource_id (the
// assets resource holding the archive) and the actual outer zip_bytes.
func (p *platformDramaPackager) Export(ctx context.Context, req dramaapi.ExportRequest) (dramaapi.ExportResult, error) {
	if p == nil || p.assets == nil || p.local == nil {
		return dramaapi.ExportResult{}, fmt.Errorf("%w: export packager is not wired", dramaapi.ErrUnavailable)
	}
	if strings.TrimSpace(req.Caller.UserID) == "" || strings.TrimSpace(req.Work.ID) == "" ||
		req.Work.OwnerUserID != req.Caller.UserID {
		return dramaapi.ExportResult{}, fmt.Errorf("%w: export caller does not own the work", dramaapi.ErrDenied)
	}
	if req.Manifest.CoverBytes > 0 {
		return dramaapi.ExportResult{}, fmt.Errorf("%w: cover capture is not available for this export", dramaapi.ErrInvalid)
	}
	files := make([]delivery.ArchiveFile, 0, len(req.Assets))
	assetIDs := make([]string, 0, len(req.Assets))
	seenAsset := map[string]bool{}
	for i, art := range req.Assets {
		if strings.TrimSpace(art.ResourceID) == "" {
			return dramaapi.ExportResult{}, fmt.Errorf("%w: export asset %d has no resource", dramaapi.ErrInvalid, i+1)
		}
		resource, err := p.assets.Resource(ctx, req.Caller.UserID, art.ResourceID)
		if err != nil {
			return dramaapi.ExportResult{}, fmt.Errorf("%w: export asset %s: %v", dramaapi.ErrUnavailable, art.ResourceID, err)
		}
		if resource.UserID != req.Caller.UserID {
			return dramaapi.ExportResult{}, fmt.Errorf("%w: export asset %s is not owned by the caller", dramaapi.ErrDenied, art.ResourceID)
		}
		data, err := p.local.Read(ctx, resource.ObjectKey)
		if err != nil {
			return dramaapi.ExportResult{}, fmt.Errorf("%w: read export asset %s: %v", dramaapi.ErrUnavailable, art.ResourceID, err)
		}
		if len(data) == 0 {
			return dramaapi.ExportResult{}, fmt.Errorf("%w: export asset %s is empty", dramaapi.ErrUnavailable, art.ResourceID)
		}
		ext := dramaArchiveExtension(resource.ObjectKey)
		files = append(files, delivery.ArchiveFile{
			Name: fmt.Sprintf("cuts/%04d-v%d%s", i+1, art.AssetVersion, ext),
			Data: data,
		})
		if art.AssetID != "" && !seenAsset[art.AssetID] {
			seenAsset[art.AssetID] = true
			assetIDs = append(assetIDs, art.AssetID)
		}
	}
	archiveManifest := delivery.ArchiveManifest{
		Format: delivery.ArchiveFormat, WorkID: req.Work.ID, Title: req.Work.Settings.Title,
		EpisodeIDs: append([]string(nil), req.Manifest.EpisodeIDs...), AssetIDs: assetIDs,
	}
	zipBytes, err := delivery.BuildArchive(archiveManifest, files)
	if err != nil {
		return dramaapi.ExportResult{}, err
	}
	digest := sha256.Sum256(zipBytes)
	uploadKey := "drama-export:" + req.Work.ID + ":" + hex.EncodeToString(digest[:])
	objectKey := "drama/exports/" + req.Work.ID + "/" + hex.EncodeToString(digest[:16]) + ".zip"
	zipResource, err := p.assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: req.Caller.UserID, UploadKey: uploadKey, TotalSize: int64(len(zipBytes)),
		Kind: "archive", ObjectKey: objectKey,
	}, zipBytes)
	if err != nil {
		return dramaapi.ExportResult{}, fmt.Errorf("%w: store export archive: %v", dramaapi.ErrUnavailable, err)
	}
	resultManifest, err := json.Marshal(struct {
		WorkID        string   `json:"work_id"`
		Title         string   `json:"title,omitempty"`
		EpisodeIDs    []string `json:"episode_ids,omitempty"`
		AssetIDs      []string `json:"asset_ids,omitempty"`
		ZipBytes      int64    `json:"zip_bytes"`
		CoverBytes    int64    `json:"cover_bytes,omitempty"`
		ZipResourceID string   `json:"zip_resource_id"`
	}{
		WorkID: req.Work.ID, Title: archiveManifest.Title, EpisodeIDs: archiveManifest.EpisodeIDs,
		AssetIDs: assetIDs, ZipBytes: int64(len(zipBytes)), ZipResourceID: zipResource.ID,
	})
	if err != nil {
		return dramaapi.ExportResult{}, err
	}
	return dramaapi.ExportResult{
		ZipResourceID: zipResource.ID, ZipBytes: int64(len(zipBytes)), ManifestJSON: string(resultManifest),
	}, nil
}

// Import reads the authorized ZIP resource and validates its bytes and manifest
// with the Drama-owned archive codec. The D09 engineering-restore scope is not
// adjudicated yet: after validating the archive it explicitly refuses rather
// than reporting an empty work as a successful import.
func (p *platformDramaPackager) Import(ctx context.Context, req dramaapi.ImportRequest) (dramaapi.ImportExecution, error) {
	if p == nil || p.assets == nil || p.local == nil {
		return dramaapi.ImportExecution{}, fmt.Errorf("%w: import unpackager is not wired", dramaapi.ErrUnavailable)
	}
	if strings.TrimSpace(req.Caller.UserID) == "" || strings.TrimSpace(req.ZipResource) == "" {
		return dramaapi.ImportExecution{}, fmt.Errorf("%w: import caller and zip resource are required", dramaapi.ErrInvalid)
	}
	resource, err := p.assets.Resource(ctx, req.Caller.UserID, req.ZipResource)
	if err != nil {
		return dramaapi.ImportExecution{}, fmt.Errorf("%w: import zip resource: %v", dramaapi.ErrUnavailable, err)
	}
	if resource.UserID != req.Caller.UserID {
		return dramaapi.ImportExecution{}, fmt.Errorf("%w: import zip resource is not owned by the caller", dramaapi.ErrDenied)
	}
	data, err := p.local.Read(ctx, resource.ObjectKey)
	if err != nil {
		return dramaapi.ImportExecution{}, fmt.Errorf("%w: read import zip: %v", dramaapi.ErrUnavailable, err)
	}
	archiveManifest, _, err := delivery.ReadArchive(data)
	if err != nil {
		return dramaapi.ImportExecution{}, err
	}
	if strings.TrimSpace(archiveManifest.WorkID) == "" {
		return dramaapi.ImportExecution{}, errors.New("drama import: archive manifest has no source work id")
	}
	return dramaapi.ImportExecution{}, fmt.Errorf("%w: archive validated, but content restoration is not supported; no work was restored", dramaapi.ErrUnavailable)
}
