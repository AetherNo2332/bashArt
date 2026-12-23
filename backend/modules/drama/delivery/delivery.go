// axis: drama.delivery | root: ArchiveManifest

// Package delivery owns the D09 import/export bounds: an export archive is at
// most 8GB, a cover at most 20MB, and an import never overwrites a work owned
// by somebody else. The real archive executor arrives through the Packager
// port; this package holds only the pure rules.
package delivery

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"bashart/backend/modules/drama/api"
)

// ValidateDirection accepts only import/export.
func ValidateDirection(direction string) error {
	switch strings.TrimSpace(direction) {
	case api.PackageImport, api.PackageExport:
		return nil
	}
	return fmt.Errorf("%w: unknown package direction %q", api.ErrInvalid, direction)
}

// ValidateZipBytes enforces the 8GB archive bound.
func ValidateZipBytes(n int64) error {
	if n < 0 {
		return fmt.Errorf("%w: negative zip size", api.ErrInvalid)
	}
	if n > api.MaxExportZipBytes {
		return &api.LimitError{Field: "zip_bytes", Limit: int(api.MaxExportZipBytes), Actual: int(n)}
	}
	return nil
}

// ValidateCoverBytes enforces the 20MB cover bound.
func ValidateCoverBytes(n int64) error {
	if n < 0 {
		return fmt.Errorf("%w: negative cover size", api.ErrInvalid)
	}
	if n > api.MaxCoverBytes {
		return &api.LimitError{Field: "cover_bytes", Limit: int(api.MaxCoverBytes), Actual: int(n)}
	}
	return nil
}

// ValidateManifest validates the sizes recorded in a manifest. A zero size
// means "not recorded yet"; only positive values are checked.
func ValidateManifest(m api.PackageManifest) error {
	if m.ZipBytes > 0 {
		if err := ValidateZipBytes(m.ZipBytes); err != nil {
			return err
		}
	}
	if m.CoverBytes > 0 {
		if err := ValidateCoverBytes(m.CoverBytes); err != nil {
			return err
		}
	}
	return nil
}

// CheckImportOwner refuses an import that would overwrite an existing work of
// another owner. An empty existingOwner means the target ID is new.
func CheckImportOwner(callerUserID, existingOwnerUserID string) error {
	if existingOwnerUserID != "" && existingOwnerUserID != callerUserID {
		return fmt.Errorf("%w: target work belongs to another user", api.ErrImportConflict)
	}
	return nil
}

// ValidateImportManifest checks that an import manifest carries a work title
// that satisfies the same 80-character bound as a created work.
func ValidateImportManifest(m api.PackageManifest) error {
	if m.Title != "" {
		if n := len([]rune(m.Title)); n > api.MaxNameChars {
			return &api.LimitError{Field: "name", Limit: api.MaxNameChars, Actual: n}
		}
	}
	return ValidateManifest(m)
}

// ArchiveFormat is the package format tag stored in manifest.json.
const ArchiveFormat = "bashart-drama-package/v1"

const (
	archiveManifestName = "manifest.json"
	maxArchiveEntries   = 4096
)

// ArchiveManifest is the manifest stored as manifest.json in an export archive.
// It is deliberately a plain, auditable description: work identity, the
// episode and asset authorization list, and recorded sizes.
type ArchiveManifest struct {
	Format     string   `json:"format"`
	WorkID     string   `json:"work_id"`
	Title      string   `json:"title,omitempty"`
	EpisodeIDs []string `json:"episode_ids,omitempty"`
	AssetIDs   []string `json:"asset_ids,omitempty"`
	ZipBytes   int64    `json:"zip_bytes,omitempty"`
	CoverBytes int64    `json:"cover_bytes,omitempty"`
}

// ArchiveFile is one file inside a Drama export archive.
type ArchiveFile struct {
	Name string
	Data []byte
}

