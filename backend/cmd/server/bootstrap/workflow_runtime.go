package bootstrap

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/model"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/repository"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

type step16WorkflowPlugins struct{ runtime *pluginapp.Service }

var _ workflowapp.PluginPort = step16WorkflowPlugins{}

func (p step16WorkflowPlugins) WorkflowPluginState(userID, id string) (workflowapp.PluginState, error) {
	if p.runtime == nil {
		return workflowapp.PluginState{}, pluginapp.ErrUnavailable
	}
	var actor *model.User
	if userID = strings.TrimSpace(userID); userID != "" {
		actor = &model.User{ID: userID}
	}
	state, err := p.runtime.PluginState(actor, id)
	return workflowapp.PluginState{PlatformAvailable: state.PlatformAvailable, EffectiveEnabled: state.EffectiveEnabled}, err
}
func (p step16WorkflowPlugins) RequirePluginForUser(userID, id string) error {
	if p.runtime == nil {
		return pluginapp.ErrUnavailable
	}
	return p.runtime.RequirePluginForUser(userID, id)
}

type workflowState struct{ *repository.Repository }

var _ workflowapp.StateStore = workflowState{}

func newWorkflowRuntime(repo *repository.Repository, svc *Host, plugins *pluginapp.Service, transport workflowapp.Transport, policy func() polling.Policy) (*workflowapp.Runtime, error) {
	if repo == nil || svc == nil || plugins == nil {
		return nil, workflowapp.ErrUnavailable
	}
	return workflowapp.New(workflowapp.Dependencies{Transport: transport, State: workflowState{repo}, Plugins: step16WorkflowPlugins{plugins}, PollPolicy: policy, Log: svc.ProjectLog})
}

// Explicit policy callback is supplied from the one generation lifecycle owner.
// No second engine, transport, plugin registry or provider context is created.

// A checked late lookup breaks constructor ordering while preserving the single
// generation transport and its execution effects/context.
type workflowTransport struct{ Current func() workflowapp.Transport }

var _ workflowapp.Transport = workflowTransport{}

func (t workflowTransport) current() (workflowapp.Transport, error) {
	if t.Current == nil {
		return nil, workflowapp.ErrUnavailable
	}
	value := t.Current()
	if value == nil {
		return nil, workflowapp.ErrUnavailable
	}
	v := reflect.ValueOf(value)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return nil, workflowapp.ErrUnavailable
	}
	return value, nil
}
func (t workflowTransport) Do(ctx context.Context, req *http.Request) ([]byte, string, error) {
	value, err := t.current()
	if err != nil {
		return nil, "", err
	}
	return value.Do(ctx, req)
}
func (t workflowTransport) DownloadExternal(ctx context.Context, config generation.Config, url string) ([]byte, string, error) {
	value, err := t.current()
	if err != nil {
		return nil, "", err
	}
	return value.DownloadExternal(ctx, config, url)
}
