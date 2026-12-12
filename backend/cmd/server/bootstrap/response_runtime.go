package bootstrap

import (
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/responseinterception"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/responseinterceptionstore"
	taskruntime "yingce/backend/internal/task/runtime"
)

type responseInterceptionHost struct {
	admin *channeladmin.Service
}

var _ responseinterception.Host = responseInterceptionHost{}

func (h responseInterceptionHost) RequireAdmin(actor *model.User) error {
	if h.admin == nil {
		return kernel.NewAppError(503, responseinterception.UnavailableMessage)
	}
	return channeladmin.RequireAdmin(actor)
}

func (h responseInterceptionHost) RecordUpdate(actor *model.User, before, after responseinterception.Setting) error {
	if h.admin == nil {
		return kernel.NewAppError(503, responseinterception.UnavailableMessage)
	}
	return h.admin.AppendAdminAudit(actor, "response_interception.update", "system_setting", responseinterception.SettingKey,
		"更新模型响应拦截", map[string]any{"before": before, "after": after})
}

func (h responseInterceptionHost) FailureMessage(err error) string {
	if err == nil {
		return "任务处理失败"
	}
	message := err.Error()
	if denied := provider.SpeechResourceDeniedUserMessage(message); denied != "" {
		return denied
	}
	return kernel.TruncateRunes(taskruntime.RedactUpstreamAddress(message), 2_000)
}

func newResponseInterceptionRuntime(repo *repository.Repository) *responseinterception.Service {
	if repo == nil {
		return responseinterception.New(nil, nil)
	}
	return responseinterception.New(responseinterceptionstore.New(repo), responseInterceptionHost{
		admin: channeladmin.New(repo, channeladmin.Deps{}),
	})
}
