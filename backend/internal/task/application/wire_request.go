package application

// WireRequest contains client intent only. Process-local submission authority
// remains separate and cannot be populated by decoding an HTTP request.
type WireRequest struct {
	ProjectID         string         `json:"projectId"`
	Type              string         `json:"type"`
	Operation         string         `json:"operation"`
	Prompt            string         `json:"prompt"`
	Provider          string         `json:"provider"`
	Model             string         `json:"model"`
	LogicalModelID    string         `json:"logicalModelId"`
	RouteKind         string         `json:"routeKind,omitempty"`
	IdempotencyKey    string         `json:"idempotencyKey,omitempty"`
	ClientOperationID string         `json:"clientOperationId,omitempty"`
	Input             map[string]any `json:"input"`
	TraceID           string         `json:"-"`
	RequestID         string         `json:"-"`
}
