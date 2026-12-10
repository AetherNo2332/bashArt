package registry

import (
	"maps"
	"yingce/backend/internal/agent/profiles"
	"yingce/backend/internal/kernel"
)

// Bindings preserves executable caller payload identities without importing a
// concrete runtime. bind attaches the already-registered tools and authorizer.
type Bindings[D, P any] struct {
	Definition func(D) Definition[bool]
	Clone      func(D) D
	Bind       func(D, map[string]Tool[P]) D
}

func NewDefinitions[D, P any](definitions []D, base map[string]Tool[P], additional []Tool[P], binding Bindings[D, P]) (*profiles.DefinitionRegistry[D], map[string]Tool[P], error) {
	if binding.Definition == nil || binding.Clone == nil || binding.Bind == nil {
		return nil, nil, ErrUnavailable
	}
	tools := maps.Clone(base)
	if tools == nil {
		tools = map[string]Tool[P]{}
	}
	for _, t := range additional {
		t.Order = len(tools)
		if err := Register(tools, t); err != nil {
			return nil, nil, err
		}
	}
	core, err := profiles.NewDefinitionRegistry([]D(nil), func(d D) profiles.DefinitionMeta { return binding.Definition(d).Definition.Meta() }, binding.Clone)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range definitions {
		d = binding.Bind(d, tools)
		if err := Validate(binding.Definition(d), tools); err != nil {
			return nil, nil, err
		}
		if err := core.Add(d); err != nil {
			return nil, nil, err
		}
	}
	if err := core.ValidateDefaults(); err != nil {
		return nil, nil, err
	}
	return core, tools, nil
}
func AddDefinition[D, P any](core *profiles.DefinitionRegistry[D], definition D, tools map[string]Tool[P], binding Bindings[D, P]) error {
	if core == nil || binding.Definition == nil || binding.Bind == nil {
		return ErrUnavailable
	}
	definition = binding.Bind(definition, tools)
	if err := Validate(binding.Definition(definition), tools); err != nil {
		return err
	}
	return core.Add(definition)
}
func Resolve[D any](core *profiles.DefinitionRegistry[D], business, id string) (D, error) {
	d, ok := core.Resolve(business, id)
	if !ok {
		err := kernel.BadAuthRequest("该业务未注册所选 Agent 配置")
		err.Reason = "agent_definition_unavailable"
		return d, err
	}
	return d, nil
}
func Frozen[D any](core *profiles.DefinitionRegistry[D], id string, version int, business string, project func(D) profiles.Definition) (D, error) {
	d, ok := core.Frozen(id, version)
	if !ok || project == nil || project(d).BusinessType != business {
		err := kernel.NewAppError(409, "本轮冻结的 Agent 配置版本不可用")
		err.Reason = "agent_definition_version_unavailable"
		var zero D
		return zero, err
	}
	return d, nil
}

// BuiltinDefinitions describes supported versioned policies; object authorization
// and tool executor payloads are bound by the caller before they can be indexed.
func BuiltinDefinitions() []profiles.Definition {
	drama := profiles.Definition{ID: "drama.analysis", Version: 1, BusinessType: "drama", IsDefault: true, ReadOnly: true, BusinessTools: []string{"task_get", "drama_read_episode"}, MemoryPolicy: "off", DefaultSkillScopes: []string{"global", "drama"}}
	scoped := drama
	scoped.Version = 2
	interactive := scoped
	interactive.Version = 3
	interactive.InteractionPolicy = "ask_user"
	platform := profiles.Definition{ID: "platform.default", Version: 1, BusinessType: "platform", IsDefault: true, ReadOnly: true, BusinessTools: []string{}, AllowUserSkills: false, InteractionPolicy: "ask_user", MemoryPolicy: "off"}
	canvas := profiles.Definition{ID: "canvas.default", Version: 2, BusinessType: "canvas", IsDefault: true, BusinessTools: []string{"director", "canvas_list_node_types", "canvas_list_assets", "shortplay_list_assets", "canvas_read_content", "canvas_search_nodes", "canvas_get_state", "canvas_read_batch_table", "task_get", "canvas_inspect_image", "canvas_undo", "canvas", "canvas_redo", "canvas_bind_asset", "shortplay_asset", "model_list", "storyboard", "canvas_create_character", "canvas_edit_batch_table", "canvas_apply_ops", "canvas_arrange_nodes", "generate_media", "media_batch_control", "canvas_build_board", "canvas_preflight", "web_search", "conversation_status", "conversation_create", "conversation_send"}, AllowUserSkills: true, InteractionPolicy: "ask_user", MemoryPolicy: "off", DefaultSkillScopes: []string{"global", "canvas"}}
	return []profiles.Definition{canvas, drama, scoped, interactive, platform}
}
