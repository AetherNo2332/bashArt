package agent

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/report"
)

// ContextProviderName is the S4 agentcontext provider name of critique.
const ContextProviderName = "critique.report.context"

// ContextProvider implements capability/agentcontext/api.Provider over the
// critique service. It is read-only, retryable and side-effect free: Fetch only
// calls ListReports/ListReviews, which authorize the caller's read on the
// source scope through the module authorizer. It never starts a review,
// retries a step or touches an image. A non-critique scope yields no fragments.
type ContextProvider struct {
	service service
}

// NewContextProvider validates the provider dependency.
func NewContextProvider(service service) (*ContextProvider, error) {
	if service == nil {
		return nil, fmt.Errorf("%w: critique agent service is required", api.ErrInvalid)
	}
	return &ContextProvider{service: service}, nil
}

// Name is the unique provider name.
func (p *ContextProvider) Name() string { return ContextProviderName }

// Requirement is optional: missing context never blocks the step.
func (p *ContextProvider) Requirement() agentcontextapi.Requirement {
	return agentcontextapi.Optional
}

// Fetch returns a bounded read-only fragment for the latest report of the
// critique source selected in the turn (and the latest review status when it is
// not a succeeded report). Fragment keys carry the report/review identity, so a
// new version is delivered once and an identical restored attempt dedupes.
func (p *ContextProvider) Fetch(ctx context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
	if strings.TrimSpace(turn.OwnerUserID) == "" {
		return nil, fmt.Errorf("%w: an authenticated owner is required for critique context", api.ErrInvalid)
	}
	caller := api.Caller{UserID: turn.OwnerUserID}
	source, ok := sourceFromTurn(turn)
	if !ok {
		return nil, nil
	}
	reports, err := p.service.ListReports(ctx, caller, source)
	if err != nil {
		return nil, err
	}
	reviews, err := p.service.ListReviews(ctx, caller, source)
	if err != nil {
		return nil, err
	}
	fragments := make([]agentcontextapi.Fragment, 0, 2)
	if len(reports) > 0 {
		latest := reports[0]
		payload, perr := report.Unmarshal(latest.Payload)
		if perr != nil {
			return nil, perr
		}
		text := reportContextText(latest, payload, len(reports))
		fragments = append(fragments, agentcontextapi.Fragment{
			ID: "critique.report." + latest.ID, Key: "critique.report:" + latest.ID,
			Provider: ContextProviderName, Title: fmt.Sprintf("Critique 批改报告 v%d", latest.Version),
			Text: text, Tokens: utf8.RuneCountInString(text),
		})
	}
	if len(reviews) > 0 {
		latest := reviews[0]
		text := reviewContextText(latest)
		fragments = append(fragments, agentcontextapi.Fragment{
			ID:       "critique.review." + latest.ID,
			Key:      fmt.Sprintf("critique.review:%s:%s:%d", latest.ID, latest.Status, latest.Revision),
			Provider: ContextProviderName, Title: "Critique 批改进度",
			Text: text, Tokens: utf8.RuneCountInString(text),
		})
	}
	return fragments, nil
}

// sourceFromTurn resolves the critique source from the server-side scope first
// and from a selection only as a locator. Selections never grant access: the
// service authorization and owner-scoped store still decide.
func sourceFromTurn(turn agentcontextapi.Turn) (api.SourceRef, bool) {
	if turn.Scope.Type == api.ScopeTypeAsset && strings.TrimSpace(turn.Scope.ID) != "" {
		id := strings.TrimSpace(turn.Scope.ID)
		return api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: id}, ObjectID: id, Kind: api.SourceKindImage}, true
	}
	for _, selection := range turn.Selections {
		kind := strings.ToLower(strings.TrimSpace(selection.Kind))
		if kind != "asset" && kind != "asset_image" && kind != "image" {
			continue
		}
		id := strings.TrimSpace(selection.Ref)
		if id == "" {
			id = strings.TrimSpace(selection.ID)
		}
		if id == "" {
			continue
		}
		return api.SourceRef{Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: id}, ObjectID: id, Kind: api.SourceKindImage}, true
	}
	return api.SourceRef{}, false
}

func reportContextText(view api.ReportView, payload api.ReportPayload, history int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "批改报告 %s（版本 v%d，%s；历史共 %d 版）\n", view.ID, view.Version, view.Status, history)
	if view.Stale {
		b.WriteString("状态：已过期，原因 " + strings.Join(view.StaleReasons, ",") + "\n")
	} else {
		b.WriteString("状态：当前有效\n")
	}
	fmt.Fprintf(&b, "来源版本：%s；输入指纹：%s；规则版本：%s\n", view.Source.Version, view.InputFingerprint, view.RubricVersion)
	fmt.Fprintf(&b, "场景：%s（置信度 %.2f）%s\n", payload.Scene.Scene, payload.Scene.Confidence, payload.Scene.Reason)
	fmt.Fprintf(&b, "结论：%s（严重 %d / 重要 %d / 次要 %d）；%s\n", payload.Summary.Verdict,
		payload.Summary.CriticalCount, payload.Summary.MajorCount, payload.Summary.MinorCount, payload.Summary.Overall)
	limit := len(payload.PriorityIssues)
	if limit > 5 {
		limit = 5
	}
	if limit > 0 {
		b.WriteString("优先问题：\n")
	}
	for _, issue := range payload.PriorityIssues[:limit] {
		where := "global"
		if issue.Location.Scope == api.LocationBox && issue.Location.Box != nil {
			where = fmt.Sprintf("box(x=%.2f,y=%.2f,w=%.2f,h=%.2f)", issue.Location.Box.X, issue.Location.Box.Y,
				issue.Location.Box.Width, issue.Location.Box.Height)
		}
		fmt.Fprintf(&b, "- [%s] %s（%s，%s）：%s；位置：%s；下一步：%s；复核：%s\n", issue.Severity, issue.Title,
			issue.Dimension, issue.ID, issue.Reason, where, issue.NextStep, issue.Recheck)
	}
	return b.String()
}

func reviewContextText(job api.ReviewJob) string {
	var b strings.Builder
	fmt.Fprintf(&b, "批改任务 %s：状态 %s", job.ID, job.Status)
	if job.ErrorCode != "" {
		b.WriteString("（" + job.ErrorCode + "）")
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "来源版本：%s；规则版本：%s\n", job.Source.Version, job.RubricVersion)
	if job.ReportID != "" {
		b.WriteString("报告：" + job.ReportID + "\n")
	}
	return b.String()
}
