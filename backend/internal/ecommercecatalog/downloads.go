package ecommercecatalog

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ResourceStore is the narrow persistence port of the download service.
// internal/repository imports the agent package, so domain packages declare
// their own ports instead of importing the repository.
type ResourceStore interface {
	ResourceForUser(userID string, id string) (*model.Resource, error)
}

// ResourceOpener streams one authenticated resource. The host owns storage
// access; the catalog service only decides which resources may be exported.
type ResourceOpener func(userID, id string) (*model.Resource, io.ReadCloser, error)

// AssetDownloads validates and streams ecommerce project images as a ZIP.
type AssetDownloads struct {
	repo ResourceStore
	open ResourceOpener
}

// NewAssetDownloads builds the download service.
func NewAssetDownloads(repo ResourceStore, open ResourceOpener) *AssetDownloads {
	return &AssetDownloads{repo: repo, open: open}
}

// Resources validates every requested resource before response headers. Bytes
// are later streamed from the existing authenticated storage reader, so the
// handler neither buffers full-resolution pictures nor converts them.
func (d *AssetDownloads) Resources(userID string, ids []string) ([]model.Resource, error) {
	if d == nil || d.repo == nil {
		return nil, kernel.NewAppError(503, "下载服务不可用")
	}
	if len(ids) == 0 || len(ids) > 500 {
		return nil, kernel.BadAuthRequest("请选择1到500张图片")
	}
	files := make([]model.Resource, 0, len(ids))
	seen := map[string]bool{}
	var size int64
	for _, id := range ids {
		if seen[id] {
			return nil, kernel.BadAuthRequest("下载图片不能重复")
		}
		seen[id] = true
		resource, err := d.repo.ResourceForUser(userID, id)
		if err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return nil, kernel.NotFound("下载图片不存在或不可用")
		}
		size += resource.Size
		if size > 2<<30 {
			return nil, kernel.BadAuthRequest("本次下载超过2GB，请分批选择图片")
		}
		files = append(files, *resource)
	}
	return files, nil
}

// WriteZIP streams the already validated files into out.
func (d *AssetDownloads) WriteZIP(ctx context.Context, userID string, files []model.Resource, out io.Writer) error {
	if d == nil || d.open == nil {
		return kernel.NewAppError(503, "下载服务不可用")
	}
	archive := zip.NewWriter(out)
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		ext := strings.ToLower(filepath.Ext(file.ObjectKey))
		switch file.MimeType {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		case "image/webp":
			ext = ".webp"
		}
		if len(ext) > 8 || strings.ContainsAny(ext, "/\\") || ext == "" {
			ext = ".png"
		}
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%02d%s", index+1, ext), Method: zip.Store})
		if err != nil {
			return err
		}
		_, body, err := d.open(userID, file.ID)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(entry, body)
		closeErr := body.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if err := archive.Flush(); err != nil {
			return err
		}
	}
	return archive.Close()
}
