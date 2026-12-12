package workflow

import (
	"errors"
	"strings"
	"testing"
)

func TestRequireWorkflowPluginEnabledRejectsDisabled(t *testing.T) {
	err := RequireWorkflowPluginEnabled(WorkflowPluginRunningHub, false)
	if err == nil || !strings.Contains(err.Error(), "RunningHub 工作流插件未启用") {
		t.Fatalf("err = %v", err)
	}
	var appErr interface{ Error() string }
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v, want structured error", err)
	}
	if RequireWorkflowPluginEnabled(WorkflowPluginRunningHub, true) != nil {
		t.Fatal("enabled plugin must pass the precheck")
	}
}

func TestRequireWorkflowPluginEnabledReportsUnknownPlugin(t *testing.T) {
	err := RequireWorkflowPluginEnabled("other-plugin", false)
	if err == nil || !strings.Contains(err.Error(), "工作流插件未启用") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveWorkflowPlugin(t *testing.T) {
	pluginID, err := ResolveWorkflowPlugin("runninghub-workflow-video")
	if err != nil || pluginID != WorkflowPluginRunningHub {
		t.Fatalf("pluginID = %q, err = %v", pluginID, err)
	}
	if _, err := ResolveWorkflowPlugin("runninghub-unknown"); err == nil || !strings.Contains(err.Error(), "未知工作流插件") {
		t.Fatalf("err = %v, want 未知工作流插件", err)
	}
}

func TestWorkflowPluginStatusesUsesInjectedAvailability(t *testing.T) {
	statuses := WorkflowPluginStatuses(func(pluginID string) bool { return pluginID == WorkflowPluginRunningHub })
	if statuses[WorkflowPluginRunningHub] != "enabled" {
		t.Fatalf("statuses = %v", statuses)
	}
	statuses = WorkflowPluginStatuses(nil)
	if statuses[WorkflowPluginRunningHub] != "disabled" {
		t.Fatalf("statuses = %v", statuses)
	}
}

func TestWorkflowPluginStatusesFromPropagatesErrors(t *testing.T) {
	expected := errors.New("plugin runtime unavailable")
	if _, err := WorkflowPluginStatusesFrom(func(string) (bool, error) { return false, expected }); !errors.Is(err, expected) {
		t.Fatalf("err = %v, want %v", err, expected)
	}
	statuses, err := WorkflowPluginStatusesFrom(func(string) (bool, error) { return true, nil })
	if err != nil || statuses[WorkflowPluginRunningHub] != "enabled" {
		t.Fatalf("statuses = %v, err = %v", statuses, err)
	}
}

func TestBundledWorkflowPluginManifests(t *testing.T) {
	manifests := BundledWorkflowPluginManifests()
	if len(manifests) != 1 || manifests[0].Metadata.ID != WorkflowPluginRunningHub {
		t.Fatalf("manifests = %+v", manifests)
	}
	if len(manifests[0].Contributes.Workflows) != 3 {
		t.Fatalf("workflows = %+v", manifests[0].Contributes.Workflows)
	}
}
