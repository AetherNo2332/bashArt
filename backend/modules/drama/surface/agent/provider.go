// Package agent is the Drama-owned read-only provider for the S4 Agent tool
// catalog. It registers only tools that read authorized episodes and shots: no
// tool writes a script, confirms, submits generation or charges money. Session
// lifecycle, run leases and registration stay with S4 / assembly.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"bashart/backend/foundation/toolapi"
	"bashart/backend/modules/drama/api"
)

// Reader is the narrow read-only Drama seam the provider depends on.
type Reader interface {
	ListWorks(ctx context.Context, caller api.Caller) ([]api.Work, error)
	ListEpisodes(ctx context.Context, caller api.Caller, workID string) ([]api.Episode, error)
	EpisodeContext(ctx context.Context, caller api.Caller, workID, episodeID string) (api.EpisodeContext, error)
}

// Deps is the provider's complete dependency statement.
type Deps struct {
	Reader Reader
}

// Provider implements toolapi.Provider for the three read-only Drama tools.
// It holds only the immutable Reader seam; every call re-authorizes.
type Provider struct {
	reader Reader
}

// New validates and builds the read-only provider.
func New(deps Deps) (*Provider, error) {
	if deps.Reader == nil {
		return nil, errors.New("drama/agent: Reader is required")
	}
	return &Provider{reader: deps.Reader}, nil
}

// Tool name constants (fully qualified <domain>.<resource>.<verb>).
const (
	ToolWorkList    = "drama.work.list"
	ToolEpisodeList = "drama.episode.list"
	ToolEpisodeRead = "drama.episode.read"
	ToolShotList    = "drama.shot.list"
)

