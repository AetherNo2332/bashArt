package store

import (
	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// ControlCodec converts control rows to and from their runtime payload.
type ControlCodec interface {
	Decode(*model.CloudAgentExecution) (any, error)
	Save(*model.CloudAgentExecution, any) error
}

// ControlMutator owns the shared control-plane CAS write. It holds only the
// repository and codec, never a Host.
type ControlMutator struct {
	Repo  *repository.Repository
	Codec ControlCodec
}

func (m ControlMutator) ReadControl(userID, runID string) (*model.CloudAgentExecution, error) {
	if m.Repo == nil {
		return nil, runlife.ErrUnavailable
	}
	return m.Repo.CloudAgentControlRow(userID, runID)
}

func (m ControlMutator) MutateControl(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	return m.MutateControlTx(userID, runID, revision, func(run *model.CloudAgentExecution, _ *repository.Repository) error {
		return mutate(run)
	})
}

// MutateControlTx keeps the legacy checkpoint upgrade: rows below the current
// checkpoint version that decode cleanly are saved through the transcript
// writer inside the same CAS transaction; damaged rows use control-only writes.
func (m ControlMutator) MutateControlTx(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution, *repository.Repository) error) error {
	if m.Repo == nil || m.Codec == nil {
		return runlife.ErrUnavailable
	}
	row, err := m.Repo.CloudAgentControlRow(userID, runID)
	if err != nil {
		return err
	}
	if _, legacyErr := m.Codec.Decode(row); row.CheckpointVersion < model.CloudAgentCheckpointVersion && legacyErr == nil {
		return m.Repo.MutateCloudAgent(userID, runID, revision, func(run *model.CloudAgentExecution, repo *repository.Repository) error {
			state, err := m.Codec.Decode(run)
			if err != nil {
				return err
			}
			if err := m.Codec.Save(run, state); err != nil {
				return err
			}
			return mutate(run, repo)
		})
	}
	return m.Repo.MutateCloudAgentControl(userID, runID, revision, mutate)
}
