// Package agent exposes Home-scoped generation tools through Workbench.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"bashart/backend/foundation/toolapi"
	workbenchapi "bashart/backend/modules/workbench/api"
)

const (
	ToolModels = "workbench.generation.models"
	ToolQuote  = "workbench.generation.quote"
	ToolImage  = "workbench.image.generate"
	ToolVideo  = "workbench.video.generate"
	ToolStatus = "workbench.generation.status"
)

type Workbench interface {
	AgentModels(context.Context, string) ([]workbenchapi.AgentModel, error)
	AgentQuote(context.Context, workbenchapi.Principal, workbenchapi.TaskRequest) (workbenchapi.AgentQuote, error)
	AgentSubmit(context.Context, workbenchapi.Principal, workbenchapi.TaskRequest) (workbenchapi.Result, error)
	AgentStatus(context.Context, workbenchapi.Principal, string) (workbenchapi.TaskView, error)
}
type Deps struct {
	Workbench Workbench
	Resolve   func(context.Context, string) (workbenchapi.Principal, error)
}
type Provider struct{ deps Deps }

func New(d Deps) (*Provider, error) {
	if d.Workbench == nil || d.Resolve == nil {
		return nil, errors.New("workbench/agent: Workbench is required")
	}
	return &Provider{d}, nil
}

func SchemaProvider() *Provider { return &Provider{} }

func generationSchema(kind string) json.RawMessage {
	props := map[string]any{}
	for _, field := range []string{"model", "prompt", "resolution"} {
		props[field] = map[string]any{"type": "string", "minLength": 1}
	}
	required := []string{"model", "prompt", "resolution"}
	if kind == "" {
		props["kind"] = map[string]any{"type": "string", "enum": []string{"image", "video"}}
		required = append(required, "kind")
	}
	if kind != "image" {
		props["duration_seconds"] = map[string]any{"type": "integer", "minimum": 1}
	}
	if kind == "video" {
		required = append(required, "duration_seconds")
	}
	raw, err := json.Marshal(struct {
		Type                 string         `json:"type"`
		Properties           map[string]any `json:"properties"`
		Required             []string       `json:"required"`
		AdditionalProperties bool           `json:"additionalProperties"`
	}{"object", props, required, false})
	if err != nil {
		panic(err)
	}
	return raw
}

func (p *Provider) Tools() []toolapi.Spec {
	read := func(n, description, s string) toolapi.Spec {
		return toolapi.Spec{Name: toolapi.Name(n), Description: description, Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"home"}, InputSchema: json.RawMessage(s), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}}
	}
	write := func(n, medium string) toolapi.Spec {
		kind, _ := generationKind(n)
		description := "用户明确要求创作时，提交一次文生" + medium + "。沿用已选模型 code 和规格，缺少时先查模型。审批卡自动报价并确认，直接调用即可。用用户的语言只回答本次结果。用户跳过时结束，例如“已跳过，这次没有生成。”收到 queued 时结束，例如“已提交，进度和结果会显示在任务卡里。”"
		return toolapi.Spec{Name: toolapi.Name(n), Description: description, Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"home"}, InputSchema: generationSchema(kind), Write: true, Approval: toolapi.ApprovalAlways, Cost: toolapi.CostHint{Unit: "task", Note: "price shown in approval preview"}}
	}
	return []toolapi.Spec{
		read(ToolModels, "按类型选模型，已知分辨率或视频秒数就传入筛选。models 的键是 model 参数，seconds 是可选秒数或范围。复用已知结果。无匹配时说明限制，停止提交。", `{"type":"object","additionalProperties":false,"required":["kind"],"properties":{"kind":{"type":"string","enum":["image","video"]},"resolution":{"type":"string","minLength":1},"duration_seconds":{"type":"integer","minimum":1}}}`),
		read(ToolQuote, "仅用于用户询价。使用可用模型 code 和分辨率，视频必填 duration_seconds，图片不填。简短回答规格和 amount_microcredits 原值（微积分），无需换算。只询价时到此停止。", string(generationSchema(""))),
		write(ToolImage, "图"),
		write(ToolVideo, "视频"),
		read(ToolStatus, "用户追问进度时，从本会话对应回执取 task_id 查询一次。仅任务不明确时追问。根据返回状态用一句话回答，例如成功时“做好了，可以在任务卡里预览或下载。”", `{"type":"object","additionalProperties":false,"required":["task_id"],"properties":{"task_id":{"type":"string","minLength":1}}}`),
	}
}

type args struct {
	Kind            string `json:"kind,omitempty"`
	Model           string `json:"model"`
	Prompt          string `json:"prompt"`
	Resolution      string `json:"resolution,omitempty"`
	DurationSeconds int    `json:"duration_seconds,omitempty"`
}

