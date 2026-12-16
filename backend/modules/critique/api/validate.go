package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type fingerprintInput struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Version     string `json:"version"`
	Fingerprint string `json:"fingerprint"`
	ContentType string `json:"content_type"`
}

type fingerprintDocument struct {
	Inputs []fingerprintInput `json:"inputs"`
}

// FingerprintInputs is the canonical input fingerprint of a review snapshot:
// inputs sorted by id, hashed as canonical JSON. The source adapter must set
// ReviewSnapshot.InputFingerprint to this value; the domain recomputes it
// before starting any work so a frame that lies about its inputs is refused.
func FingerprintInputs(inputs []ReviewInput) string {
	ordered := make([]fingerprintInput, 0, len(inputs))
	for _, input := range inputs {
		ordered = append(ordered, fingerprintInput{
			ID:          input.ID,
			Kind:        input.Kind,
			Version:     input.Version,
			Fingerprint: input.Fingerprint,
			ContentType: input.ContentType,
		})
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	body, _ := json.Marshal(fingerprintDocument{Inputs: ordered})
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ValidateSnapshot checks the frozen read the source adapter returned against
// the source the caller asked for. requested.Version == "" asks for the current
// version: the returned concrete version is accepted and becomes the pin.
func ValidateSnapshot(requested SourceRef, snap ReviewSnapshot) error {
	if snap.Source.Scope != requested.Scope || snap.Source.ObjectID != requested.ObjectID ||
		snap.Source.Kind != requested.Kind {
		return fmt.Errorf("%w: snapshot source does not match the requested object", ErrInvalid)
	}
	if strings.TrimSpace(snap.Source.Version) == "" {
		return fmt.Errorf("%w: snapshot source version is empty", ErrInvalid)
	}
	if requested.Version != "" && snap.Source.Version != requested.Version {
		return fmt.Errorf("%w: snapshot source version %q does not match the requested version %q",
			ErrInvalid, snap.Source.Version, requested.Version)
	}
	if len(snap.Inputs) == 0 {
		return fmt.Errorf("%w: review snapshot has no inputs", ErrSourceMissing)
	}
	seen := make(map[string]struct{}, len(snap.Inputs))
	for i, input := range snap.Inputs {
		if strings.TrimSpace(input.ID) == "" || strings.TrimSpace(input.Version) == "" ||
			strings.TrimSpace(input.Fingerprint) == "" {
			return fmt.Errorf("%w: inputs[%d] must carry id, version and fingerprint", ErrInvalid, i)
		}
		if input.Kind != SourceKindImage {
			return fmt.Errorf("%w: inputs[%d].kind must be %q", ErrInvalid, i, SourceKindImage)
		}
		if _, dup := seen[input.ID]; dup {
			return fmt.Errorf("%w: inputs[%d] duplicates input id %q", ErrInvalid, i, input.ID)
		}
		seen[input.ID] = struct{}{}
		if token := ForbiddenReference(input.ID); token != "" {
			return fmt.Errorf("%w: inputs[%d].id carries a forbidden reference", ErrInvalid, i)
		}
	}
	if snap.InputFingerprint != FingerprintInputs(snap.Inputs) {
		return fmt.Errorf("%w: snapshot input fingerprint does not match its inputs", ErrInvalid)
	}
	return nil
}

// StaleReasons lists why a report no longer matches the current snapshot and
// the active rubric version. An empty list means the report is still current.
func StaleReasons(report CritiqueReport, current ReviewSnapshot, rubricVersion string) []string {
	reasons := make([]string, 0, 4)
	if report.Source.Scope != current.Source.Scope || report.Source.ObjectID != current.Source.ObjectID ||
		report.Source.Kind != current.Source.Kind {
		reasons = append(reasons, "source_changed")
	}
	if report.Source.Version != current.Source.Version {
		reasons = append(reasons, "source_version_changed")
	}
	if report.InputFingerprint != current.InputFingerprint {
		reasons = append(reasons, "input_changed")
	}
	if report.RubricVersion != rubricVersion {
		reasons = append(reasons, "rubric_changed")
	}
	return reasons
}

// ForbiddenReference returns the matched token when text carries a URL scheme,
// inline data, or an obvious bearer credential. Report bodies and prompts must
// carry IDs and prose only, never image bytes, signed URLs or credentials.
func ForbiddenReference(text string) string {
	lower := strings.ToLower(text)
	for _, token := range []string{"http://", "https://", "data:", "blob:", "file://", "bearer ", "authorization:"} {
		if strings.Contains(lower, token) {
			return token
		}
	}
	return ""
}
