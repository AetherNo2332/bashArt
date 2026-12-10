package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Legacy test vocabulary adapts only the wire. All behavior runs in the real
// media/core owners, including checkpoint CAS and completion registration.
type mediaCheckpoint = taskmod.MediaCheckpoint
type mediaCheckpointItem = taskmod.MediaCheckpointItem
type mediaRecoveryError = taskapp.MediaRecoveryError

var mediaUploadKey = taskapp.MediaUploadKey
var retryableMediaRecovery = taskapp.RetryableMediaRecovery
var errMediaStagingFull = taskapp.ErrMediaStagingFull
var errMediaDownloadStalled = taskapp.ErrMediaDownloadStalled
var mediaDownloadLogError = taskapp.MediaDownloadLogError
var providerTaskRecoveryContext = taskapp.ProviderTaskRecoveryContext
var recoveryBatchErrorText = taskapp.RecoveryBatchErrorText
var recoveryURLForAudit = taskapp.RecoveryURLForAudit

const mediaStagingBudget = taskapp.MediaStagingBudget
const refundedBillingCharge = taskmod.RefundedBillingCharge
const refundedBillingWaive = taskmod.RefundedBillingWaive

func (s *Host) stageInlineMedia(data []byte) (string, error) {
	return s.TaskMediaRuntime.StageInlineMedia(data)
}
func (s *Host) newMediaTemp(limit int64) (*os.File, error) {
	return s.TaskMediaRuntime.NewMediaTemp(limit)
}
func (s *Host) mediaTempPath(name string) string { return s.TaskMediaRuntime.MediaTempPath(name) }
func (s *Host) storeTaskMediaFile(t *model.Task, index int, path, mime, kind string, existing *model.Resource) (*model.Resource, error, error) {
	return s.TaskMediaRuntime.StoreTaskMediaFile(t, index, path, mime, kind, existing)
}
func (s *Host) downloadTaskMedia(ctx context.Context, c legacyFixtureProviderConfig, url, mode string) (string, string, error) {
	raw, e := json.Marshal(c)
	if e != nil {
		return "", "", e
	}
	return s.TaskMediaRuntime.DownloadTaskMediaRaw(ctx, raw, url, mode)
}
func (s *Host) saveMediaCheckpoint(t *model.Task, c *mediaCheckpoint, stage string) error {
	raw, e := json.Marshal(c)
	if e != nil {
		return e
	}
	return s.TaskMediaRuntime.SaveMediaCheckpoint(t, raw, stage)
}
func (s *Host) decodeMediaCheckpoint(t *model.Task) (*mediaCheckpoint, error) {
	raw, e := s.TaskMediaRuntime.DecodeCheckpoint(t)
	if e != nil {
		return nil, e
	}
	var c mediaCheckpoint
	e = legacyFixtureDecodeStep16TaskWire(raw, &c)
	return &c, e
}
func (s *Host) materializeTaskMedia(ctx context.Context, t *model.Task, c legacyFixtureProviderConfig, checkpoint *mediaCheckpoint) (map[string]any, error) {
	raw, e := json.Marshal(c)
	if e != nil {
		return nil, e
	}
	cp, e := json.Marshal(checkpoint)
	if e != nil {
		return nil, e
	}
	result, e := s.TaskMediaRuntime.MaterializeTaskMediaRaw(ctx, t, raw, cp)
	if e != nil {
		return nil, e
	}
	var value map[string]any
	e = legacyFixtureDecodeStep16TaskWire(result, &value)
	return value, e
}
func (s *Host) resumeTaskMedia(ctx context.Context, t *model.Task) (map[string]any, error) {
	raw, e := s.TaskMediaRuntime.ResumeTaskMediaRaw(ctx, t)
	if e != nil {
		return nil, e
	}
	var value map[string]any
	e = legacyFixtureDecodeStep16TaskWire(raw, &value)
	return value, e
}
func (s *Host) finishTaskMediaRecovery(t *model.Task, result map[string]any, cause error) error {
	if cause != nil {
		return s.TaskMediaRuntime.FinishTaskMediaRecovery(t, nil, cause)
	}
	raw, e := json.Marshal(result)
	if e != nil {
		return e
	}
	return s.TaskMediaRuntime.FinishTaskMediaRecovery(t, raw, nil)
}
func (s *Host) handleMediaRecoveryFailure(t *model.Task, cause error) error {
	return s.TaskMediaRuntime.HandleMediaRecoveryFailure(t, cause)
}
func (s *Host) registerRecoveredMediaAssets(t model.Task) error {
	return s.TaskMediaRuntime.RegisterRecoveredMediaAssets(t)
}
func (s *Host) settleRecoveredBilling(t *model.Task, id string) error {
	return s.TaskMediaRuntime.SettleRecoveredBilling(t, id)
}
func (s *Host) saveTaskCompletionWithinStorageQuota(t *model.Task, result, ops json.RawMessage, hasOps bool) error {
	return s.TaskApplication.SaveTaskCompletionWithinStorageQuota(t, result, ops, hasOps)
}
func (s *Host) sealTaskMedia(t *model.Task, d assets.MediaDescriptor, p assets.DirectPlan) (assets.MediaDescriptor, error) {
	key, e := s.SettingsEncryptionKey()
	if e != nil {
		return assets.MediaDescriptor{}, e
	}
	return assets.SealTaskMedia(key, t.UserID, t.ID, d, p)
}
