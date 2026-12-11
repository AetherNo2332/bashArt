package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/protocol"
)

// GenerationProgress adapts task progress persistence and task logging to the
// generation progress port. Both callbacks stay owned by the composition root.
type GenerationProgress struct {
	Update func(taskID string, progress int) error
	Append func(userID, taskID, level, message, payload string) error
}

func (p GenerationProgress) SyncProviderTaskProgress(taskID string, responseBody []byte) {
	progress, ok := generation.ProgressFromResponse(responseBody)
	if !ok || p.Update == nil {
		return
	}
	_ = p.Update(taskID, progress)
}

func (p GenerationProgress) Log(userID, taskID, level, message, payload string) error {
	if p.Append == nil {
		return generation.ErrExecutionUnavailable
	}
	return p.Append(userID, taskID, level, message, payload)
}

// GenerationLifecycle adapts task effects to the generation lifecycle port.
// Context-only facts resolve here; repository, billing, log and media effects
// stay in the injected callbacks.
type GenerationLifecycle struct {
	RecordTask            func(context.Context, string, time.Time) error
	RecordTerminalFailure func(context.Context, generation.TerminalError)
	Notify                func(context.Context, string, error)
	RecoverMedia          func(context.Context, generation.Config, string, []protocol.MediaReference) (map[string]interface{}, bool, error)
	PollPolicy            func() polling.Policy
}

func (l GenerationLifecycle) ResumedProviderRequestID(ctx context.Context) string {
	return generation.ExecutionProviderRequestID(ctx)
}

func (l GenerationLifecycle) SubmissionKey(ctx context.Context) string {
	key := generation.SubmissionKeyFromContext(ctx)
	if key == "" {
		metadata, _, _ := generation.ExecutionFromContext(ctx)
		key = metadata.SubmissionKey
	}
	return strings.TrimSpace(key)
}

func (l GenerationLifecycle) RecordDetachedProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error {
	return l.RecordProviderTask(ctx, providerTaskID, nextPollAt)
}

var (
	_ generation.LifecycleEffects  = GenerationLifecycle{}
	_ generation.TaskLifecycleHook = GenerationLifecycle{}
)

func (l GenerationLifecycle) RecordProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error {
	if l.RecordTask == nil {
		return generation.ErrExecutionUnavailable
	}
	return l.RecordTask(ctx, providerTaskID, nextPollAt)
}

func (l GenerationLifecycle) RecordTerminalFailure(ctx context.Context, failure generation.TerminalError) {
	if l.RecordTerminalFailure != nil {
		l.RecordTerminalFailure(ctx, failure)
	}
}

func (l GenerationLifecycle) NotifyPoll(ctx context.Context, event string, eventErr error) {
	if l.Notify != nil {
		l.Notify(ctx, event, eventErr)
	}
}

func (l GenerationLifecycle) RecoverProtocolMedia(ctx context.Context, config generation.Config, mode string, references []protocol.MediaReference) (map[string]interface{}, bool, error) {
	if l.RecoverMedia == nil {
		return nil, true, generation.ErrExecutionUnavailable
	}
	return l.RecoverMedia(ctx, config, mode, references)
}

func (l GenerationLifecycle) DefaultVideoPollPolicy() polling.Policy {
	if l.PollPolicy == nil {
		return polling.Policy{}
	}
	return l.PollPolicy()
}

// GenerationPersister adapts generated media persistence to the generation
// media persister port.
type GenerationPersister struct {
	Resources MediaResourcePort
}

func (p GenerationPersister) PersistGeneratedMediaResult(_ context.Context, userID, _ string, result map[string]interface{}) (map[string]interface{}, error) {
	if p.Resources == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	raw, err = p.Resources.PersistGeneratedMediaResultRaw(userID, raw, false)
	if err != nil {
		return nil, err
	}
	var value map[string]interface{}
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, err
}

var (
	_ generation.TaskProgress      = GenerationProgress{}
	_ generation.TaskLifecycleHook = GenerationLifecycle{}
	_ generation.MediaPersister    = GenerationPersister{}
)