type modelQuery struct {
	Kind       string `json:"kind"`
	Resolution string `json:"resolution"`
	Duration   *int   `json:"duration_seconds"`
}

func (a modelQuery) menu(models []workbenchapi.AgentModel) map[string]any {
	choices := make(map[string]workbenchapi.AgentModel)
	for _, m := range models {
		if a.Duration != nil && !acceptsDuration(m.Seconds, *a.Duration) {
			continue
		}
		if r := strings.TrimSpace(a.Resolution); r != "" {
			i := slices.IndexFunc(m.Resolutions, func(name string) bool { return strings.EqualFold(name, r) })
			if i < 0 {
				continue
			}
			m.Resolutions = m.Resolutions[i : i+1]
		}
		choices[m.Code] = m
	}
	out := map[string]any{"models": choices}
	if len(choices) == 0 {
		out["reason"] = "no matching model"
		if len(models) == 0 {
			out["reason"] = "no text-to-" + a.Kind + " model"
		}
	}
	return out
}

func acceptsDuration(s *workbenchapi.AgentSeconds, n int) bool {
	if s == nil {
		return false
	}
	if len(s.Values) > 0 {
		return slices.Contains(s.Values, n)
	}
	v := float64(n)
	if (s.Min != nil && v < *s.Min) || (s.Max != nil && v > *s.Max) {
		return false
	}
	if s.Step != nil && *s.Step > 0 && s.Min != nil {
		steps := (v - *s.Min) / *s.Step
		return math.Abs(steps-math.Round(steps)) <= 1e-9
	}
	return true
}

