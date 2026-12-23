// Package internal holds pure validation rules for the curation invariant.
package internal

import (
	"fmt"
	"strings"

	"bashart/backend/capability/skills/api"
)

// Invalid wraps a curation validation error under api.ErrInvalidRequest.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// ValidateAndNormalize checks roots, categories and assignments and populates
// missing IDs via mintID.
func ValidateAndNormalize(in api.UpdateCurationInput, mintID func() (string, error)) (api.UpdateCurationInput, error) {
	if in.ExpectedRevision < 0 {
		return api.UpdateCurationInput{}, Invalid("expected_revision must not be negative")
	}

	rootTags := make(map[string]bool, len(in.Roots))
	roots := make([]api.CurationRoot, 0, len(in.Roots))
	for _, r := range in.Roots {
		tag := strings.TrimSpace(r.RootTag)
		label := strings.TrimSpace(r.Label)
		if tag == "" {
			return api.UpdateCurationInput{}, Invalid("curation root_tag is required")
		}
		if label == "" {
			return api.UpdateCurationInput{}, Invalid("curation root label is required for %q", tag)
		}
		if rootTags[tag] {
			return api.UpdateCurationInput{}, Invalid("duplicate curation root_tag %q", tag)
		}
		rootTags[tag] = true
		id := strings.TrimSpace(r.ID)
		if id == "" {
			var err error
			id, err = mintID()
			if err != nil {
				return api.UpdateCurationInput{}, err
			}
		}
		roots = append(roots, api.CurationRoot{
			ID:        id,
			RootTag:   tag,
			Label:     label,
			Icon:      strings.TrimSpace(r.Icon),
			SortOrder: r.SortOrder,
			Enabled:   r.Enabled,
		})
	}

	catRoots := make(map[string]string, len(in.Categories))
	categories := make([]api.CurationCategory, 0, len(in.Categories))
	for _, c := range in.Categories {
		tag := strings.TrimSpace(c.RootTag)
		name := strings.TrimSpace(c.Name)
		if !rootTags[tag] {
			return api.UpdateCurationInput{}, Invalid("curation category %q references unknown root_tag %q", name, tag)
		}
		if name == "" {
			return api.UpdateCurationInput{}, Invalid("curation category name is required")
		}
		id := strings.TrimSpace(c.ID)
		if id == "" {
			var err error
			id, err = mintID()
			if err != nil {
				return api.UpdateCurationInput{}, err
			}
		}
		if _, dup := catRoots[id]; dup {
			return api.UpdateCurationInput{}, Invalid("duplicate curation category id %q", id)
		}
		catRoots[id] = tag
		categories = append(categories, api.CurationCategory{
			ID:        id,
			RootTag:   tag,
			Name:      name,
			SortOrder: c.SortOrder,
			Enabled:   c.Enabled,
		})
	}

	seenAssign := make(map[string]bool, len(in.Assignments))
	assignments := make([]api.CurationAssignment, 0, len(in.Assignments))
	for _, a := range in.Assignments {
		skillID := strings.TrimSpace(a.SkillID)
		tag := strings.TrimSpace(a.RootTag)
		catID := strings.TrimSpace(a.CategoryID)
		if skillID == "" {
			return api.UpdateCurationInput{}, Invalid("curation assignment skill_id is required")
		}
		if !rootTags[tag] {
			return api.UpdateCurationInput{}, Invalid("curation assignment references unknown root_tag %q", tag)
		}
		if catID != "" {
			ownerRoot, ok := catRoots[catID]
			if !ok || ownerRoot != tag {
				return api.UpdateCurationInput{}, Invalid("curation assignment category_id %q does not belong to root_tag %q", catID, tag)
			}
		}
		key := skillID + "\x00" + tag + "\x00" + catID
		if seenAssign[key] {
			continue
		}
		seenAssign[key] = true
		assignments = append(assignments, api.CurationAssignment{
			SkillID:    skillID,
			RootTag:    tag,
			CategoryID: catID,
		})
	}

	return api.UpdateCurationInput{
		ExpectedRevision: in.ExpectedRevision,
		Roots:            roots,
		Categories:       categories,
		Assignments:      assignments,
	}, nil
}