func safeArchiveName(name string) (string, error) {
	if name == "" || strings.ContainsRune(name, '\\') || strings.Contains(name, ":") {
		return "", fmt.Errorf("%w: unsafe archive entry name %q", api.ErrInvalid, name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("%w: absolute archive entry name %q", api.ErrInvalid, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." || part == "." || part == "" {
			return "", fmt.Errorf("%w: unsafe archive entry name %q", api.ErrInvalid, name)
		}
	}
	clean := path.Clean(name)
	if clean != name || clean == "." || clean == ".." {
		return "", fmt.Errorf("%w: non-canonical archive entry name %q", api.ErrInvalid, name)
	}
	return clean, nil
}

func writeZipEntry(zw *zip.Writer, name string, data []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	hdr.Modified = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// BuildArchive builds a real ZIP archive from the manifest and files. Entry
// names are canonical relative paths; duplicates, absolute paths, backslashes
// and traversal segments are refused; the finished archive must satisfy the
// 8 GiB bound. The output is deterministic for the same inputs.
func BuildArchive(manifest ArchiveManifest, files []ArchiveFile) ([]byte, error) {
	if manifest.Format == "" {
		manifest.Format = ArchiveFormat
	}
	if manifest.Format != ArchiveFormat {
		return nil, fmt.Errorf("%w: unknown archive format %q", api.ErrInvalid, manifest.Format)
	}
	if manifest.CoverBytes > 0 {
		if err := ValidateCoverBytes(manifest.CoverBytes); err != nil {
			return nil, err
		}
	}
	if len(files) > maxArchiveEntries {
		return nil, &api.LimitError{Field: "archive_entries", Limit: maxArchiveEntries, Actual: len(files)}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := map[string]bool{archiveManifestName: true}
	var total int64
	for i := range files {
		clean, err := safeArchiveName(files[i].Name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if names[clean] {
			_ = zw.Close()
			return nil, fmt.Errorf("%w: duplicate archive entry %q", api.ErrInvalid, clean)
		}
		names[clean] = true
		total += int64(len(files[i].Data))
		if total > api.MaxExportZipBytes {
			_ = zw.Close()
			return nil, &api.LimitError{Field: "zip_bytes", Limit: int(api.MaxExportZipBytes), Actual: int(total)}
		}
		if err := writeZipEntry(zw, clean, files[i].Data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := writeZipEntry(zw, archiveManifestName, manifestJSON); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if err := ValidateZipBytes(int64(buf.Len())); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadArchive reads and validates a real Drama export archive: ZIP integrity,
// entry names (no traversal, no symlink, no duplicates), the manifest format,
// declared cover size and the total uncompressed bound.
func ReadArchive(data []byte) (ArchiveManifest, []ArchiveFile, error) {
	if err := ValidateZipBytes(int64(len(data))); err != nil {
		return ArchiveManifest{}, nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ArchiveManifest{}, nil, fmt.Errorf("%w: not a zip archive: %v", api.ErrInvalid, err)
	}
	if len(zr.File) > maxArchiveEntries {
		return ArchiveManifest{}, nil, &api.LimitError{Field: "archive_entries", Limit: maxArchiveEntries, Actual: len(zr.File)}
	}
	var manifest ArchiveManifest
	manifestFound := false
	files := []ArchiveFile{}
	seen := map[string]bool{}
	var total int64
	for _, zf := range zr.File {
		clean, err := safeArchiveName(zf.Name)
		if err != nil {
			return ArchiveManifest{}, nil, err
		}
		if seen[clean] {
			return ArchiveManifest{}, nil, fmt.Errorf("%w: duplicate archive entry %q", api.ErrInvalid, clean)
		}
		seen[clean] = true
		if zf.FileInfo().IsDir() {
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return ArchiveManifest{}, nil, fmt.Errorf("%w: symlink archive entry %q", api.ErrInvalid, clean)
		}
		if zf.UncompressedSize64 > uint64(api.MaxExportZipBytes) {
			return ArchiveManifest{}, nil, &api.LimitError{Field: "zip_uncompressed_bytes", Limit: int(api.MaxExportZipBytes), Actual: int(zf.UncompressedSize64)}
		}
		rc, err := zf.Open()
		if err != nil {
			return ArchiveManifest{}, nil, fmt.Errorf("%w: open entry %q: %v", api.ErrInvalid, clean, err)
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, api.MaxExportZipBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return ArchiveManifest{}, nil, fmt.Errorf("%w: read entry %q: %v", api.ErrInvalid, clean, readErr)
		}
		total += int64(len(content))
		if total > api.MaxExportZipBytes {
			return ArchiveManifest{}, nil, &api.LimitError{Field: "zip_uncompressed_bytes", Limit: int(api.MaxExportZipBytes), Actual: int(total)}
		}
		if clean == archiveManifestName {
			if err := json.Unmarshal(content, &manifest); err != nil {
				return ArchiveManifest{}, nil, fmt.Errorf("%w: invalid archive manifest: %v", api.ErrInvalid, err)
			}
			manifestFound = true
			continue
		}
		files = append(files, ArchiveFile{Name: clean, Data: content})
	}
	if !manifestFound {
		return ArchiveManifest{}, nil, fmt.Errorf("%w: archive has no %s", api.ErrInvalid, archiveManifestName)
	}
	if manifest.Format != ArchiveFormat {
		return ArchiveManifest{}, nil, fmt.Errorf("%w: unsupported archive format %q", api.ErrInvalid, manifest.Format)
	}
	if manifest.CoverBytes > 0 {
		if err := ValidateCoverBytes(manifest.CoverBytes); err != nil {
			return ArchiveManifest{}, nil, err
		}
	}
	return manifest, files, nil
}
