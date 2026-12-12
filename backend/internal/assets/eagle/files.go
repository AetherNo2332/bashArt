package eagle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"yingce/backend/internal/kernel"
)

// OpenItemFile 返回素材库中的原文件；缩略图路径只用于定位同目录原件。
func (client *Client) OpenItemFile(ctx context.Context, rawBaseURL string, itemID string) (*File, error) {
	if !ValidItemID(itemID) {
		return nil, kernel.BadAuthRequest("Eagle 素材 ID 无效")
	}
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	library, err := client.Library(ctx, rawBaseURL)
	if err != nil {
		return nil, err
	}
	thumbnailPath, err := client.thumbnailPath(ctx, baseURL, itemID, "Eagle 未返回素材路径", "素材")
	if err != nil {
		return nil, err
	}
	originalPath, err := OriginalPath(thumbnailPath, itemID, library.LibraryPath, client.FS)
	if err != nil {
		return nil, err
	}
	file, err := client.FS.Open(originalPath)
	if err != nil {
		return nil, errors.New("无法读取 Eagle 原始文件，请确认素材库仍处于可用状态")
	}
	info, err := client.FS.Stat(originalPath)
	if err != nil {
		file.Close()
		return nil, err
	}
	return newFile(originalPath, info.Size(), file), nil
}

// OpenItemThumbnail 返回 Eagle 生成的缩略图；路径必须落在当前素材目录内。
func (client *Client) OpenItemThumbnail(ctx context.Context, rawBaseURL string, itemID string) (*File, error) {
	if !ValidItemID(itemID) {
		return nil, kernel.BadAuthRequest("Eagle 素材 ID 无效")
	}
	baseURL, err := ValidateBaseURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	library, err := client.Library(ctx, rawBaseURL)
	if err != nil {
		return nil, err
	}
	thumbnailPath, err := client.thumbnailPath(ctx, baseURL, itemID, "Eagle 未返回缩略图路径", "缩略图")
	if err != nil {
		return nil, err
	}
	thumbnailPath = filepath.Clean(filepath.FromSlash(thumbnailPath))
	if err := ensureInsideItemDir(thumbnailPath, itemID, library.LibraryPath); err != nil {
		return nil, errors.New("Eagle 缩略图路径不在当前素材库内")
	}
	file, err := client.FS.Open(thumbnailPath)
	if err != nil {
		return nil, errors.New("无法读取 Eagle 缩略图")
	}
	info, err := client.FS.Stat(thumbnailPath)
	if err != nil {
		file.Close()
		return nil, err
	}
	return newFile(thumbnailPath, info.Size(), file), nil
}

func (client *Client) thumbnailPath(ctx context.Context, baseURL *url.URL, itemID string, missingMessage string, label string) (string, error) {
	var response struct {
		Status string `json:"status"`
		Data   string `json:"data"`
	}
	if err := client.doJSON(ctx, http.MethodGet, baseURL, "/api/item/thumbnail?id="+url.QueryEscape(itemID), nil, &response); err != nil {
		return "", err
	}
	if response.Status != "success" || strings.TrimSpace(response.Data) == "" {
		return "", errors.New(missingMessage)
	}
	thumbnailPath, err := url.PathUnescape(response.Data)
	if err != nil {
		return "", fmt.Errorf("Eagle %s路径编码无效", label)
	}
	return thumbnailPath, nil
}

// OriginalPath 在同一素材目录内定位原文件，忽略缩略图与 metadata.json。
func OriginalPath(thumbnailPath string, itemID string, libraryPath string, fs Filesystem) (string, error) {
	thumbnailPath = filepath.Clean(filepath.FromSlash(thumbnailPath))
	libraryPath = filepath.Clean(filepath.FromSlash(libraryPath))
	if libraryPath == "." || !filepath.IsAbs(libraryPath) {
		return "", errors.New("Eagle 素材库路径无效，无法安全读取原文件")
	}
	itemDir := filepath.Join(libraryPath, "images", itemID+".info")
	if err := relativeToItemDir(thumbnailPath, itemDir); err != nil {
		return "", errors.New("Eagle 素材路径不在当前素材库内")
	}
	base := filepath.Base(thumbnailPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stem = strings.TrimSuffix(stem, "_thumbnail")
	if ext := filepath.Ext(base); ext != "" {
		candidate := filepath.Join(itemDir, stem+ext)
		if info, statErr := fs.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	entries, err := fs.ReadDir(itemDir)
	if err != nil {
		return "", errors.New("Eagle 原文件目录不存在")
	}
	candidates := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.EqualFold(entry.Name(), "metadata.json") || strings.Contains(strings.ToLower(entry.Name()), "_thumbnail") {
			continue
		}
		candidates = append(candidates, filepath.Join(itemDir, entry.Name()))
	}
	if len(candidates) == 0 {
		return "", errors.New("Eagle 原始文件不存在")
	}
	sort.Strings(candidates)
	return candidates[0], nil
}

func ensureInsideItemDir(path string, itemID string, libraryPath string) error {
	libraryPath = filepath.Clean(filepath.FromSlash(libraryPath))
	itemDir := filepath.Join(libraryPath, "images", itemID+".info")
	return relativeToItemDir(path, itemDir)
}

func relativeToItemDir(path string, itemDir string) error {
	rel, err := filepath.Rel(itemDir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("path escapes the Eagle item directory")
	}
	return nil
}

func newFile(path string, size int64, body io.ReadCloser) *File {
	mimeType := mime.TypeByExtension(filepath.Ext(path))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return &File{Path: path, Name: filepath.Base(path), Size: size, MimeType: mimeType, Body: body}
}
