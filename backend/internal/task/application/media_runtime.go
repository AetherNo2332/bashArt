package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	taskmod "yingce/backend/internal/task"
)

func mediaNotFound(message string) error  { return kernel.NewAppError(404, message) }
func mediaForbidden(message string) error { return kernel.NewAppError(403, message) }
func decodeMediaResult(raw json.RawMessage) (map[string]any, error) {
	var result map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&result); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing media JSON")
		}
		return nil, err
	}
	return result, nil
}
func (s *MediaRuntime) resolveProviderConfig(config generation.Config) (generation.Config, error) {
	raw, err := json.Marshal(config)
	if err != nil {
		return generation.Config{}, err
	}
	resolved, err := s.resolveProviderConfigRaw(raw)
	if err != nil {
		return generation.Config{}, err
	}
	err = decodeMediaWire(resolved, &config)
	return config, err
}
func (s *MediaRuntime) sealTaskMedia(task *model.Task, d assets.MediaDescriptor, plan assets.DirectPlan) (assets.MediaDescriptor, error) {
	key, err := s.effects.SigningKey()
	if err != nil {
		return assets.MediaDescriptor{}, err
	}
	return assets.SealTaskMedia(key, task.UserID, task.ID, d, plan)
}
func recordMediaDownload(req *http.Request, started time.Time, status int, err error) {
	metadata, effects, ok := generation.ExecutionFromContext(req.Context())
	if ok && effects.Transport != nil {
		effects.Transport.RecordRequest(req.Context(), metadata, generation.RequestObservation{Request: req, StartedAt: started, StatusCode: status, Err: err})
	}
}

// MediaRecoveryError retains the exact delivery failure identity across routing and polling.
type MediaRecoveryError = mediaRecoveryError

func NewMediaRecoveryError(stage string, retryable bool, cause error) *MediaRecoveryError {
	return &mediaRecoveryError{stage: stage, retryable: retryable, cause: cause}
}
func (e *mediaRecoveryError) Stage() string           { return e.stage }
func (e *mediaRecoveryError) Retryable() bool         { return e.retryable }
func (e *mediaRecoveryError) ProviderSucceeded() bool { return true }
func (s *MediaRuntime) RecoverProtocolMediaRaw(ctx context.Context, configRaw json.RawMessage, mode string, references json.RawMessage) (json.RawMessage, bool, error) {
	metadata, _, ok := generation.ExecutionFromContext(ctx)
	if !ok || metadata.Task == nil || metadata.TaskID == "" {
		return nil, false, nil
	}
	if s == nil {
		return nil, true, ErrMediaUnavailable
	}
	var config generation.Config
	if err := decodeMediaWire(configRaw, &config); err != nil {
		return nil, true, err
	}
	var refs []protocol.MediaReference
	if err := decodeMediaWire(references, &refs); err != nil {
		return nil, true, err
	}
	// Work on the execution snapshot, preserving the original worker lease owner.
	task := *metadata.Task
	result, handled, err := s.recoverProtocolMedia(ctx, &task, config, mode, refs)
	if err != nil || !handled || result == nil {
		return nil, handled, err
	}
	raw, err := json.Marshal(result)
	return raw, handled, err
}
func (s *MediaRuntime) ResumeTaskMediaRaw(ctx context.Context, t *model.Task) (json.RawMessage, error) {
	result, err := s.resumeTaskMedia(ctx, t)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func (s *MediaRuntime) HandleMediaRecoveryFailure(t *model.Task, err error) error {
	return s.handleMediaRecoveryFailure(t, err)
}
func (s *MediaRuntime) FinishTaskMediaRecovery(t *model.Task, raw json.RawMessage, cause error) error {
	if cause != nil {
		return s.finishTaskMediaRecovery(t, nil, cause)
	}
	result, err := decodeMediaResult(raw)
	if err != nil {
		return s.handleMediaRecoveryFailure(t, NewMediaRecoveryError("register", false, err))
	}
	return s.finishTaskMediaRecovery(t, result, nil)
}
func (s *MediaRuntime) StoreTaskMediaFile(t *model.Task, index int, path, mime, kind string, existing *model.Resource) (*model.Resource, error, error) {
	return s.storeTaskMediaFile(t, index, path, mime, kind, existing)
}
func (s *MediaRuntime) CleanupMediaCheckpointFiles(t *model.Task)      { s.cleanupMediaCheckpointFiles(t) }
func (s *MediaRuntime) MediaTaskProject(t *model.Task) (string, error) { return s.mediaTaskProject(t) }
func (s *MediaRuntime) MediaTempPath(name string) string               { return s.mediaTempPath(name) }
func (s *MediaRuntime) SaveMediaCheckpoint(t *model.Task, raw json.RawMessage, stage string) error {
	var c taskmod.MediaCheckpoint
	if err := decodeMediaWire(raw, &c); err != nil {
		return err
	}
	return s.saveMediaCheckpoint(t, &c, stage)
}

var MediaStageLabel = mediaStageLabel
var MediaUploadKey = mediaUploadKey
var RetryableMediaRecovery = retryableMediaRecovery

func (s *MediaRuntime) StageInlineMedia(data []byte) (string, error) { return s.stageInlineMedia(data) }
func (s *MediaRuntime) NewMediaTemp(limit int64) (*os.File, error)   { return s.newMediaTemp(limit) }
func (s *MediaRuntime) DownloadTaskMediaRaw(ctx context.Context, raw json.RawMessage, url, mode string) (string, string, error) {
	var config generation.Config
	if err := decodeMediaWire(raw, &config); err != nil {
		return "", "", err
	}
	return s.stageRemoteMedia(ctx, config, url, mode)
}
func (s *MediaRuntime) MaterializeTaskMediaRaw(ctx context.Context, t *model.Task, raw, checkpoint json.RawMessage) (json.RawMessage, error) {
	var c taskmod.MediaCheckpoint
	if err := decodeMediaWire(checkpoint, &c); err != nil {
		return nil, err
	}
	var config generation.Config
	if err := decodeMediaWire(raw, &config); err != nil {
		return nil, err
	}
	r, err := s.materializeTaskMedia(ctx, t, config, &c)
	if err != nil {
		return nil, err
	}
	return json.Marshal(r)
}
func (s *MediaRuntime) SettleRecoveredBilling(t *model.Task, id string) error {
	return s.settleRecoveredBilling(t, id)
}

var ProviderTaskRecoveryContext = providerTaskRecoveryContext
var RecoveryBatchErrorText = recoveryBatchErrorText
var RecoveryURLForAudit = recoveryURLForAudit
var MediaDownloadLogError = mediaDownloadLogError
var ErrMediaStagingFull = errMediaStagingFull
var ErrMediaDownloadStalled = errMediaDownloadStalled

const MediaStagingBudget = mediaStagingBudget

func decodeMediaWire(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing media JSON")
		}
		return err
	}
	return nil
}

// ConfigureDownloadTimeouts is intended for host configuration before execution.
// Nonpositive values retain the current policy.
func (s *MediaRuntime) ConfigureDownloadTimeouts(maximum, stall time.Duration) {
	if maximum > 0 {
		s.downloadMaxDuration = maximum
	}
	if stall > 0 {
		s.downloadStallTimeout = stall
	}
}
