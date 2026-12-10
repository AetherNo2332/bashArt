package canvas

// CLIResult contains the canonical tool receipt and its approval/session state.
type CLIResult struct {
	SessionID  string `json:"sessionId"`
	Receipt    string `json:"receipt"`
	Status     string `json:"status,omitempty"`
	ApprovalID string `json:"approvalId,omitempty"`
	RunID      string `json:"runId,omitempty"`
}
