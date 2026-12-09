package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider"
	workflowtools "yingce/backend/internal/tools/workflow"
)

var ErrUnavailable = errors.New("workflow application unavailable")

type Transport interface {
	Do(context.Context, *http.Request) ([]byte, string, error)
	DownloadExternal(context.Context, generation.Config, string) ([]byte, string, error)
}
type StateStore interface {
	UpdateTaskProviderState(string, string, string, *time.Time) error
	UpdateBillingProviderRequestID(string, string) error
}
type PluginState struct{ PlatformAvailable, EffectiveEnabled bool }
type PluginPort interface {
	WorkflowPluginState(userID, pluginID string) (PluginState, error)
	RequirePluginForUser(userID, pluginID string) error
}
type Dependencies struct {
	Transport  Transport
	State      StateStore
	Plugins    PluginPort
	PollPolicy func() polling.Policy
	Log        func(userID, taskID, level, message, detail string) error
}
type Runtime struct{ deps Dependencies }

func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func New(d Dependencies) (*Runtime, error) {
	if missing(d.Transport) || missing(d.State) || missing(d.Plugins) || d.PollPolicy == nil || d.Log == nil {
		return nil, ErrUnavailable
	}
	return &Runtime{d}, nil
}
func (s *Runtime) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	return nil
}
func decodeJSON(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("workflow JSON has trailing data")
	}
	return nil
}
func (s *Runtime) Run(ctx context.Context, input generation.Input) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.runWorkflowProviderTask(ctx, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) FetchRunningHubWorkflowInfo(ctx context.Context, req RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.fetchRunningHubWorkflowInfo(ctx, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) FetchRunningHubAppInfo(ctx context.Context, req RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.fetchRunningHubAppInfo(ctx, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) WorkflowPluginStatuses() map[string]string {
	return workflowtools.WorkflowPluginStatuses(func(id string) bool {
		if s == nil {
			return false
		}
		state, err := s.deps.Plugins.WorkflowPluginState("", id)
		return err == nil && state.PlatformAvailable
	})
}
func (s *Runtime) WorkflowPluginStatusesForUser(userID string) (map[string]string, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return workflowtools.WorkflowPluginStatusesFrom(func(id string) (bool, error) {
		state, err := s.deps.Plugins.WorkflowPluginState(userID, id)
		return state.EffectiveEnabled, err
	})
}
func (s *Runtime) WorkflowPluginStatusesRaw() json.RawMessage {
	raw, _ := json.Marshal(s.WorkflowPluginStatuses())
	return raw
}
func (s *Runtime) WorkflowPluginStatusesForUserRaw(userID string) (json.RawMessage, error) {
	value, err := s.WorkflowPluginStatusesForUser(userID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Runtime) RequireWorkflowPluginForInterface(iface string) error {
	id, err := workflowtools.ResolveWorkflowPlugin(workflowtools.NormalizeWorkflowInterfaceType(iface))
	if err != nil {
		return err
	}
	if s == nil {
		return workflowtools.WorkflowPluginDisabledError(id)
	}
	state, err := s.deps.Plugins.WorkflowPluginState("", id)
	return workflowtools.RequireWorkflowPluginEnabled(id, err == nil && state.PlatformAvailable)
}
func (s *Runtime) RequireWorkflowPluginForUser(userID, iface string) error {
	id, err := workflowtools.ResolveWorkflowPlugin(workflowtools.NormalizeWorkflowInterfaceType(iface))
	if err != nil {
		return err
	}
	if s == nil || s.deps.Plugins.RequirePluginForUser(userID, id) != nil {
		return workflowtools.WorkflowPluginDisabledError(id)
	}
	return nil
}

type providerConfig = generation.Config
type providerMedia = generation.Media
type canvasGenerationInput = generation.Input
type WorkflowField = generation.WorkflowField
type videoPollPolicy = polling.Policy
type videoPollOutcome = polling.Outcome
type providerHTTPError = provider.HTTPError

var runningHubPromptFallback = workflowtools.RunningHubPromptFallback
var isWorkflowPromptFieldName = workflowtools.IsWorkflowPromptFieldName
var isWorkflowLinkValue = workflowtools.IsWorkflowLinkValue
var workflowNodeMetaTitle = workflowtools.WorkflowNodeMetaTitle
var runningHubAPIKey = workflowtools.RunningHubAPIKey
var runningHubRootURL = workflowtools.RunningHubRootURL
var runningHubPayloadCode = workflowtools.RunningHubPayloadCode
var runningHubFailureMessage = workflowtools.RunningHubFailureMessage
var runningHubFileName = workflowtools.RunningHubFileName
var firstNonEmptyString = kernel.FirstNonEmpty
var BadAuthRequest = kernel.BadAuthRequest
var isPublicMediaURL = provider.IsPublicMediaURL
var withProviderRequestKind = generation.WithExecutionRequestKind
var resumedProviderRequestID = generation.ExecutionProviderRequestID
var runVideoPollLoop = polling.Run
var runVideoDownload = polling.Download
var sleepContext = polling.SleepContext

func providerPollingDeadline(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(polling.DefaultTimeout)
}
func stringValue(value any) string {
	v := strings.TrimSpace(fmt.Sprint(value))
	if v == "<nil>" {
		return ""
	}
	return v
}
func ptr[T any](value T) *T { return &value }
func mediaBytes(media generation.Media) ([]byte, string, error) {
	value := media.DataURL
	if value == "" {
		value = media.URL
	}
	return provider.DecodeDataURLMedia(value, media.Type)
}
func providerMediaFilename(media generation.Media, mimeType string) string {
	return provider.ProviderMediaFilename(media.ID, mimeType)
}
func IsWorkflowProviderInterface(value string) bool {
	return workflowtools.IsRunningHubInterface(value)
}
