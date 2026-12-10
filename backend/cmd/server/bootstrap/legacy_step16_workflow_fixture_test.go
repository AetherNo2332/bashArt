package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/provider/transport"
	workflowtools "yingce/backend/internal/tools/workflow"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

const WorkflowPluginRunningHub = workflowtools.WorkflowPluginRunningHub

type PluginProviderCatalogItem = plugincenter.ProviderCatalogItem

type WorkflowField = generation.WorkflowField
type RunningHubWorkflowFetchRequest = workflowapp.RunningHubWorkflowFetchRequest

var bundledWorkflowPluginManifests = workflowtools.BundledWorkflowPluginManifests
var ValidateWorkflowProviderConfigRaw = workflowapp.ValidateWorkflowProviderConfigRaw
var isRunningHubInterface = workflowtools.IsRunningHubInterface
var isWorkflowProviderInterface = workflowapp.IsWorkflowProviderInterface

type workflowFixturePlugins struct{ runtime *pluginapp.Service }

func (p workflowFixturePlugins) WorkflowPluginState(user, id string) (workflowapp.PluginState, error) {
	if p.runtime == nil {
		return workflowapp.PluginState{}, pluginapp.ErrUnavailable
	}
	var actor *model.User
	if strings.TrimSpace(user) != "" {
		actor = &model.User{ID: strings.TrimSpace(user)}
	}
	v, e := p.runtime.PluginState(actor, id)
	return workflowapp.PluginState{PlatformAvailable: v.PlatformAvailable, EffectiveEnabled: v.EffectiveEnabled}, e
}
func (p workflowFixturePlugins) RequirePluginForUser(user, id string) error {
	if p.runtime == nil {
		return pluginapp.ErrUnavailable
	}
	return p.runtime.RequirePluginForUser(user, id)
}
func injectWorkflowTestRuntime(t *testing.T, s *Host) {
	t.Helper()
	if s == nil || s.repo == nil || s.PluginApplication == nil {
		t.Fatal("workflow fixture requires the actual plugin application")
	}
	runtime, err := workflowapp.New(workflowapp.Dependencies{Transport: transport.New(nil), State: s.repo, Plugins: workflowFixturePlugins{s.PluginApplication}, PollPolicy: legacyFixtureDefaultVideoPollPolicy, Log: s.ProjectLog})
	if err != nil {
		t.Fatal(err)
	}
	s.WorkflowApplication = runtime
}

func validateWorkflowProviderConfig(mode string, config generation.Config) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return workflowapp.ValidateWorkflowProviderConfigRaw(mode, raw)
}
