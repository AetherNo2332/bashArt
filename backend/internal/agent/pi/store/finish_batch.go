package store

import "yingce/backend/internal/model"

// GenerationBatchStore is the finish_run continuation seam; both the repository
// and the scoped transaction repository satisfy it structurally.
type GenerationBatchStore interface {
	AgentGenerationBatchBySourceRun(userID, sourceRunID string) (*model.AgentGenerationBatch, error)
	ArmAgentGenerationBatch(userID, batchID, when, instruction, requestJSON string) (*model.AgentGenerationBatch, error)
	DetachAgentGenerationBatch(userID, batchID string) error
}

// ArmFinishContinuation arms the source run's generation batch with the frozen
// request body. It never opens a second transaction.
func ArmFinishContinuation(batches GenerationBatchStore, userID, batchID, when, instruction string, request []byte) (*model.AgentGenerationBatch, error) {
	return batches.ArmAgentGenerationBatch(userID, batchID, when, instruction, string(request))
}

// DetachCollecting closes a still-collecting batch for a run that completed
// without a continuation. Other statuses are left untouched.
func DetachCollecting(batches GenerationBatchStore, userID, runID string) error {
	if batches == nil {
		return nil
	}
	batch, err := batches.AgentGenerationBatchBySourceRun(userID, runID)
	if err == nil && batch.Status == model.AgentGenerationBatchCollecting {
		return batches.DetachAgentGenerationBatch(userID, batch.ID)
	}
	return nil
}
