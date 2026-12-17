// Package report owns the critique output contract: strict validation of the
// scene judgement and specialized reviews, normalization of locations (evidence
// insufficient is downgraded to global), deterministic aggregation into the
// immutable report payload and round-trip validation of that payload.
package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/rubric"
)

const (
	MaxIssuesPerReview    = 20
	MaxStrengthsPerReview = 10
)

func invalid(path, detail string) error {
	return fmt.Errorf("%w: %s: %s", api.ErrInvalidOutput, path, detail)
}

func decodeStrict(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: invalid json: %v", api.ErrInvalidOutput, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: trailing content after json value", api.ErrInvalidOutput)
	}
	return nil
}

func checkText(path, value string, maxRunes int) error {
	if strings.TrimSpace(value) == "" {
		return invalid(path, "must not be empty")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return invalid(path, fmt.Sprintf("must be at most %d characters", maxRunes))
	}
	if token := api.ForbiddenReference(value); token != "" {
		return invalid(path, "must not carry a URL scheme or credential reference")
	}
	return nil
}

// DecodeScene validates one scene-step checkpoint against the rubric.
func DecodeScene(raw []byte, r api.Rubric) (api.SceneJudgement, error) {
	var scene api.SceneJudgement
	if err := decodeStrict(raw, &scene); err != nil {
		return api.SceneJudgement{}, err
	}
	if err := validateScene(scene, r); err != nil {
		return api.SceneJudgement{}, err
	}
	return scene, nil
}

func validateScene(scene api.SceneJudgement, r api.Rubric) error {
	found := false
	for _, s := range r.Scenes {
		if s.ID == scene.Scene {
			found = true
			break
		}
	}
	if !found {
		return invalid("scene.scene", fmt.Sprintf("must be one of the rubric scenes, got %q", scene.Scene))
	}
	if math.IsNaN(scene.Confidence) || math.IsInf(scene.Confidence, 0) ||
		scene.Confidence < 0 || scene.Confidence > 1 {
		return invalid("scene.confidence", "must be between 0 and 1")
	}
	return checkText("scene.reason", scene.Reason, 1000)
}

// DecodeDimension validates one specialized-review checkpoint and returns the
// normalized review: empty nested dimension is filled, and a finding whose
// evidence is insufficient is downgraded to a global location.
func DecodeDimension(raw []byte, r api.Rubric, dimension string) (api.DimensionReview, error) {
	var review api.DimensionReview
	if err := decodeStrict(raw, &review); err != nil {
		return api.DimensionReview{}, err
	}
	if err := validateDimensionReview(&review, dimension); err != nil {
		return api.DimensionReview{}, err
	}
	return review, nil
}

func validateDimensionReview(review *api.DimensionReview, dimension string) error {
	if strings.TrimSpace(review.Dimension) == "" {
		review.Dimension = dimension
	}
	if review.Dimension != dimension {
		return invalid("reviews.dimension", fmt.Sprintf("must equal the reviewed dimension %q", dimension))
	}
	switch review.Verdict {
	case api.VerdictPass, api.VerdictConcern, api.VerdictFail:
	default:
		return invalid("reviews.verdict", "must be pass, concern or fail")
	}
	if review.Summary != "" {
		if err := checkText("reviews.summary", review.Summary, 1500); err != nil {
			return err
		}
	}
	if len(review.Strengths) > MaxStrengthsPerReview {
		return invalid("reviews.strengths", fmt.Sprintf("must be at most %d entries", MaxStrengthsPerReview))
	}
	if len(review.Issues) > MaxIssuesPerReview {
		return invalid("reviews.issues", fmt.Sprintf("must be at most %d entries", MaxIssuesPerReview))
	}
	for i := range review.Strengths {
		path := fmt.Sprintf("reviews.strengths[%d]", i)
		strength := &review.Strengths[i]
		if strength.Dimension == "" {
			strength.Dimension = dimension
		}
		if strength.Dimension != dimension {
			return invalid(path+".dimension", "must equal the reviewed dimension")
		}
		if err := checkText(path+".title", strength.Title, 200); err != nil {
			return err
		}
		if err := checkText(path+".reason", strength.Reason, 1000); err != nil {
			return err
		}
	}
	seen := make(map[string]struct{}, len(review.Issues))
	for i := range review.Issues {
		path := fmt.Sprintf("reviews.issues[%d]", i)
		issue := &review.Issues[i]
		if issue.Dimension == "" {
			issue.Dimension = dimension
		}
		if issue.Dimension != dimension {
			return invalid(path+".dimension", "must equal the reviewed dimension")
		}
		if strings.TrimSpace(issue.ID) == "" || utf8.RuneCountInString(issue.ID) > 64 {
			return invalid(path+".id", "must be 1..64 characters")
		}
		if _, dup := seen[issue.ID]; dup {
			return invalid(path+".id", fmt.Sprintf("duplicates issue id %q in this review", issue.ID))
		}
		seen[issue.ID] = struct{}{}
		switch issue.Severity {
		case api.SeverityCritical, api.SeverityMajor, api.SeverityMinor:
		default:
			return invalid(path+".severity", "must be critical, major or minor")
		}
		switch issue.Evidence {
		case api.EvidenceStrong, api.EvidenceModerate, api.EvidenceInsufficient:
		default:
			return invalid(path+".evidence", "must be strong, moderate or insufficient")
		}
		if err := checkText(path+".title", issue.Title, 200); err != nil {
			return err
		}
		if err := checkText(path+".reason", issue.Reason, 2000); err != nil {
			return err
		}
		if err := checkText(path+".next_step", issue.NextStep, 1000); err != nil {
			return err
		}
		if err := checkText(path+".recheck", issue.Recheck, 500); err != nil {
			return err
		}
		location, err := normalizeLocation(path+".location", issue.Location, issue.Evidence)
		if err != nil {
			return err
		}
		issue.Location = location
	}
	switch review.Verdict {
	case api.VerdictPass:
		if len(review.Issues) != 0 {
			return invalid("reviews.verdict", "pass must not carry issues")
		}
	case api.VerdictConcern, api.VerdictFail:
		if len(review.Issues) == 0 {
			return invalid("reviews.issues", fmt.Sprintf("%s must carry at least one issue", review.Verdict))
		}
	}
	return nil
}

