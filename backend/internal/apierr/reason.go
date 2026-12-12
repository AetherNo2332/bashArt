package apierr

import (
	"fmt"
	"sort"
)

// Surface 是 reason 的合同命名空间；三者共享生成工具，但不合并业务语义。
type Surface string

const (
	SurfaceHTTP   Surface = "http"
	SurfaceCanvas Surface = "canvas"
	SurfaceAgent  Surface = "agent"
)

// ReasonSpec 描述一个 surface 内的稳定 reason。
type ReasonSpec struct {
	Surface     Surface
	Value       string
	Owner       string
	SharedWith  []Surface
	OpenAPI     bool
	Description string
}

var registries = map[Surface]map[string]ReasonSpec{}

// registrationErrors 记录 init 期的非法登记；生产路径不 panic，契约测试读取并失败。
var registrationErrors []error

func register(surface Surface, specs ...ReasonSpec) {
	if registries[surface] == nil {
		registries[surface] = map[string]ReasonSpec{}
	}
	for _, spec := range specs {
		spec.Surface = surface
		if spec.Value == "" {
			registrationErrors = append(registrationErrors, fmt.Errorf("apierr: empty reason value on surface %q", surface))
			continue
		}
		if spec.Owner == "" {
			registrationErrors = append(registrationErrors, fmt.Errorf("apierr: reason %q on surface %q has no owner", spec.Value, surface))
		}
		if _, exists := registries[surface][spec.Value]; exists {
			registrationErrors = append(registrationErrors, fmt.Errorf("apierr: reason %q registered twice on surface %q", spec.Value, surface))
			continue
		}
		registries[surface][spec.Value] = spec
	}
}

// RegistrationErrors 暴露 init 期登记问题，供契约测试断言；正常应为空。
func RegistrationErrors() []error {
	return append([]error(nil), registrationErrors...)
}

// ValidateSharing 校验 SharedWith 双向对称：声明的目标 surface 必须登记同值，
// 且反向把本 surface 列为共享来源，避免只在一侧声明。
func ValidateSharing() []error {
	var problems []error
	for surface, values := range registries {
		for value, spec := range values {
			for _, shared := range spec.SharedWith {
				target, ok := Lookup(shared, value)
				if !ok {
					problems = append(problems, fmt.Errorf("apierr: reason %q on %q declares shared surface %q but it is not registered there", value, surface, shared))
					continue
				}
				if !containsSurface(target.SharedWith, surface) {
					problems = append(problems, fmt.Errorf("apierr: reason %q shared %q -> %q but reverse declaration is missing", value, surface, shared))
				}
			}
		}
	}
	return problems
}

func containsSurface(surfaces []Surface, want Surface) bool {
	for _, surface := range surfaces {
		if surface == want {
			return true
		}
	}
	return false
}

// Lookup 返回指定 surface 的 reason 定义。
func Lookup(surface Surface, value string) (ReasonSpec, bool) {
	spec, ok := registries[surface][value]
	return spec, ok
}

// Validate 校验 reason 是否登记在指定 surface。
func Validate(surface Surface, value string) error {
	if value == "" {
		return fmt.Errorf("apierr: empty reason for surface %q", surface)
	}
	if _, ok := Lookup(surface, value); !ok {
		return fmt.Errorf("apierr: reason %q is not registered for surface %q", value, surface)
	}
	return nil
}

// Snapshot 返回按 surface/value 稳定排序的注册表副本，供前端生成或契约比对。
func Snapshot() []ReasonSpec {
	surfaces := make([]string, 0, len(registries))
	for surface := range registries {
		surfaces = append(surfaces, string(surface))
	}
	sort.Strings(surfaces)
	out := make([]ReasonSpec, 0)
	for _, surface := range surfaces {
		values := make([]string, 0, len(registries[Surface(surface)]))
		for value := range registries[Surface(surface)] {
			values = append(values, value)
		}
		sort.Strings(values)
		for _, value := range values {
			spec := registries[Surface(surface)][value]
			spec.SharedWith = append([]Surface(nil), spec.SharedWith...)
			out = append(out, spec)
		}
	}
	return out
}

func shared(surface Surface, values ...string) []Surface {
	out := make([]Surface, 0, len(values))
	for _, value := range values {
		if value != string(surface) {
			out = append(out, Surface(value))
		}
	}
	return out
}