func decode(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return errors.New("args are required")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		return errors.New("invalid tool arguments")
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return errors.New("trailing args content")
	}
	return nil
}
func (p *Provider) principal(ctx context.Context, c toolapi.Call) (workbenchapi.Principal, error) {
	if p.deps.Resolve != nil && c.Run.ScopeType == "home" && c.Run.ScopeID == "self" && c.Run.Surface == "agent" && c.Caller.UserID != "" {
		pr, err := p.deps.Resolve(ctx, c.Caller.UserID)
		if err == nil && pr.UserID == c.Caller.UserID && pr.Status == "active" {
			return pr, nil
		}
	}
	return workbenchapi.Principal{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "active Home principal required"}
}
func generationKind(n string) (string, bool) {
	switch n {
	case ToolImage:
		return "image", true
	case ToolVideo:
		return "video", true
	}
	return "", false
}
func req(k string, a args, max int64) workbenchapi.TaskRequest {
	params := map[string]any{}
	if k == "video" && a.DurationSeconds > 0 {
		params["videoSeconds"] = a.DurationSeconds
	}
	return workbenchapi.TaskRequest{Kind: k, Prompt: a.Prompt, Model: a.Model, Operation: "text_to_" + k, Resolution: a.Resolution, Parameters: params, MaxChargeMicrocredits: max}
}
func parseArgs(raw json.RawMessage, kind string) (args, error) {
	var a args
	if err := decode(raw, &a); err != nil {
		return args{}, err
	}
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(a.Kind))
		if kind != "image" && kind != "video" {
			return args{}, errors.New("kind must be image or video")
		}
	} else if a.Kind != "" {
		return args{}, errors.New("generation kind is fixed by the tool")
	}
	if strings.TrimSpace(a.Model) == "" || strings.TrimSpace(a.Prompt) == "" || strings.TrimSpace(a.Resolution) == "" {
		return args{}, errors.New("model, prompt and resolution are required")
	}
	if (kind == "video" && a.DurationSeconds < 1) || (kind == "image" && a.DurationSeconds != 0) {
		return args{}, errors.New("duration_seconds is required only for video")
	}
	return a, nil
}
func (p *Provider) PreviewApproval(ctx context.Context, c toolapi.Call) (toolapi.ApprovalPreview, error) {
	k, ok := generationKind(string(c.Name))
	if !ok {
		return toolapi.ApprovalPreview{}, invalid(errors.New("unknown generation tool"))
	}
	a, e := parseArgs(c.Args, k)
	if e != nil {
		return toolapi.ApprovalPreview{}, invalid(e)
	}
	pr, e := p.principal(ctx, c)
	if e != nil {
		return toolapi.ApprovalPreview{}, e
	}
	q, e := p.deps.Workbench.AgentQuote(ctx, pr, req(k, a, 0))
	if e != nil {
		return toolapi.ApprovalPreview{}, classify(e)
	}
	if q.AmountMicrocredits <= 0 {
		return toolapi.ApprovalPreview{}, &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "quote must be positive"}
	}
	summary := map[string]any{"kind": k, "model": strings.TrimSpace(a.Model), "prompt": strings.TrimSpace(a.Prompt), "resolution": strings.TrimSpace(a.Resolution), "amount_microcredits": q.AmountMicrocredits}
	if k == "video" {
		summary["duration_seconds"] = a.DurationSeconds
	}
	b, e := json.Marshal(summary)
	if e != nil {
		return toolapi.ApprovalPreview{}, e
	}
	return toolapi.ApprovalPreview{Summary: string(b), MaxChargeMicrocredits: q.AmountMicrocredits}, nil
}
func (p *Provider) Invoke(ctx context.Context, c toolapi.Call) (toolapi.Result, error) {
	pr, e := p.principal(ctx, c)
	if e != nil {
		return toolapi.Result{}, e
	}
	var payload any
	switch string(c.Name) {
	case ToolModels:
		var a modelQuery
		if e = decode(c.Args, &a); e != nil {
			return toolapi.Result{}, invalid(e)
		}
		a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
		if a.Kind != "image" && a.Kind != "video" {
			return toolapi.Result{}, invalid(errors.New("kind must be image or video"))
		}
		if a.Duration != nil && (a.Kind != "video" || *a.Duration < 1) {
			return toolapi.Result{}, invalid(errors.New("duration_seconds: positive video seconds only"))
		}
		v, x := p.deps.Workbench.AgentModels(ctx, a.Kind)
		if x != nil {
			return toolapi.Result{}, classify(x)
		}
		payload = a.menu(v)
	case ToolQuote:
		a, e := parseArgs(c.Args, "")
		if e != nil {
			return toolapi.Result{}, invalid(e)
		}
		k := strings.ToLower(strings.TrimSpace(a.Kind))
		v, x := p.deps.Workbench.AgentQuote(ctx, pr, req(k, a, 0))
		if x != nil {
			return toolapi.Result{}, classify(x)
		}
		payload = v
	case ToolImage, ToolVideo:
		k, _ := generationKind(string(c.Name))
		a, x := parseArgs(c.Args, k)
		if x != nil {
			return toolapi.Result{}, invalid(x)
		}
		if strings.TrimSpace(c.IdemKey) == "" {
			return toolapi.Result{}, invalid(errors.New("trusted idempotency key is required"))
		}
		if c.MaxChargeMicrocredits <= 0 {
			return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "approved charge limit is required"}
		}
		r := req(k, a, c.MaxChargeMicrocredits)
		r.IdempotencyKey = c.IdemKey
		v, x := p.deps.Workbench.AgentSubmit(ctx, pr, r)
		if x != nil {
			return toolapi.Result{}, classify(x)
		}
		payload = map[string]any{"task_id": v.TaskID, "kind": k, "status": "queued"}
	case ToolStatus:
		var a struct {
			TaskID string `json:"task_id"`
		}
		if e = decode(c.Args, &a); e != nil {
			return toolapi.Result{}, invalid(e)
		}
		if strings.TrimSpace(a.TaskID) == "" {
			return toolapi.Result{}, invalid(errors.New("task_id is required"))
		}
		v, x := p.deps.Workbench.AgentStatus(ctx, pr, a.TaskID)
		if x != nil {
			return toolapi.Result{}, classify(x)
		}
		payload = map[string]any{"status": v.Status, "progress": v.Progress, "billing_status": v.BillingStatus}
	default:
		return toolapi.Result{}, invalid(errors.New("unknown workbench agent tool"))
	}
	b, e := json.Marshal(payload)
	if e != nil {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "result encoding failed"}
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "json", Text: string(b)}}}, nil
}
func invalid(e error) error { return &toolapi.Error{Class: toolapi.ErrInvalid, Message: e.Error()} }
func classify(e error) error {
	switch {
	case errors.Is(e, workbenchapi.ErrInvalid):
		return &toolapi.Error{Class: toolapi.ErrInvalid, Message: "invalid settings; check generation.models"}
	case errors.Is(e, workbenchapi.ErrChargeLimitExceeded):
		return &toolapi.Error{Class: toolapi.ErrDenied, Message: "charge limit exceeded or insufficient credits"}
	case errors.Is(e, workbenchapi.ErrConflict):
		return &toolapi.Error{Class: toolapi.ErrDenied, Message: "task conflict or active limit"}
	case errors.Is(e, workbenchapi.ErrDenied), errors.Is(e, workbenchapi.ErrNotFound):
		return &toolapi.Error{Class: toolapi.ErrDenied, Message: "generation or task unavailable"}
	default:
		return &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "generation service unavailable"}
	}
}
