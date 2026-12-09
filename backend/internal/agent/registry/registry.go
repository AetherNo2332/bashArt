// Package registry owns definition and executable tool admission. Payloads are
// generic caller values: neither a product state nor the application Service
// enters a port. Schemas cross the boundary as JSON, never untyped maps.
package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/profiles"
	"yingce/backend/internal/agent/read"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
)

var ErrUnavailable = errors.New("Agent registry dependency unavailable")

type Tool[P any] struct {
	Name           string
	Order          int
	Version        int
	Businesses     []string
	Platform       bool
	WriteOnly      bool
	Allowed        bool
	Executable     bool
	Schema         json.RawMessage
	ReadOnlySchema json.RawMessage
	Payload        P
}
type Definition[A any] struct {
	profiles.Definition
	Authorizer A
	Authorized bool
}

func ValidID(id string, maxRunes int) bool {
	return agentruntime.ValidateIdentifier(id, "Agent 配置 ID", maxRunes) == nil
}

func Register[P any](tools map[string]Tool[P], value Tool[P]) error {
	if tools == nil || !tool.ValidName(value.Name) || strings.HasPrefix(value.Name, "agent_tools_") || !tool.SchemaValid(value.Name, value.Schema) || value.Version <= 0 || !value.Executable || tools[value.Name].Version != 0 || (!value.Platform && len(value.Businesses) == 0) {
		return capability.NewConfigurationError("工具注册无效或重复", value.Name)
	}
	if value.ReadOnlySchema != nil && !tool.SchemaValid(value.Name, value.ReadOnlySchema) {
		return capability.NewConfigurationError("工具 Schema 变体无效", value.Name)
	}
	tools[value.Name] = value
	return nil
}
func Validate[A, P any](definition Definition[A], tools map[string]Tool[P]) error {
	if !ValidID(definition.ID, 80) || definition.Version <= 0 || definition.BusinessType == "" {
		return fmt.Errorf("invalid Agent definition identity %q v%d", definition.ID, definition.Version)
	}
	if !definition.Authorized {
		return fmt.Errorf("missing object authorizer for %q", definition.BusinessType)
	}
	if definition.BusinessTools == nil {
		return fmt.Errorf("Agent definition %q must declare businessTools", definition.ID)
	}
	seen := map[string]bool{}
	for _, name := range definition.BusinessTools {
		t := tools[name]
		if seen[name] || !Applies(t, definition.Definition) {
			return capability.NewConfigurationError("业务工具未知、重复或不适用于该业务", name)
		}
		seen[name] = true
	}
	if definition.MemoryPolicy != "" && definition.MemoryPolicy != "off" && definition.MemoryPolicy != "scope" {
		return fmt.Errorf("invalid Agent memory policy in %q", definition.ID)
	}
	if definition.InteractionPolicy != "" && definition.InteractionPolicy != "ask_user" {
		return fmt.Errorf("invalid Agent interaction policy in %q", definition.ID)
	}
	return ValidateSkillScopes(definition.Definition)
}
func ValidateSkillScopes(definition profiles.Definition) error {
	for i, scope := range definition.DefaultSkillScopes {
		if (scope != "global" && scope != definition.BusinessType) || slices.Contains(definition.DefaultSkillScopes[:i], scope) {
			return fmt.Errorf("invalid default Skill scope %q in %q", scope, definition.ID)
		}
	}
	return nil
}
func Applies[P any](t Tool[P], d profiles.Definition) bool {
	return t.Executable && !t.Platform && slices.Contains(t.Businesses, d.BusinessType) && (!d.ReadOnly || !t.WriteOnly)
}
func Policy(d profiles.Definition) capability.Policy {
	return capability.Policy{DefinitionID: d.ID, DefinitionVersion: d.Version, BusinessType: d.BusinessType, BusinessTools: d.BusinessTools, ReadOnly: d.ReadOnly, InteractionPolicy: d.InteractionPolicy, MemoryPolicy: d.MemoryPolicy}
}
func Compile[A, P any](d Definition[A], admission capability.Admission, tools map[string]Tool[P]) (capability.Snapshot, error) {
	return capability.Compile(Policy(d.Definition), admission, func(name string) (int, bool) { t := tools[name]; return t.Version, t.Executable })
}
func CompileDirectory[A, P any](d Definition[A], admission capability.Admission, readOnly bool, tools map[string]Tool[P], write func(string) bool) (capability.Snapshot, []json.RawMessage, error) {
	if err := Validate(d, tools); err != nil {
		return capability.Snapshot{}, nil, err
	}
	caps, err := Compile(d, admission, tools)
	if err != nil {
		return caps, nil, err
	}
	selected := []Tool[P]{}
	for name := range caps.Tools {
		t := tools[name]
		if Eligible(t, readOnly) {
			selected = append(selected, t)
		} else {
			delete(caps.Tools, name)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Order < selected[j].Order })
	schemas := make([]json.RawMessage, 0, len(selected))
	for _, t := range selected {
		if t.WriteOnly || (!readOnly && t.ReadOnlySchema != nil && write != nil && write(t.Name)) {
			caps.WriteTools = append(caps.WriteTools, t.Name)
		}
		schemas = append(schemas, ModelSchema(t, readOnly))
	}
	return caps, schemas, nil
}
func Eligible[P any](t Tool[P], readOnly bool) bool { return (!readOnly || !t.WriteOnly) && t.Allowed }
func ModelSchema[P any](t Tool[P], readOnly bool) json.RawMessage {
	if readOnly && t.ReadOnlySchema != nil {
		return t.ReadOnlySchema
	}
	return t.Schema
}
func Allows(caps *capability.Snapshot, name string, fallback func(string) bool) bool {
	if caps != nil {
		err := read.AuthorizeDirectory(read.Directory{Version: caps.DirectoryVersion, Tools: caps.Tools, ReadOnly: caps.ReadOnly, WriteTools: caps.WriteTools}, name)
		if err == nil {
			return true
		}
		if !errors.Is(err, read.ErrNoDirectory) {
			return false
		}
	}
	return fallback != nil && fallback(name)
}
func AuthorizeTool[P any](caps *capability.Snapshot, t Tool[P], name string, allowed bool, authorize func() error) error {
	if !allowed {
		return kernel.Forbidden("工具未获本轮权限授权")
	}
	if caps == nil || !t.Executable || caps.Tools[name] != t.Version {
		return kernel.Forbidden("本轮工具执行器版本不可用")
	}
	if authorize == nil {
		return ErrUnavailable
	}
	return authorize()
}
func PreDispatch(caps *capability.Snapshot, disclosed, allowed bool, authorize, validate func() error) error {
	if caps == nil {
		return nil
	}
	if !disclosed || !allowed {
		return kernel.Forbidden("工具未获本轮权限授权")
	}
	if authorize == nil || validate == nil {
		return ErrUnavailable
	}
	if err := authorize(); err != nil {
		return err
	}
	return validate()
}
func ConversationTool(name string) bool {
	return name == "conversation_status" || name == "conversation_create" || name == "conversation_send"
}
func PermissionPermitted(caps *capability.Snapshot, business, mode string) bool {
	if mode == "auto" && (business == "platform" || business == "drama") {
		return false
	}
	if caps != nil {
		return !caps.ReadOnly
	}
	return business != "drama"
}
func AuthorizeRun(caps *capability.Snapshot, business string, verify, isolate, authorize func() error) error {
	if verify == nil || isolate == nil || authorize == nil {
		return ErrUnavailable
	}
	if err := verify(); err != nil {
		return err
	}
	if err := isolate(); err != nil {
		return err
	}
	if caps == nil || caps.BusinessType != business {
		return kernel.Forbidden("本轮 Agent 配置不属于当前业务")
	}
	return authorize()
}

// Dispatch preserves route precedence and requires a real receipt for a missing
// frozen executor. Payload never enters this package's validation surface.
func Dispatch[P any](name string, allowed bool, caps *capability.Snapshot, t Tool[P], conversation func() error, execute func(P) error, missing func(error) error, fallback func() error) error {
	if allowed && ConversationTool(name) {
		if conversation == nil {
			return ErrUnavailable
		}
		return conversation()
	}
	if allowed && caps != nil {
		if !t.Executable || t.Version != caps.Tools[name] {
			if missing == nil {
				return ErrUnavailable
			}
			return missing(capability.NewConfigurationError("冻结工具执行器不可用", name))
		}
		if execute == nil {
			return ErrUnavailable
		}
		return execute(t.Payload)
	}
	if fallback == nil {
		return ErrUnavailable
	}
	return fallback()
}

func VersionLookup[P any](tools map[string]Tool[P]) capability.ToolVersionLookup {
	return func(name string) (int, bool) { t := tools[name]; return t.Version, t.Executable }
}
