package ecommerceagent

// DirectionsRequest is the seller-confirmed brief used to plan creative
// directions. AgentModel stays decodable only so an outdated client gets a
// clear error instead of silently having its choice replaced.
type DirectionsRequest struct {
	AgentModel     *AgentModelSelection `json:"agentModel,omitempty"`
	ProjectID      string               `json:"projectId"`
	ProductName    string               `json:"productName"`
	Category       string               `json:"category"`
	Description    string               `json:"description"`
	Claims         string               `json:"claims"`
	Materials      string               `json:"materials"`
	Colors         string               `json:"colors"`
	Specifications string               `json:"specifications"`
	Platform       string               `json:"platform"`
	Region         string               `json:"region"`
	Language       string               `json:"language"`
	ImageType      string               `json:"imageType"`
	Count          int                  `json:"count"`
	Instruction    string               `json:"instruction"`
	Style          string               `json:"style"`
	StylePrompt    string               `json:"stylePrompt"`
	ReferenceMode  string               `json:"referenceMode"`
	MaterialPlan   string               `json:"materialPlan"`
	ReferenceCount int                  `json:"referenceCount"`
	// Distribution is the draft's typeOptions.distribution, filled in by the
	// server only (never decoded or signed).
	Distribution string `json:"-"`
}

// AgentModelSelection is the legacy client model choice, rejected by the
// workbench because the administrator fixes the analysis model.
type AgentModelSelection struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelID      string `json:"channelId,omitempty"`
	ModelKey       string `json:"modelKey,omitempty"`
}

// DirectionVisual exposes the reviewable parts of a direction.
type DirectionVisual struct {
	Style      string   `json:"style"`
	Why        string   `json:"why"`
	Palette    []string `json:"palette"`
	Typography string   `json:"typography,omitempty"`
	Layout     string   `json:"layout,omitempty"`
	Scene      string   `json:"scene,omitempty"`
	Lighting   string   `json:"lighting,omitempty"`
	Camera     string   `json:"camera,omitempty"`
	Props      string   `json:"props,omitempty"`
	ColorGrade string   `json:"colorGrade,omitempty"`
	Benchmark  string   `json:"benchmark,omitempty"`
}

// Direction is one recommended creative direction. Strategy is server-side
// planning context and is never serialized to the client.
type Direction struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Summary     string           `json:"summary"`
	Tags        []string         `json:"tags"`
	CategoryFit string           `json:"categoryFit,omitempty"`
	Visual      *DirectionVisual `json:"visual,omitempty"`
	// Group is the style library category; recommended directions have none.
	Group    string         `json:"group,omitempty"`
	Strategy map[string]any `json:"-"`
}

// StoredDirection is the persisted form of a direction, including strategy.
type StoredDirection struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Summary     string           `json:"summary"`
	Tags        []string         `json:"tags"`
	CategoryFit string           `json:"categoryFit,omitempty"`
	Visual      *DirectionVisual `json:"visual,omitempty"`
	Strategy    map[string]any   `json:"strategy"`
}

// KnowledgeEvidence is the client-facing citation for one knowledge entry.
type KnowledgeEvidence struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	KnowledgeDomain string `json:"knowledgeDomain,omitempty"`
	KnowledgeType   string `json:"knowledgeType"`
	SourceURL       string `json:"sourceUrl"`
	License         string `json:"license"`
	TrustLevel      string `json:"trustLevel"`
}

// DirectionsResponse is the result of one direction-planning run.
type DirectionsResponse struct {
	RecommendationID string              `json:"recommendationId"`
	Directions       []Direction         `json:"directions"`
	Evidence         []KnowledgeEvidence `json:"evidence"`
	RetrievalStatus  string              `json:"retrievalStatus"`
	ProductCategory  string              `json:"productCategory"`
	// StyleLibrary lists ready-made styles ("preset:<key>").
	StyleLibrary []Direction `json:"styleLibrary,omitempty"`
}

// DirectionSelection is the confirmed direction plus its planning context.
type DirectionSelection struct {
	RecommendationID string         `json:"recommendationId"`
	DirectionID      string         `json:"directionId"`
	Status           string         `json:"status"`
	PlanningContext  map[string]any `json:"planningContext"`
	Direction        *Direction     `json:"direction,omitempty"`
}

// DirectionSeed is one candidate direction before skill planning.
type DirectionSeed struct {
	Name    string
	Summary string
	Tags    []string
	Mode    string
}

// DirectionVisualFrom projects a recommendation's visual system.
func DirectionVisualFrom(rec Recommendation) *DirectionVisual {
	v := rec.VisualSystem
	return &DirectionVisual{Style: rec.Style, Why: rec.Why, Palette: v.Palette, Typography: v.Typography, Layout: v.Layout, Scene: v.Scene, Lighting: v.Lighting, Camera: v.Camera, Props: v.Props, ColorGrade: v.ColorGrade, Benchmark: v.Benchmark}
}
