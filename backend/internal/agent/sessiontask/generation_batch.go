package sessiontask

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// GenerationBatchStore is the narrow persistence capability for generation
// batch registration; the repository satisfies it structurally.
type GenerationBatchStore interface {
	EnsureAgentGenerationBatchTask(model.AgentGenerationBatch, model.AgentGenerationBatchTask) (*model.AgentGenerationBatch, bool, error)
}

type GenerationBatchSeed struct {
	UserID, CanvasID, ConversationID, SourceRunID string
}

// EnsureGenerationBatch registers one submitted generation task in the source
// run's batch. It runs inside the caller's task transaction.
func EnsureGenerationBatch(store GenerationBatchStore, seed GenerationBatchSeed, taskID, nodeID, mode, title string) (*model.AgentGenerationBatch, error) {
	batch, _, err := store.EnsureAgentGenerationBatchTask(model.AgentGenerationBatch{
		ID: kernel.NewID(), UserID: seed.UserID, CanvasID: seed.CanvasID,
		ConversationID: kernel.FirstNonEmpty(seed.ConversationID, seed.SourceRunID), SourceRunID: seed.SourceRunID,
	}, model.AgentGenerationBatchTask{TaskID: taskID, UserID: seed.UserID, NodeID: nodeID, Mode: mode, Title: title})
	return batch, err
}
