package runtime

import "yingce/backend/internal/agent/budget"

type TokenAnchor = budget.TokenAnchor
type ModelSelection = budget.ModelSelection
type AnchorTransition = budget.AnchorTransition

var (
	InheritTokenAnchor   = budget.InheritTokenAnchor
	RequestSignature     = budget.RequestSignature
	ExpireTokenAnchor    = budget.ExpireTokenAnchor
	ProjectedInputTokens = budget.ProjectedInputTokens
)
