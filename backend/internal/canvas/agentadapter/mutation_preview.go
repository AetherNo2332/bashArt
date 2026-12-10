package agentadapter

// MutationPreview describes a prepared document mutation for user approval.
// Execution validates the original call, ownership and revision again.
type MutationPreview struct {
	Kind        string                `json:"kind"`
	Title       string                `json:"title"`
	Description string                `json:"description"`
	Items       []MutationPreviewItem `json:"items"`
}

type MutationPreviewItem struct {
	OpID            string   `json:"opId,omitempty"`
	Decision        string   `json:"decision,omitempty"`
	Operation       string   `json:"operation"`
	NodeID          string   `json:"nodeId,omitempty"`
	NodeTitle       string   `json:"nodeTitle,omitempty"`
	ResultTitle     string   `json:"resultTitle,omitempty"`
	NodeType        string   `json:"nodeType,omitempty"`
	NodeTypeLabel   string   `json:"nodeTypeLabel,omitempty"`
	TargetNodeID    string   `json:"targetNodeId,omitempty"`
	TargetNodeTitle string   `json:"targetNodeTitle,omitempty"`
	TargetNodeType  string   `json:"targetNodeType,omitempty"`
	Fields          []string `json:"fields,omitempty"`
	Details         []string `json:"details,omitempty"`
	Summary         string   `json:"summary"`
}
