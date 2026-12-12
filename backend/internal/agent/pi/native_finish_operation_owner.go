package pi

import (
	agentcontext "yingce/backend/internal/agent/context"
)

type NativeFinishOperationFacts struct {
	RunID       string
	OperationID string
	Boundary    *CompactionBoundary
	Native      *NativeCompaction
	Input       NativeComplete
	TurnCount   int
	UserPrompt  string
}

// NativeFinishOperationPorts are function fields only. Read collects the
// persisted summary tasks, Fallback builds the server checkpoint, Bound applies
// the host's checkpoint budget, and Save commits the completed native state with
// the host's run revision.
type NativeFinishOperationPorts struct {
	LoadSession func() (CompactionSession, error)
	Read        func(string) (NativeTask, error)
	Fallback    func() agentcontext.Checkpoint
	Bound       func(agentcontext.Checkpoint) agentcontext.Checkpoint
	Save        func() error
}

type NativeFinishOwner struct {
	Facts NativeFinishOperationFacts
	Ports NativeFinishOperationPorts
}

// Run collects every native summary in call order, builds the native or
// fallback checkpoint from the collected texts, and publishes only after Save
// commits. A repeated finish with an identical checkpoint is a no-op.
func (o NativeFinishOwner) Run() (*CompactionView, error) {
	if o.Ports.LoadSession == nil || o.Ports.Read == nil || o.Ports.Fallback == nil || o.Ports.Bound == nil || o.Ports.Save == nil {
		return nil, ErrOwnerUnavailable
	}
	if err := validateNativeOperation(o.Facts.OperationID, o.Facts.RunID, o.Facts.Boundary, o.Facts.Native, o.Ports.LoadSession); err != nil {
		return nil, err
	}
	err := FinishNative(o.Facts.Native, o.Facts.Input, NativeFinishPorts{
		Read: o.Ports.Read,
		Checkpoint: func(prep NativePreparation, result NativeSummaries, request NativeComplete) (agentcontext.Checkpoint, string, string, error) {
			return BuildNativeCheckpoint(prep, result.Texts, result.Failed, request, o.Facts.TurnCount, o.Facts.UserPrompt, NativeCheckpointPorts{Fallback: o.Ports.Fallback, Bound: o.Ports.Bound})
		},
		Save: o.Ports.Save,
	})
	if err != nil {
		return nil, err
	}
	return NativeCompactionView(*o.Facts.Boundary, o.Facts.Native)
}
