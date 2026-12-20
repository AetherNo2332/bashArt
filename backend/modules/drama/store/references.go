package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/drama/api"
)

// ResourceReferenced reports whether any durable Drama row still names the
// stored resource. Reference bindings, cuts and export artifacts carry a
// resource_id column; jobs keep the pinned binding list and packages keep the
// import/export manifest as JSON, so those two are decoded exactly after a
// portable LIKE pre-filter. Stale cuts and historical jobs count: they are
// deliberately retained rows that still point at the resource.
func (s *S) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	var count int
	err := oneRow(ctx, s.db, `SELECT
 (SELECT COUNT(*) FROM drama_reference_bindings WHERE resource_id = ?) +
 (SELECT COUNT(*) FROM drama_cuts WHERE resource_id = ?) +
 (SELECT COUNT(*) FROM drama_export_artifacts WHERE resource_id = ?)`,
		func(rows tx.Rows) error { return rows.Scan(&count) },
		resourceID, resourceID, resourceID)
	if err != nil {
		return false, fmt.Errorf("drama/store: resource reference count: %w", err)
	}
	if count > 0 {
		return true, nil
	}
	pattern := "%" + sqldb.EscapeLike(resourceID) + "%"
	pinned, err := s.pinnedRefsContain(ctx, pattern, resourceID)
	if err != nil {
		return false, err
	}
	if pinned {
		return true, nil
	}
	return s.packageManifestsContain(ctx, pattern, resourceID)
}

// pinnedRefsContain answers whether one job's pinned binding list names the
// resource. The LIKE only narrows portable rows; the decoded ReferenceBinding
// list decides, so a substring of another id never matches.
func (s *S) pinnedRefsContain(ctx context.Context, pattern, resourceID string) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT pinned_refs_json FROM drama_jobs
 WHERE pinned_refs_json LIKE ? ESCAPE '\'`, pattern)
	if err != nil {
		return false, fmt.Errorf("drama/store: query pinned refs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		if strings.TrimSpace(raw) == "" || raw == "null" {
			continue
		}
		var bindings []api.ReferenceBinding
		if err := json.Unmarshal([]byte(raw), &bindings); err != nil {
			return false, fmt.Errorf("drama/store: pinned_refs_json is not a binding list: %w", err)
		}
		for _, binding := range bindings {
			if binding.ResourceID == resourceID {
				return true, nil
			}
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("drama/store: read pinned refs: %w", err)
	}
	return false, nil
}

// manifestResourceRefs is the resource-bearing subset of a Drama package
// manifest: an import names its source archive, an export result names the
// stored archive resource (zip_resource_id). Both are real references to the
// assets resource row.
type manifestResourceRefs struct {
	SourceResourceID string `json:"source_resource_id"`
	ZipResourceID    string `json:"zip_resource_id"`
}

// packageManifestsContain answers whether one package manifest names the
// resource as its source or exported archive.
func (s *S) packageManifestsContain(ctx context.Context, pattern, resourceID string) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT manifest_json FROM drama_packages
 WHERE manifest_json LIKE ? ESCAPE '\'`, pattern)
	if err != nil {
		return false, fmt.Errorf("drama/store: query package manifests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var refs manifestResourceRefs
		if err := json.Unmarshal([]byte(raw), &refs); err != nil {
			return false, fmt.Errorf("drama/store: package manifest_json is not an object: %w", err)
		}
		if refs.SourceResourceID == resourceID || refs.ZipResourceID == resourceID {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("drama/store: read package manifests: %w", err)
	}
	return false, nil
}