// Tools returns the immutable read-only tool catalog of Drama.
//
// Every Drama tool declares both authorized runtime scopes explicitly: the
// work-scoped "drama" session and the episode-scoped "drama_episode" session.
// The catalog never widens a scope by naming convention; a tool is available
// under a scope only when that scope is listed here.
func (p *Provider) Tools() []toolapi.Spec {
	return []toolapi.Spec{
		{
			Name:         toolapi.Name(ToolWorkList),
			Version:      1,
			Surfaces:     []string{"agent"},
			Scopes:       []string{"drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["works"],"properties":{"works":{"type":"array"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
		{
			Name:         toolapi.Name(ToolEpisodeList),
			Version:      1,
			Surfaces:     []string{"agent"},
			Scopes:       []string{"drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["work_id"],"properties":{"work_id":{"type":"string","minLength":1}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["episodes"],"properties":{"episodes":{"type":"array"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
		{
			Name:         toolapi.Name(ToolEpisodeRead),
			Version:      1,
			Surfaces:     []string{"agent"},
			Scopes:       []string{"drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["work_id","episode_id"],"properties":{"work_id":{"type":"string","minLength":1},"episode_id":{"type":"string","minLength":1}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["episode","shots"],"properties":{"episode":{"type":"object"},"shots":{"type":"array"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
		{
			Name:         toolapi.Name(ToolShotList),
			Version:      1,
			Surfaces:     []string{"agent"},
			Scopes:       []string{"drama", "drama_episode"},
			InputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["work_id","episode_id"],"properties":{"work_id":{"type":"string","minLength":1},"episode_id":{"type":"string","minLength":1}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","required":["shots"],"properties":{"shots":{"type":"array"}}}`),
			Write:        false,
			Approval:     toolapi.ApprovalNone,
		},
	}
}

type episodeListArgs struct {
	WorkID string `json:"work_id"`
}

type episodeReadArgs struct {
	WorkID    string `json:"work_id"`
	EpisodeID string `json:"episode_id"`
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return fmt.Errorf("%w: args are required", api.ErrInvalid)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: args: %v", api.ErrInvalid, err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing args content", api.ErrInvalid)
	}
	return nil
}

// Invoke executes one read-only tool call. The caller is the trusted principal
// minted by S4 from the worker lease; the work is authorized on every call, so
// a resumed session re-checks access.
func (p *Provider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	caller := api.Caller{UserID: call.Caller.UserID, TenantID: call.Caller.TenantID}
	if caller.UserID == "" {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrDenied, Message: "caller is required"}
	}
	var payload any
	switch string(call.Name) {
	case ToolWorkList:
		var args struct{}
		if err := decodeArgs(call.Args, &args); err != nil {
			return toolapi.Result{}, classify(err)
		}
		works, err := p.reader.ListWorks(ctx, caller)
		if err != nil {
			return toolapi.Result{}, classify(err)
		}
		payload = map[string]any{"works": works}
	case ToolEpisodeList:
		var args episodeListArgs
		if err := decodeArgs(call.Args, &args); err != nil {
			return toolapi.Result{}, classify(err)
		}
		episodes, err := p.reader.ListEpisodes(ctx, caller, args.WorkID)
		if err != nil {
			return toolapi.Result{}, classify(err)
		}
		payload = map[string]any{"episodes": episodes}
	case ToolEpisodeRead:
		var args episodeReadArgs
		if err := decodeArgs(call.Args, &args); err != nil {
			return toolapi.Result{}, classify(err)
		}
		view, err := p.reader.EpisodeContext(ctx, caller, args.WorkID, args.EpisodeID)
		if err != nil {
			return toolapi.Result{}, classify(err)
		}
		payload = view
	case ToolShotList:
		var args episodeReadArgs
		if err := decodeArgs(call.Args, &args); err != nil {
			return toolapi.Result{}, classify(err)
		}
		view, err := p.reader.EpisodeContext(ctx, caller, args.WorkID, args.EpisodeID)
		if err != nil {
			return toolapi.Result{}, classify(err)
		}
		payload = map[string]any{"shots": view.Shots}
	default:
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInvalid, Message: "unknown drama tool"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return toolapi.Result{}, &toolapi.Error{Class: toolapi.ErrInternal, Message: "encode result"}
	}
	return toolapi.Result{Content: []toolapi.Content{{Kind: "json", Text: string(body)}}}, nil
}

func classify(err error) error {
	te := &toolapi.Error{Message: err.Error()}
	switch {
	case errors.Is(err, api.ErrDenied), errors.Is(err, api.ErrFeatureDisabled):
		te.Class = toolapi.ErrDenied
	case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrCrossWork), errors.Is(err, api.ErrNotFound):
		te.Class = toolapi.ErrInvalid
	case errors.Is(err, api.ErrUnavailable):
		te.Class = toolapi.ErrUnavailable
	default:
		te.Class = toolapi.ErrInternal
	}
	return te
}

// AnalysisInstruction is the fixed read-only instruction for a D10 episode
// analysis session. Suggestions produced by the model stay ephemeral: they
// never write a script, confirm or submit generation.
const AnalysisInstruction = "你是短剧分集分析助手。只能阅读给定作品的分集、镜头、提示词与成片状态；输出建议不写回剧本、不确认、不提交生成。恢复会话时必须重新读取并遵守当前授权。"

// AnalysisInput is the read-only payload handed to an S4 session for episode
// analysis: the current authorized context plus the read-only instruction.
type AnalysisInput struct {
	Instruction string             `json:"instruction"`
	Context     api.EpisodeContext `json:"context"`
}

// AnalysisInput reads the authorized episode context for a D10 analysis
// session. It writes nothing and charges nothing.
func (p *Provider) AnalysisInput(ctx context.Context, caller api.Caller, workID, episodeID string) (AnalysisInput, error) {
	view, err := p.reader.EpisodeContext(ctx, caller, workID, episodeID)
	if err != nil {
		return AnalysisInput{}, classify(err)
	}
	return AnalysisInput{Instruction: AnalysisInstruction, Context: view}, nil
}

var _ toolapi.Provider = (*Provider)(nil)