func normalizeLocation(path string, location api.Location, evidence string) (api.Location, error) {
	switch location.Scope {
	case api.LocationGlobal:
		if location.Box != nil {
			return api.Location{}, invalid(path+".box", "must be omitted when scope is global")
		}
		return api.Location{Scope: api.LocationGlobal}, nil
	case api.LocationBox:
		if location.Box == nil {
			return api.Location{}, invalid(path+".box", "is required when scope is box")
		}
		b := *location.Box
		for _, v := range []struct {
			name  string
			value float64
		}{
			{"x", b.X}, {"y", b.Y}, {"width", b.Width}, {"height", b.Height},
		} {
			if math.IsNaN(v.value) || math.IsInf(v.value, 0) || v.value < 0 || v.value > 1 {
				return api.Location{}, invalid(path+".box."+v.name, "must be between 0 and 1")
			}
		}
		if b.Width <= 0 || b.Height <= 0 {
			return api.Location{}, invalid(path+".box", "width and height must be greater than 0")
		}
		const epsilon = 1e-9
		if b.X+b.Width > 1+epsilon || b.Y+b.Height > 1+epsilon {
			return api.Location{}, invalid(path+".box", "must lie inside the image (x+width<=1 and y+height<=1)")
		}
		if evidence == api.EvidenceInsufficient {
			return api.Location{Scope: api.LocationGlobal}, nil
		}
		return api.Location{Scope: api.LocationBox, Box: &b}, nil
	default:
		return api.Location{}, invalid(path+".scope", "must be box or global")
	}
}

