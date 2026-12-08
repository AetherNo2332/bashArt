package ecommercecatalog

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// Reference is one uploaded product, model, style or competitor image.
type Reference struct {
	ResourceID string `json:"resourceId"`
	Role       string `json:"role"`
	CatalogID  string `json:"catalogId,omitempty"`
	Name       string `json:"name,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

// Sku is one sellable variant and the number of planned images it needs.
type Sku struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Color      string `json:"color"`
	Spec       string `json:"spec"`
	Packaging  string `json:"packaging"`
	Claims     string `json:"claims"`
	Price      string `json:"price"`
	ResourceID string `json:"resourceId,omitempty"`
	Count      int    `json:"count"`
}

// CreativeOptions narrows the copy and styling rules for one run.
type CreativeOptions struct {
	TextMode           string `json:"textMode"`
	CopyTone           string `json:"copyTone"`
	FontStyle          string `json:"fontStyle"`
	ColorRhythm        string `json:"colorRhythm"`
	InformationDensity string `json:"informationDensity"`
	LayoutStyle        string `json:"layoutStyle"`
}

// Draft is the seller-confirmed product brief and generation settings stored
// with an ecommerce project.
type Draft struct {
	ProductName              string            `json:"productName"`
	Category                 string            `json:"category"`
	Brand                    string            `json:"brand"`
	Description              string            `json:"description"`
	Claims                   string            `json:"claims"`
	Materials                string            `json:"materials"`
	Colors                   string            `json:"colors"`
	Specifications           string            `json:"specifications"`
	Packaging                string            `json:"packaging"`
	Dimensions               string            `json:"dimensions"`
	Audience                 string            `json:"audience"`
	Scene                    string            `json:"scene"`
	PricePosition            string            `json:"pricePosition"`
	LockedDetails            string            `json:"lockedDetails"`
	Platform                 string            `json:"platform"`
	Region                   string            `json:"region"`
	ImageType                string            `json:"imageType"`
	Count                    int               `json:"count"`
	Language                 string            `json:"language"`
	NoText                   bool              `json:"noText"`
	AgentModel               string            `json:"agentModel"`
	ImageModel               string            `json:"imageModel"`
	Ratio                    string            `json:"ratio"`
	Resolution               string            `json:"resolution"`
	Style                    string            `json:"style"`
	StylePrompt              string            `json:"stylePrompt"`
	Fidelity                 string            `json:"fidelity"`
	Instruction              string            `json:"instruction"`
	SkillIDs                 []string          `json:"skillIds,omitempty"`
	ModelEnabled             bool              `json:"modelEnabled"`
	PrimaryModelResourceID   string            `json:"primaryModelResourceId,omitempty"`
	PlanningTaskID           string            `json:"planningTaskId,omitempty"`
	DirectionsTaskID         string            `json:"directionsTaskId,omitempty"`
	CreativeRecommendationID string            `json:"creativeRecommendationId,omitempty"`
	CreativeDirectionID      string            `json:"creativeDirectionId,omitempty"`
	TypeOptions              map[string]string `json:"typeOptions,omitempty"`
	CloneOptions             map[string]string `json:"cloneOptions,omitempty"`
	CreativeOptions          *CreativeOptions  `json:"creativeOptions,omitempty"`
	ReferenceMode            string            `json:"referenceMode,omitempty"`
	LayoutReferenceID        string            `json:"layoutReferenceId,omitempty"`
	References               []Reference       `json:"references"`
	LayoutReferences         []Reference       `json:"layoutReferences"`
	Skus                     []Sku             `json:"skus"`
}

// SaveProjectRequest is the project save payload.
type SaveProjectRequest struct {
	Revision int64                `json:"revision"`
	Name     string               `json:"name"`
	Draft    Draft                `json:"draft"`
	Plan     *model.EcommercePlan `json:"plan,omitempty"`
	// Round-aware clients opt in explicitly. Legacy clients leave these empty
	// and keep the original whole-plan contract byte for byte.
	HistoryMode   string `json:"historyMode,omitempty"`
	AdvanceRound  bool   `json:"advanceRound,omitempty"`
	ActiveRoundID string `json:"activeRoundId,omitempty"`
}

// DeleteProjectsRequest is the bulk delete payload. ExpectedTotal is the
// caller's view of the selection size and is required.
type DeleteProjectsRequest struct {
	IDs           []string `json:"ids"`
	All           bool     `json:"all"`
	ExpectedTotal *int64   `json:"expectedTotal"`
}

// ValidReferenceRole reports whether role is a supported product reference.
func ValidReferenceRole(role string) bool {
	switch role {
	case "primary", "detail", "sku", "style", "logo", "package", "competitor", "model":
		return true
	}
	return false
}

// IsLayoutRole reports whether role may only appear in the separated layout
// reference list.
func IsLayoutRole(role string) bool {
	return role == "style" || role == "competitor"
}

// LayoutSources resolves the layout references of a draft. A nil group is an
// older request: only an explicitly selected legacy source, or old style and
// competitor entries, can participate in that compatibility path.
func LayoutSources(draft Draft) []Reference {
	if draft.LayoutReferences != nil {
		return draft.LayoutReferences
	}
	if draft.LayoutReferenceID != "" {
		for _, reference := range draft.References {
			if reference.ResourceID == draft.LayoutReferenceID && reference.Role != "model" && reference.Role != "logo" {
				return []Reference{reference}
			}
		}
		return nil
	}
	var sources []Reference
	for _, reference := range draft.References {
		if IsLayoutRole(reference.Role) {
			sources = append(sources, reference)
		}
	}
	return sources
}

// ValidateCreativeOptions checks every persisted creative option against the
// values planning understands.
func ValidateCreativeOptions(options *CreativeOptions) error {
	if options == nil {
		return nil
	}
	fields := []struct {
		label   string
		value   string
		allowed []string
	}{
		{"图中文字", options.TextMode, []string{"auto", "rich", "concise", "none"}},
		{"文案语气", options.CopyTone, []string{"professional", "brand", "lifestyle", "technical", "editorial", "campaign"}},
		{"字体风格", options.FontStyle, []string{"auto", "modern-sans", "geometric", "editorial-serif", "rounded", "display"}},
		{"色彩节奏", options.ColorRhythm, []string{"unified", "tonal", "alternating", "contrast", "scene"}},
		{"信息密度", options.InformationDensity, []string{"auto", "airy", "balanced", "detailed"}},
		{"版式风格", options.LayoutStyle, []string{"auto", "editorial", "feature-cards", "immersive", "minimal", "comparison"}},
	}
	for _, field := range fields {
		valid := field.value == ""
		for _, value := range field.allowed {
			valid = valid || field.value == value
		}
		if !valid {
			return errors.New(field.label + "选项无效，请重新选择")
		}
	}
	return nil
}

// ValidateActivePlan failures. Callers map these to transport errors instead
// of parsing messages.
var (
	ErrPlanInlineHistory = errors.New("ecommerce plan must not inline previous rounds")
	ErrPlanImageID       = errors.New("ecommerce plan image ids must be unique and non-empty")
)

// ValidateActivePlan enforces the round-aware plan contract: no inline
// history and unique, non-empty image IDs. The caller maps the error to its
// own transport error; the rule itself is domain-owned.
func ValidateActivePlan(plan *model.EcommercePlan) error {
	if plan == nil {
		return nil
	}
	if len(plan.PreviousImages) > 0 {
		return ErrPlanInlineHistory
	}
	seen := make(map[string]bool, len(plan.Images))
	for _, image := range plan.Images {
		if image.ID == "" || seen[image.ID] {
			return ErrPlanImageID
		}
		seen[image.ID] = true
	}
	return nil
}

// ActivePlanJSON drops inline history from a stored plan for the bounded
// active-round view.
func ActivePlanJSON(planJSON string) string {
	var plan model.EcommercePlan
	if json.Unmarshal([]byte(planJSON), &plan) != nil || len(plan.PreviousImages) == 0 {
		return planJSON
	}
	plan.PreviousImages = nil
	raw, err := json.Marshal(plan)
	if err != nil {
		return planJSON
	}
	return string(raw)
}

// RoundView is the bounded, client-facing view of one archived round.
type RoundView struct {
	ID         string               `json:"id"`
	ProjectID  string               `json:"projectId"`
	Ordinal    int                  `json:"ordinal"`
	ImageCount int                  `json:"imageCount"`
	Version    int64                `json:"version"`
	CreatedAt  time.Time            `json:"createdAt"`
	UpdatedAt  time.Time            `json:"updatedAt"`
	Plan       *model.EcommercePlan `json:"plan"`
}

// RoundPageResult is one page of archived rounds.
type RoundPageResult struct {
	Rounds  []RoundView `json:"rounds"`
	Total   int64       `json:"total"`
	HasMore bool        `json:"hasMore"`
}

// RoundConversion reports the result of converting inline history to rounds.
type RoundConversion struct {
	CreatedRounds int   `json:"createdRounds"`
	TotalRounds   int64 `json:"totalRounds"`
	TotalImages   int64 `json:"totalImages"`
}

// RoundImageUpdateRequest updates or removes one image of an archived round.
type RoundImageUpdateRequest struct {
	Version int64                    `json:"version"`
	Image   *model.EcommercePlanTask `json:"image,omitempty"`
	Remove  bool                     `json:"remove"`
}

// RoundPageMax and RoundPageDefault bound history pagination.
const (
	RoundPageMax     = 20
	RoundPageDefault = 10
)

// RoundViewFrom projects a stored round. Inline history is never exposed.
func RoundViewFrom(round *model.EcommerceRound) RoundView {
	view := RoundView{
		ID:         round.ID,
		ProjectID:  round.ProjectID,
		Ordinal:    round.Ordinal,
		ImageCount: round.ImageCount,
		Version:    round.Version,
		CreatedAt:  round.CreatedAt,
		UpdatedAt:  round.UpdatedAt,
	}
	var plan model.EcommercePlan
	if json.Unmarshal([]byte(round.PlanJSON), &plan) == nil {
		plan.PreviousImages = nil
		for i := range plan.Images {
			plan.Images[i].RoundID = round.ID
		}
		view.Plan = &plan
	}
	return view
}

// NormalizeProjectName trims the requested name and falls back to the product
// name and then to the default. It rejects overlong names.
func NormalizeProjectName(name, productName string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(productName)
	}
	if name == "" {
		name = "未命名商品"
	}
	if len(name) > 160 {
		return "", false
	}
	return name, true
}
