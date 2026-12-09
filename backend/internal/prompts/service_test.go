package prompts

import (
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type denyingPromptAdmin struct{}

func (denyingPromptAdmin) RequireAdmin(*model.User) error {
	return kernel.Forbidden("需要管理员权限")
}

func (denyingPromptAdmin) AppendAudit(*model.User, string, string, string, string, any) error {
	panic("rejected request reached audit")
}

func TestPromptAdminRequiresGate(t *testing.T) {
	for name, svc := range map[string]*Service{
		"missing gate": New(nil, nil),
		"denied user":  New(nil, denyingPromptAdmin{}),
	} {
		t.Run(name, func(t *testing.T) {
			actor := &model.User{ID: "user-1", Role: model.UserRoleUser}
			if _, _, err := svc.AdminPromptTemplates(actor); err == nil {
				t.Fatal("list accepted an unauthorized actor")
			}
			if _, err := svc.CreatePromptTemplate(actor, PromptTemplateRequest{}); err == nil {
				t.Fatal("create accepted an unauthorized actor")
			}
			if _, err := svc.UpdatePromptTemplate(actor, "template-1", PromptTemplateRequest{}); err == nil {
				t.Fatal("update accepted an unauthorized actor")
			}
			if err := svc.DeletePromptTemplate(actor, "template-1"); err == nil {
				t.Fatal("delete accepted an unauthorized actor")
			}
		})
	}
	if err := New(nil, nil).appendAdminAudit(nil, "", "", "", "", nil); err == nil {
		t.Fatal("missing audit gate must fail")
	}
}