// Aggregate combines the validated scene judgement and the specialized reviews
// of the selected dimensions into the immutable report payload: strengths,
// priority issues, suggestions and the summary are all derived deterministically.
func Aggregate(r api.Rubric, intent api.ReviewIntent, scene api.SceneJudgement,
	reviews []api.DimensionReview) (api.ReportPayload, error) {
	if err := validateScene(scene, r); err != nil {
		return api.ReportPayload{}, err
	}
	dims, err := rubric.ForScene(r, scene.Scene)
	if err != nil {
		return api.ReportPayload{}, fmt.Errorf("%w: %v", api.ErrInvalidOutput, err)
	}
	if len(reviews) != len(dims) {
		return api.ReportPayload{}, invalid("reviews",
			fmt.Sprintf("scene %q needs %d specialized reviews, got %d", scene.Scene, len(dims), len(reviews)))
	}
	byDimension := make(map[string]api.DimensionReview, len(reviews))
	for i := range reviews {
		review := reviews[i]
		if err := validateDimensionReview(&review, review.Dimension); err != nil {
			return api.ReportPayload{}, err
		}
		if strings.TrimSpace(review.Dimension) == "" {
			return api.ReportPayload{}, invalid("reviews.dimension", "must not be empty")
		}
		if _, dup := byDimension[review.Dimension]; dup {
			return api.ReportPayload{}, invalid("reviews", fmt.Sprintf("duplicates review for dimension %q", review.Dimension))
		}
		byDimension[review.Dimension] = review
	}
	ordered := make([]api.DimensionReview, 0, len(dims))
	for _, d := range dims {
		review, ok := byDimension[d.ID]
		if !ok {
			return api.ReportPayload{}, invalid("reviews", fmt.Sprintf("missing specialized review for dimension %q", d.ID))
		}
		ordered = append(ordered, review)
	}
	for dimension := range byDimension {
		found := false
		for _, d := range dims {
			if d.ID == dimension {
				found = true
				break
			}
		}
		if !found {
			return api.ReportPayload{}, invalid("reviews", fmt.Sprintf("dimension %q is not selected by scene %q", dimension, scene.Scene))
		}
	}
	order := make(map[string]int, len(dims))
	for i, d := range dims {
		order[d.ID] = i
	}
	strengths := make([]api.Strength, 0, 8)
	issues := make([]api.Finding, 0, 8)
	seenIDs := make(map[string]struct{})
	for _, review := range ordered {
		strengths = append(strengths, review.Strengths...)
		for _, issue := range review.Issues {
			if _, dup := seenIDs[issue.ID]; dup {
				return api.ReportPayload{}, invalid("reviews.issues", fmt.Sprintf("duplicates issue id %q across reviews", issue.ID))
			}
			seenIDs[issue.ID] = struct{}{}
			issues = append(issues, issue)
		}
	}
	sort.SliceStable(issues, func(i, j int) bool {
		ri, rj := severityRank(issues[i].Severity), severityRank(issues[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if order[issues[i].Dimension] != order[issues[j].Dimension] {
			return order[issues[i].Dimension] < order[issues[j].Dimension]
		}
		return issues[i].ID < issues[j].ID
	})
	suggestions := make([]api.Suggestion, 0, len(issues))
	counts := map[string]int{}
	for _, issue := range issues {
		counts[issue.Severity]++
		suggestions = append(suggestions, api.Suggestion{IssueID: issue.ID, Action: issue.NextStep, Recheck: issue.Recheck})
	}
	verdict := api.ReportVerdictStrong
	overall := "未发现优先问题，整体质量达到当前规则要求。"
	if counts[api.SeverityCritical] > 0 {
		verdict = api.ReportVerdictWeak
	}
	if counts[api.SeverityMajor] > 0 && verdict == api.ReportVerdictStrong {
		verdict = api.ReportVerdictFair
	}
	if len(issues) > 0 {
		overall = fmt.Sprintf("共 %d 项优先问题：严重 %d、重要 %d、次要 %d。",
			len(issues), counts[api.SeverityCritical], counts[api.SeverityMajor], counts[api.SeverityMinor])
	}
	return api.ReportPayload{
		SchemaVersion:  api.ReportSchemaV1,
		RubricVersion:  r.Version,
		Intent:         intent,
		Scene:          scene,
		Reviews:        ordered,
		Strengths:      strengths,
		PriorityIssues: issues,
		Suggestions:    suggestions,
		Summary: api.ReportSummary{
			Verdict:       verdict,
			Overall:       overall,
			CriticalCount: counts[api.SeverityCritical],
			MajorCount:    counts[api.SeverityMajor],
			MinorCount:    counts[api.SeverityMinor],
		},
	}, nil
}

func severityRank(severity string) int {
	switch severity {
	case api.SeverityCritical:
		return 0
	case api.SeverityMajor:
		return 1
	default:
		return 2
	}
}

// Marshal encodes the report payload.
func Marshal(payload api.ReportPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// Unmarshal decodes a persisted payload strictly and re-validates its shape.
func Unmarshal(raw []byte) (api.ReportPayload, error) {
	var payload api.ReportPayload
	if err := decodeStrict(raw, &payload); err != nil {
		return api.ReportPayload{}, err
	}
	if payload.SchemaVersion != api.ReportSchemaV1 {
		return api.ReportPayload{}, invalid("schema_version", fmt.Sprintf("must be %q", api.ReportSchemaV1))
	}
	if strings.TrimSpace(payload.RubricVersion) == "" {
		return api.ReportPayload{}, invalid("rubric_version", "must not be empty")
	}
	if len(payload.Reviews) == 0 {
		return api.ReportPayload{}, invalid("reviews", "must not be empty")
	}
	seen := make(map[string]struct{}, len(payload.Reviews))
	for i := range payload.Reviews {
		review := &payload.Reviews[i]
		if strings.TrimSpace(review.Dimension) == "" {
			return api.ReportPayload{}, invalid(fmt.Sprintf("reviews[%d].dimension", i), "must not be empty")
		}
		if _, dup := seen[review.Dimension]; dup {
			return api.ReportPayload{}, invalid("reviews", fmt.Sprintf("duplicates review for dimension %q", review.Dimension))
		}
		seen[review.Dimension] = struct{}{}
		if err := validateDimensionReview(review, review.Dimension); err != nil {
			return api.ReportPayload{}, err
		}
	}
	return payload, nil
}
