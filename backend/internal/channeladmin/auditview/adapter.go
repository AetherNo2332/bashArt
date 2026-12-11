package auditview

import (
	"encoding/json"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// AuditAdapter implements ChannelAdminPort and the append port shared by the
// admin capabilities. A runtime must build exactly one adapter and pass it to
// every admin domain so audit writes keep a single owner.
type AuditAdapter struct{ domain *channeladmin.Service }

var _ ChannelAdminPort = (*AuditAdapter)(nil)

func NewAuditAdapter(domain *channeladmin.Service) (*AuditAdapter, error) {
	if domain == nil {
		return nil, kernel.NewAppError(503, "管理审计服务未配置")
	}
	return &AuditAdapter{domain: domain}, nil
}

func (a *AuditAdapter) AppendAdminAudit(actor *model.User, action, target, id, summary string, raw json.RawMessage) error {
	return a.domain.AppendAdminAudit(actor, action, target, id, summary, raw)
}

func (a *AuditAdapter) AdminUserDetail(actor *model.User, id string) (json.RawMessage, error) {
	return marshalJSON(a.domain.AdminUserDetail(actor, id))
}

func (a *AuditAdapter) AdminUserLedger(actor *model.User, id, kind string, page, limit int) (*channeladmin.WalletSummary, error) {
	return a.domain.AdminUserLedger(actor, id, kind, page, limit)
}

func (a *AuditAdapter) AdminUserTasks(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return marshalJSON(a.domain.AdminUserTasks(actor, id, page, limit))
}

func (a *AuditAdapter) AdminUserAuditEvents(actor *model.User, id string, page, limit int) (json.RawMessage, error) {
	return marshalJSON(a.domain.AdminUserAuditEvents(actor, id, page, limit))
}

func marshalJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
