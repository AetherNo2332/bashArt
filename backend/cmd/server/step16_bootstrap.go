package main

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

// Install owners before any callback can capture an unconfigured dependency.
// Cyclic consumers use checked late lookup against these same instances.
func prepareStep16Foundation(repo *repository.Repository, svc *service.Service, dataDir string) error {
	runtime, err := plugincenter.New(dataDir)
	svc.ConfigurePluginRuntime(runtime, err)
	if err != nil {
		return err
	}
	plugins, err := newStep16PluginApplication(repo, svc, runtime)
	if err != nil {
		return err
	}
	svc.PluginApplication = plugins
	svc.ProxyPolicy = newStep16ProxyRuntime(plugins.ProtocolRegistry)
	groups, err := newStep16GroupRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.GroupService = groups
	access, err := newStep16ModelAccess(groups, func(access *logicalmodel.Access, raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
		if svc.TaskApplication == nil {
			return nil, taskapp.ErrUnavailable
		}
		return svc.TaskApplication.SystemChannelSelectionRaw(access, raw, kind, operation)
	})
	if err != nil {
		return err
	}
	svc.ModelAccessPort = access
	auth, sms, err := newStep16IdentityRuntime(repo, svc, plugins)
	if err != nil {
		return err
	}
	svc.ConfigureIdentity(auth, sms)
	replay, err := newStep16TextReplay(repo, taskapp.ReplayEffects{RequireAdmin: svc.RequireAdmin, Log: svc.ProjectLog, RunLoop: svc.WorkerRuntime().GoLoop})
	if err != nil {
		return err
	}
	svc.TextReplayApplication = replay
	svc.AddDomainWorkerStarters(func() { replay.Start(context.Background()) })
	return nil
}
