// Package internal implements static catalog JSON parsing, promotion-window
// filtering and RMB-to-microcredit conversion for capability/providercatalog.
package internal

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/foundation/outbound"
)

const (
	maxTagLabelRunes    = 16
	maxNameRunes        = 40
	maxSummaryRunes     = 80
	maxStepRunes        = 80
	maxPromoRunes       = 60
	maxKeyPatternChars  = 200
	maxKeyGuideSteps    = 6
	maxModelKeyChars    = 120
	maxDisplayNameRunes = 80
	maxDescriptionRunes = 200
	maxIconRunes        = 80
	maxPriceTiers       = 50
	maxPriceYuan        = 1_000_000
)

// ErrInvalidCatalog classifies a remote catalog that cannot be accepted.
var ErrInvalidCatalog = errors.New("providercatalog: invalid catalog document")

func validID(value string) bool {
	return regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`).MatchString(value)
}

func validTone(tone string) bool {
	switch tone {
	case "blue", "violet", "amber", "green", "pink", "red", "cyan", "neutral":
		return true
	}
	return false
}

func validCapability(value string) bool {
	switch value {
	case "text", "image", "video", "audio":
		return true
	}
	return false
}

func validBillingMode(value string) bool {
	switch value {
	case "fixed_request", "per_second", "token":
		return true
	}
	return false
}

type rawCatalog struct {
	SchemaVersion int           `json:"schemaVersion"`
	UpdatedAt     string        `json:"updatedAt"`
	Tags          []rawTag      `json:"tags"`
	Providers     []rawProvider `json:"providers"`
}

type rawTag struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Tone  string `json:"tone"`
}

type rawProvider struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Tags       []string      `json:"tags"`
	Logo       string        `json:"logo"`
	Summary    string        `json:"summary"`
	Website    string        `json:"website"`
	StartsAt   time.Time     `json:"startsAt"`
	EndsAt     time.Time     `json:"endsAt"`
	Permanent  bool          `json:"permanent"`
	Connection rawConnection `json:"connection"`
	KeyGuide   rawKeyGuide   `json:"keyGuide"`
	Models     []rawModel    `json:"models"`
}

type rawConnection struct {
	BaseURL string `json:"baseUrl"`
}

type rawKeyGuide struct {
	URL        string   `json:"url"`
	Steps      []string `json:"steps"`
	KeyPattern string   `json:"keyPattern"`
	Promo      string   `json:"promo"`
}

type rawModel struct {
	ModelKey         string         `json:"modelKey"`
	ProviderModelKey string         `json:"providerModelKey"`
	DisplayName      string         `json:"displayName"`
	Capability       string         `json:"capability"`
	Protocol         string         `json:"protocol"`
	Description      string         `json:"description"`
	Icon             string         `json:"icon"`
	PriceTiers       []rawPriceTier `json:"priceTiers"`
}

type rawPriceTier struct {
	Selector             map[string]any `json:"selector"`
	BillingMode          string         `json:"billingMode"`
	Cost                 float64        `json:"cost"`
	InputPerMillion      float64        `json:"inputPerMillion"`
	OutputPerMillion     float64        `json:"outputPerMillion"`
	CachedPerMillion     float64        `json:"cachedPerMillion"`
	CacheWritePerMillion float64        `json:"cacheWritePerMillion"`
}

// Parse decodes and validates a static catalog document. A malformed envelope
// or unsupported schemaVersion fails the whole parse so callers keep their
// previous snapshot; a single bad provider or model is dropped with a warning.
func Parse(body []byte, logoBase string) (*api.CatalogSnapshot, []string, error) {
	if len(body) == 0 || len(body) > api.MaxCatalogBytes {
		return nil, nil, fmt.Errorf("%w: catalog body size out of bounds", ErrInvalidCatalog)
	}
	var raw rawCatalog
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidCatalog, err)
	}
	if raw.SchemaVersion != api.SchemaVersion {
		return nil, nil, fmt.Errorf("%w: unsupported schemaVersion %d", ErrInvalidCatalog, raw.SchemaVersion)
	}
	snapshot := &api.CatalogSnapshot{
		UpdatedAt: strings.TrimSpace(raw.UpdatedAt),
		Tags:      []api.Tag{},
		Providers: []api.Provider{},
	}
	knownTags := map[string]bool{}
	warnings := []string{}
	for _, item := range raw.Tags {
		tag := api.Tag{
			ID:    strings.TrimSpace(item.ID),
			Label: strings.TrimSpace(item.Label),
			Tone:  strings.TrimSpace(item.Tone),
		}
		if !validID(tag.ID) || tag.Label == "" || len([]rune(tag.Label)) > maxTagLabelRunes || knownTags[tag.ID] {
			warnings = append(warnings, "ignored invalid tag: "+tag.ID)
			continue
		}
		if !validTone(tag.Tone) {
			tag.Tone = "neutral"
		}
		knownTags[tag.ID] = true
		snapshot.Tags = append(snapshot.Tags, tag)
	}
	seen := map[string]bool{}
	for index, item := range raw.Providers {
		if len(snapshot.Providers) >= api.MaxProviders {
			warnings = append(warnings, "provider limit reached; remaining providers ignored")
			break
		}
		provider, providerWarnings, err := normalizeProvider(item, knownTags, logoBase)
		warnings = append(warnings, providerWarnings...)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("ignored provider #%d %q: %v", index+1, item.ID, err))
			continue
		}
		if seen[provider.ID] {
			warnings = append(warnings, "ignored duplicate provider: "+provider.ID)
			continue
		}
		seen[provider.ID] = true
		snapshot.Providers = append(snapshot.Providers, provider)
	}
	return snapshot, warnings, nil
}

func normalizeProvider(p rawProvider, knownTags map[string]bool, logoBase string) (api.Provider, []string, error) {
	warnings := []string{}
	result := api.Provider{
		ID:        strings.TrimSpace(p.ID),
		Name:      strings.TrimSpace(p.Name),
		Tags:      []string{},
		Logo:      resolveLogo(p.Logo, logoBase),
		Summary:   truncate(strings.TrimSpace(p.Summary), maxSummaryRunes),
		Website:   "",
		StartsAt:  p.StartsAt.UTC().Format(time.RFC3339),
		EndsAt:    p.EndsAt.UTC().Format(time.RFC3339),
		Permanent: p.Permanent,
		KeyGuide: api.KeyGuide{
			Steps:      []string{},
			KeyPattern: strings.TrimSpace(p.KeyGuide.KeyPattern),
			Promo:      truncate(strings.TrimSpace(p.KeyGuide.Promo), maxPromoRunes),
		},
		Models: []api.Model{},
	}
	if !validID(result.ID) {
		return result, warnings, errors.New("id must be lowercase alphanumeric with hyphens")
	}
	if result.Name == "" || len([]rune(result.Name)) > maxNameRunes {
		return result, warnings, errors.New("name is required and must be at most 40 runes")
	}
	if p.StartsAt.IsZero() || (!p.Permanent && (p.EndsAt.IsZero() || !p.EndsAt.After(p.StartsAt))) {
		return result, warnings, errors.New("startsAt/endsAt are required and endsAt must follow startsAt")
	}
	baseURL, err := httpsBaseURL(p.Connection.BaseURL)
	if err != nil {
		return result, warnings, fmt.Errorf("connection.baseUrl: %w", err)
	}
	result.BaseURL = baseURL
	if p.Website != "" {
		if website, urlErr := httpsOptionalURL(p.Website); urlErr == nil {
			result.Website = website
		} else {
			warnings = append(warnings, result.ID+": ignored invalid website")
		}
	}
	if p.KeyGuide.URL != "" {
		if guideURL, urlErr := httpsOptionalURL(p.KeyGuide.URL); urlErr == nil {
			result.KeyGuide.URL = guideURL
		} else {
			warnings = append(warnings, result.ID+": ignored invalid keyGuide.url")
		}
	}
	for _, step := range p.KeyGuide.Steps {
		step = truncate(strings.TrimSpace(step), maxStepRunes)
		if step != "" && len(result.KeyGuide.Steps) < maxKeyGuideSteps {
			result.KeyGuide.Steps = append(result.KeyGuide.Steps, step)
		}
	}
	if result.KeyGuide.KeyPattern != "" {
		if len(result.KeyGuide.KeyPattern) > maxKeyPatternChars {
			warnings = append(warnings, result.ID+": ignored overlong keyGuide.keyPattern")
			result.KeyGuide.KeyPattern = ""
		} else if _, compileErr := regexp.Compile(result.KeyGuide.KeyPattern); compileErr != nil {
			warnings = append(warnings, result.ID+": ignored invalid keyGuide.keyPattern")
			result.KeyGuide.KeyPattern = ""
		}
	}
	for _, tag := range p.Tags {
		tag = strings.TrimSpace(tag)
		if knownTags[tag] && !contains(result.Tags, tag) {
			result.Tags = append(result.Tags, tag)
		}
	}
	seenModels := map[string]bool{}
	for _, rawModel := range p.Models {
		if len(result.Models) >= api.MaxRecommendedModels {
			warnings = append(warnings, result.ID+": recommended model limit reached; remaining models ignored")
			break
		}
		model, modelErr := normalizeModel(rawModel)
		if modelErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: ignored model %q: %v", result.ID, rawModel.ModelKey, modelErr))
			continue
		}
		key := strings.ToLower(model.ModelKey)
		if seenModels[key] {
			continue
		}
		seenModels[key] = true
		result.Models = append(result.Models, model)
	}
	if len(result.Models) == 0 {
		return result, warnings, errors.New("no valid recommended models")
	}
	return result, warnings, nil
}

func normalizeModel(m rawModel) (api.Model, error) {
	result := api.Model{
		ModelKey:         trimModelPrefix(strings.TrimSpace(m.ModelKey)),
		ProviderModelKey: trimModelPrefix(strings.TrimSpace(m.ProviderModelKey)),
		DisplayName:      truncate(strings.TrimSpace(m.DisplayName), maxDisplayNameRunes),
		Capability:       strings.ToLower(strings.TrimSpace(m.Capability)),
		Protocol:         strings.TrimSpace(m.Protocol),
		Description:      truncate(strings.TrimSpace(m.Description), maxDescriptionRunes),
		Icon:             truncate(strings.TrimSpace(m.Icon), maxIconRunes),
		PriceTiers:       []api.PriceTier{},
	}
	if result.ModelKey == "" || len(result.ModelKey) > maxModelKeyChars {
		return result, errors.New("modelKey is required and must be at most 120 chars")
	}
	if result.ProviderModelKey == "" {
		result.ProviderModelKey = result.ModelKey
	}
	if len(result.ProviderModelKey) > maxModelKeyChars {
		return result, errors.New("providerModelKey exceeds 120 chars")
	}
	if result.DisplayName == "" {
		result.DisplayName = result.ModelKey
	}
	if !validCapability(result.Capability) {
		return result, errors.New("capability must be text, image, video or audio")
	}
	if result.Protocol == "" || len(result.Protocol) > maxModelKeyChars {
		return result, errors.New("protocol is required and must be at most 120 chars")
	}
	if len(m.PriceTiers) == 0 || len(m.PriceTiers) > maxPriceTiers {
		return result, errors.New("priceTiers must hold 1 to 50 entries")
	}
	for _, tier := range m.PriceTiers {
		mode := strings.TrimSpace(tier.BillingMode)
		if mode == "" {
			mode = "fixed_request"
		}
		if !validBillingMode(mode) {
			return result, errors.New("billingMode must be fixed_request, per_second or token")
		}
		prices := []float64{tier.Cost, tier.InputPerMillion, tier.OutputPerMillion, tier.CachedPerMillion, tier.CacheWritePerMillion}
		for _, value := range prices {
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > maxPriceYuan {
				return result, errors.New("price must be finite and within 0..1000000 CNY")
			}
		}
		selector := tier.Selector
		if selector == nil {
			selector = map[string]any{}
		}
		cost := costFor(result.Capability, mode, tier)
		result.PriceTiers = append(result.PriceTiers, api.PriceTier{
			Selector:                   selector,
			BillingMode:                mode,
			CostUnitMicrocredits:       cost.Unit,
			CostInputMicrocredits:      cost.Input,
			CostOutputMicrocredits:     cost.Output,
			CostCachedMicrocredits:     cost.Cached,
			CostCacheWriteMicrocredits: cost.CacheWrite,
		})
	}
	return result, nil
}

// httpsBaseURL accepts only an https endpoint with no credentials, query or
// fragment; private/reserved hosts are refused by foundation/outbound.
func httpsBaseURL(raw string) (string, error) {
	u, err := outbound.CheckURL(strings.TrimSpace(raw), outbound.Policy{})
	if err != nil {
		return "", err
	}
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Hostname() == "" {
		return "", errors.New("must be an https URL without credentials, query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func httpsOptionalURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	u, err := outbound.CheckURL(value, outbound.Policy{})
	if err != nil {
		return "", err
	}
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return "", errors.New("must be an https URL without credentials")
	}
	return u.String(), nil
}

func resolveLogo(raw, logoBase string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//") && !strings.Contains(value, "..") {
		return strings.TrimRight(logoBase, "/") + value
	}
	if u, err := outbound.CheckURL(value, outbound.Policy{}); err == nil && u.Scheme == "https" {
		return u.String()
	}
	return ""
}

func trimModelPrefix(value string) string {
	return strings.TrimPrefix(value, "models/")
}

func truncate(value string, runeLimit int) string {
	runes := []rune(value)
	if len(runes) <= runeLimit {
		return value
	}
	return string(runes[:runeLimit])
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// Active returns providers inside their promotion window (startsAt <= now <
// endsAt, or permanent), preserving the catalog's declaration order.
func Active(providers []api.Provider, now time.Time) []api.Provider {
	result := make([]api.Provider, 0, len(providers))
	for _, p := range providers {
		if IsActive(p, now) {
			result = append(result, p)
		}
	}
	return result
}

// IsActive reports whether a provider is inside its promotion window.
func IsActive(p api.Provider, now time.Time) bool {
	startsAt, err := time.Parse(time.RFC3339, p.StartsAt)
	if err != nil || now.Before(startsAt) {
		return false
	}
	if p.Permanent {
		return true
	}
	endsAt, err := time.Parse(time.RFC3339, p.EndsAt)
	return err == nil && now.Before(endsAt)
}

// FindActive looks up one provider by id inside its promotion window.
func FindActive(snapshot *api.CatalogSnapshot, id string, now time.Time) (api.Provider, bool) {
	if snapshot == nil {
		return api.Provider{}, false
	}
	for _, p := range snapshot.Providers {
		if p.ID == id {
			return p, IsActive(p, now)
		}
	}
	return api.Provider{}, false
}
