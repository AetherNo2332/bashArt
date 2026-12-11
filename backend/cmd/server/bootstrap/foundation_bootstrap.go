package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// Install owners before any callback can capture an unconfigured dependency.
// Cyclic consumers use checked late lookup against these same instances.
func composeFoundation(repo *repository.Repository, svc *Host, dataDir string) error {
	runtime, err := plugincenter.New(dataDir)
	svc.ConfigurePluginRuntime(runtime, err)
	if err != nil {
		return err
	}
	plugins, err := newPluginApplication(repo, svc, runtime)
	if err != nil {
		return err
	}
	svc.PluginApplication = plugins
	svc.ProxyPolicy = &provider.ProxyPolicy{Registry: plugins.ProtocolRegistry}
	groups, err := newGroupRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.GroupService = groups
	access, err := modelaccess.NewAccessProjector(groups, func(access *logicalmodel.Access, raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
		if svc.TaskApplication == nil {
			return nil, taskapp.ErrUnavailable
		}
		return svc.TaskApplication.SystemChannelSelectionRaw(access, raw, kind, operation)
	})
	if err != nil {
		return err
	}
	svc.ModelAccessPort = access
	auth, sms, err := newIdentityRuntime(repo, svc, plugins)
	if err != nil {
		return err
	}
	svc.ConfigureIdentity(auth, sms)
	replay, err := newTextReplay(repo, taskapp.ReplayEffects{RequireAdmin: svc.RequireAdmin, Log: svc.ProjectLog, RunLoop: svc.WorkerRuntime().GoLoop})
	if err != nil {
		return err
	}
	svc.TextReplayApplication = replay
	svc.AddDomainWorkerStarters(func() { replay.Start(context.Background()) })
	return nil
}
