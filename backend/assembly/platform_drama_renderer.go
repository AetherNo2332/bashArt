package assembly

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/foundation/sqltext"
	dramaapi "bashart/backend/modules/drama/api"
)

// platformDramaRenderer composes the current shot clips with an explicitly
// configured ffmpeg executable. A single clip needs no transcode and reuses its
// own pinned asset. A missing executable or a failed composition is returned as
// an explicit error, never as a fabricated final cut.
type platformDramaRenderer struct {
	assets interface {
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
		PutBytes(ctx context.Context, request assetsapi.UploadRequest, data []byte) (assetsapi.Resource, error)
		Create(ctx context.Context, ownerUserID, folderID, name, kind string) (assetsapi.Asset, error)
		AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (assetsapi.AssetVersion, error)
	}
	local interface {
		Read(ctx context.Context, path string) ([]byte, error)
	}
	db      *sql.DB
	dialect string
	ffmpeg  string
}

func dramaRenderDimensions(aspect string) (int, int) {
	switch strings.TrimSpace(aspect) {
	case "16:9":
		return 1280, 720
	case "9:16":
		return 720, 1280
	case "1:1":
		return 720, 720
	case "4:3":
		return 960, 720
	case "3:4":
		return 720, 960
	default:
		return 720, 1280
	}
}

func (r *platformDramaRenderer) linkedAsset(ctx context.Context, ownerUserID, resourceID, name string) (assetsapi.AssetVersion, error) {
	if r.db != nil {
		query := sqltext.Rebind(`SELECT av.asset_id, av.version, av.id, av.resource_id
FROM asset_versions av JOIN assets a ON a.id = av.asset_id
WHERE av.resource_id = ? AND a.owner_user_id = ?
ORDER BY av.created_at ASC, av.id ASC LIMIT 1`, r.dialect)
		var assetID, versionID, linkedResource string
		var version int32
		err := r.db.QueryRowContext(ctx, query, resourceID, ownerUserID).Scan(&assetID, &version, &versionID, &linkedResource)
		if err == nil {
			return assetsapi.AssetVersion{ID: versionID, AssetID: assetID, Version: version, ResourceID: linkedResource}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return assetsapi.AssetVersion{}, err
		}
	}
	asset, err := r.assets.Create(ctx, ownerUserID, "", name, "video")
	if err != nil {
		return assetsapi.AssetVersion{}, err
	}
	return r.assets.AddVersion(ctx, ownerUserID, asset.ID, resourceID)
}

