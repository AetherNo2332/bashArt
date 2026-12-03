package app

// cloudAgentCanvasWriteContext binds read freshness and authenticated model
// resolution to the same transaction used by planning and execution.
type cloudAgentCanvasWriteContext struct {
	Ledger      *cloudAgentCanvasReadLedger
	Models      *cloudAgentNodeModels
	RequireRead bool
}

func firstCloudAgentCanvasWriteContext(values []*cloudAgentCanvasWriteContext) cloudAgentCanvasWriteContext {
	if len(values) > 0 && values[0] != nil {
		return *values[0]
	}
	return cloudAgentCanvasWriteContext{}
}
