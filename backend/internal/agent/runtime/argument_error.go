package runtime

import (
	"encoding/json"
	"errors"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
)

// JSONArgumentError preserves the established tool guidance without exposing
// model-controlled keys/values or raw decoder diagnostics.
func JSONArgumentError(err error) error {
	message := "工具参数 JSON 格式无效，请按参数规范修正后重试"
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, agenttool.ErrJSONSingleObject):
		message = "工具参数必须是单个 JSON 对象，不能是字符串、数组、null 或多个对象；无参数时传 {}"
	case errors.As(err, &typeErr):
		message = "工具参数字段类型不匹配，请按参数规范使用整数、字符串或数组，不要把数字或数组写成字符串"
	case err != nil && strings.HasPrefix(err.Error(), "json: unknown field "):
		message = "工具参数含有不支持的字段，请移除参数规范以外的字段后重试"
	}
	return NewArgumentError(kernel.BadAuthRequest(message))
}