func (r *platformDramaRenderer) Render(ctx context.Context, req dramaapi.RenderRequest) (dramaapi.RenderResult, error) {
	if r == nil || r.assets == nil || r.local == nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: render executor is not wired", dramaapi.ErrUnavailable)
	}
	if strings.TrimSpace(req.Caller.UserID) == "" || req.Caller.UserID != req.OwnerUserID {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: render caller does not own the work", dramaapi.ErrDenied)
	}
	if strings.TrimSpace(req.WorkID) == "" || strings.TrimSpace(req.EpisodeID) == "" || len(req.Clips) == 0 {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: render work, episode and clips are required", dramaapi.ErrInvalid)
	}
	if len(req.Clips) == 1 {
		clip := req.Clips[0]
		if clip.AssetID == "" || clip.ResourceID == "" || clip.AssetVersion <= 0 {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: single-clip render has incomplete asset linkage", dramaapi.ErrInvalid)
		}
		if _, err := r.assets.Resource(ctx, req.OwnerUserID, clip.ResourceID); err != nil {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: render clip %s: %v", dramaapi.ErrUnavailable, clip.ResourceID, err)
		}
		return dramaapi.RenderResult{
			AssetID: clip.AssetID, AssetVersion: clip.AssetVersion, ResourceID: clip.ResourceID,
			DurationMillis: clip.DurationMillis,
		}, nil
	}
	ffmpeg := strings.TrimSpace(r.ffmpeg)
	if ffmpeg == "" {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: ffmpeg executable is not configured", dramaapi.ErrUnavailable)
	}
	resolved, err := exec.LookPath(ffmpeg)
	if err != nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: ffmpeg executable is unavailable", dramaapi.ErrUnavailable)
	}
	// Reject a path that cannot be executed before creating any temp data.
	if info, statErr := os.Stat(resolved); statErr != nil || info.IsDir() {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: ffmpeg executable is unavailable", dramaapi.ErrUnavailable)
	}

	tempDir, err := os.MkdirTemp("", "bashart-drama-render-*")
	if err != nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: render temp directory: %v", dramaapi.ErrUnavailable, err)
	}
	defer os.RemoveAll(tempDir)

	inputDigest := sha256.New()
	width, height := dramaRenderDimensions(req.AspectRatio)
	videoFilter := fmt.Sprintf("fps=24,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,format=yuv420p",
		width, height, width, height)
	list := &strings.Builder{}
	for i, clip := range req.Clips {
		if strings.TrimSpace(clip.ResourceID) == "" {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: render clip %d has no resource", dramaapi.ErrInvalid, i+1)
		}
		resource, rerr := r.assets.Resource(ctx, req.OwnerUserID, clip.ResourceID)
		if rerr != nil {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: render clip %d: %v", dramaapi.ErrUnavailable, i+1, rerr)
		}
		if resource.UserID != req.OwnerUserID {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: render clip %d is not owned by the caller", dramaapi.ErrDenied, i+1)
		}
		data, rerr := r.local.Read(ctx, resource.ObjectKey)
		if rerr != nil || len(data) == 0 {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: read render clip %d: %v", dramaapi.ErrUnavailable, i+1, rerr)
		}
		fmt.Fprintf(inputDigest, "%s:v%d:%s:%x\n", clip.ResourceID, clip.AssetVersion, clip.ShotID, sha256.Sum256(data))
		inputName := fmt.Sprintf("input-%04d%s", i, dramaArchiveExtension(resource.ObjectKey))
		outputName := fmt.Sprintf("clip-%04d.mp4", i)
		if err := os.WriteFile(filepath.Join(tempDir, inputName), data, 0600); err != nil {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: write render clip: %v", dramaapi.ErrUnavailable, err)
		}
		args := []string{
			"-nostdin", "-loglevel", "error", "-y", "-i", inputName,
			"-an", "-vf", videoFilter, "-c:v", "libx264", "-preset", "veryfast", "-crf", "26",
			"-pix_fmt", "yuv420p", outputName,
		}
		cmd := exec.CommandContext(ctx, resolved, args...)
		cmd.Dir = tempDir
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			if ctx.Err() != nil {
				return dramaapi.RenderResult{}, fmt.Errorf("%w: render canceled: %v", dramaapi.ErrUnavailable, ctx.Err())
			}
			return dramaapi.RenderResult{}, fmt.Errorf("%w: normalize clip %d: %v: %s", dramaapi.ErrUnavailable, i+1, runErr, clipFfmpegOutput(output))
		}
		fmt.Fprintf(list, "file '%s'\n", outputName)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "concat.txt"), []byte(list.String()), 0600); err != nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: write render concat list: %v", dramaapi.ErrUnavailable, err)
	}
	cmd := exec.CommandContext(ctx, resolved, "-nostdin", "-loglevel", "error", "-y",
		"-f", "concat", "-safe", "0", "-i", "concat.txt", "-c", "copy", "-movflags", "+faststart", "final.mp4")
	cmd.Dir = tempDir
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		if ctx.Err() != nil {
			return dramaapi.RenderResult{}, fmt.Errorf("%w: render canceled: %v", dramaapi.ErrUnavailable, ctx.Err())
		}
		return dramaapi.RenderResult{}, fmt.Errorf("%w: concatenate clips: %v: %s", dramaapi.ErrUnavailable, runErr, clipFfmpegOutput(output))
	}
	finalBytes, err := os.ReadFile(filepath.Join(tempDir, "final.mp4"))
	if err != nil || len(finalBytes) == 0 {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: final render produced no bytes", dramaapi.ErrUnavailable)
	}

	digest := hex.EncodeToString(inputDigest.Sum(nil))
	uploadKey := "drama-render:" + req.WorkID + ":" + req.EpisodeID + ":" + digest
	objectKey := "drama/renders/" + req.WorkID + "/" + req.EpisodeID + "/" + digest[:24] + ".mp4"
	resource, err := r.assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: req.OwnerUserID, UploadKey: uploadKey, TotalSize: int64(len(finalBytes)),
		Kind: "video", ObjectKey: objectKey,
	}, finalBytes)
	if err != nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: store rendered final: %v", dramaapi.ErrUnavailable, err)
	}
	name := req.OutputName
	if strings.TrimSpace(name) == "" {
		name = "Drama final " + req.EpisodeID
	}
	version, err := r.linkedAsset(ctx, req.OwnerUserID, resource.ID, name)
	if err != nil {
		return dramaapi.RenderResult{}, fmt.Errorf("%w: link rendered final asset: %v", dramaapi.ErrUnavailable, err)
	}
	return dramaapi.RenderResult{
		AssetID: version.AssetID, AssetVersion: int(version.Version), ResourceID: resource.ID,
		DurationMillis: req.TargetDurationMillis, Bytes: int64(len(finalBytes)),
	}, nil
}

func clipFfmpegOutput(output []byte) string {
	text := strings.TrimSpace(string(output))
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	if len(text) > 240 {
		text = text[:240]
	}
	if text == "" {
		return "ffmpeg exited unsuccessfully"
	}
	return text
}
