package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	tasks "yingce/backend/internal/task/canvasbinding"
)

var ErrBindingNotFound = errors.New("canvas task binding not found")

type StoryboardSnapshot struct {
	Document      json.RawMessage
	DocumentEpoch string
	Revision      int64
}

type StoryboardHost interface {
	TaskPrincipal(string) (identity.Principal, error)
	ReadSnapshot(context.Context, identity.Principal, string) (StoryboardSnapshot, error)
	PrepareCanvasTask(context.Context, identity.Principal, json.RawMessage, *cpapp.Admission) (tasks.PreparedTask, error)
	CreationPriceSignature(*model.Task, string, string) (string, error)
	SettingsEncryptionKey() ([]byte, error)
	SubmitStoryboard(context.Context, *StoryboardSplitPlan) (tasks.TaskHandle, error)
	CanvasTaskBindingForOperation(string, string, string, string, string, string) (*model.CanvasTaskBinding, error)
	TaskForUser(string, string) (*model.Task, error)
	BillingOrder(string) (*model.BillingOrder, error)
	WakeTaskDispatcher()
}

type StoryboardApplication struct{ host StoryboardHost }

func NewStoryboardApplication(host StoryboardHost) (*StoryboardApplication, error) {
	if missing(host) {
		return nil, ErrUnavailable
	}
	return &StoryboardApplication{host}, nil
}
func (s *StoryboardApplication) ready() error {
	if s == nil || missing(s.host) {
		return ErrUnavailable
	}
	return nil
}
func marshalRaw(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }
func stringValue(value any) string {
	v := strings.TrimSpace(fmt.Sprint(value))
	if v == "<nil>" {
		return ""
	}
	return v
}
func storyboardHash(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func storyboardSafeConfig(raw json.RawMessage) map[string]any {
	var values map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &values)
	}
	out := map[string]any{}
	for _, key := range []string{"channelId", "channelModelKey", "model", "priceTierId", "apiFormat", "interfaceType", "size", "quality", "transparentBackground", "count", "videoSeconds", "vquality", "videoGenerateAudio", "videoWatermark", "videoArkPrivateAssetUpload", "systemPrompt"} {
		if v, ok := values[key]; ok {
			out[key] = v
		}
	}
	return out
}
func (s *StoryboardApplication) VerifyStoryboardQuote(token, key string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.verifyStoryboardQuote(token, key)
}
func (s *StoryboardApplication) SignStoryboardQuote(key string, expires time.Time) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	return s.signStoryboardQuote(key, expires)
}
func StoryboardRequestHash(req StoryboardSplitRequest) string { return storyboardSplitRequestHash(req) }
