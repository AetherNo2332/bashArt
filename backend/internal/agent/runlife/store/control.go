package store

import (
	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// ControlCodec probes and upgrades the runtime checkpoint payload without
// exposing a dynamic state type to the persistence owner.
type ControlCodec interface {
	Decodable(*model.CloudAgentExecution) bool
	Upgrade(*model.CloudAgentExecution) error
}

// TypedControlCodec adapts typed decode/encode functions to the control-plane
// CAS and legacy upgrade without caching decoded state between the probe and
// the transaction. Function fields keep the host state type out of exported
// method signatures.
type TypedControlCodec[T any] struct {
	Decode func(*model.CloudAgentExecution) (T, error)
	Encode func(*model.CloudAgentExecution, *T) error
}

// FromCheckpointCodec adapts the runtime codec contract to the control mutator.
func FromCheckpointCodec[T any](codec runtime.CheckpointCodec[T]) TypedControlCodec[T] {
	return TypedControlCodec[T]{Decode: codec.Decode, Encode: codec.Encode}
}

func (c TypedControlCodec[T]) Decodable(run *model.CloudAgentExecution) bool {
	if c.Decode == nil {
		return false
	}
	_, err := c.Decode(run)
	return err == nil
}

func (c TypedControlCodec[T]) Upgrade(run *model.CloudAgentExecution) error {
	if c.Decode == nil || c.Encode == nil {
		return runlife.ErrUnavailable
	}
	state, err := c.Decode(run)
	if err != nil {
		return err
	}
	return c.Encode(run, &state)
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
	if row.CheckpointVersion < model.CloudAgentCheckpointVersion && m.Codec.Decodable(row) {
		return m.Repo.MutateCloudAgent(userID, runID, revision, func(run *model.CloudAgentExecution, repo *repository.Repository) error {
			if err := m.Codec.Upgrade(run); err != nil {
				return err
			}
			return mutate(run, repo)
		})
	}
	return m.Repo.MutateCloudAgentControl(userID, runID, revision, mutate)
}
