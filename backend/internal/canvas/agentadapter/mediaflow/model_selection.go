package mediaflow

import (
	"errors"
	"yingce/backend/internal/logicalmodel"
)

// validateCloudAgentModelSelectionInput rejects malformed or legacy selections
// without resolving the selection id, so callers can fail closed even when the
// runtime dependency is missing.
func validateCloudAgentModelSelectionInput(raw string, a *Args) error {
	if err := validateCloudAgentModelSelectionFields(raw); err != nil {
		return err
	}
	if a.SelectionID == "" {
		if legacy := firstCloudAgentLegacySelectionField(raw); legacy != "" {
			return cloudAgentModelQueryRequired(legacy, "该字段已不再是模型选择方式；请先调用 model_list，再把返回的 selectionId 原样传入")
		}
		return cloudAgentModelQueryRequired("selectionId", "缺少模型选择：请先调用 model_list，选择返回的 selectionId；仅当调用允许省略模型时才使用项目默认模型")
	}
	if a.LogicalModelID != "" || a.ChannelID != "" || a.ChannelModelKey != "" {
		return cloudAgentFieldError("selectionId", "mutually_exclusive", "模型选择冲突：selectionId 与其他模型选择字段不得混用，只能给 selectionId")
	}
	return nil
}

func (s *Runtime) validateCloudAgentModelSelection(userID, raw string, a *Args, serverDefaultFlags ...bool) error {
	serverDefault := len(serverDefaultFlags) > 0 && serverDefaultFlags[0]
	if serverDefault {
		if err := validateCloudAgentModelSelectionFields(raw); err != nil {
			return err
		}
		return validateCloudAgentResolvedSelection(a)
	}
	if err := validateCloudAgentModelSelectionInput(raw, a); err != nil {
		return err
	}
	selection, err := s.resolveCloudAgentSelectionID(userID, a.SelectionID)
	if err != nil {
		return err
	}
	a.LogicalModelID, a.ChannelID, a.ChannelModelKey = selection.LogicalModelID, selection.ChannelID, selection.ChannelModelKey
	a.ChannelModelID = selection.ChannelModelID
	return nil
}

func validateCloudAgentResolvedSelection(a *Args) error {
	switch {
	case a.LogicalModelID != "" && (a.ChannelID != "" || a.ChannelModelKey != ""):
		return cloudAgentFieldError("logicalModelId", "mutually_exclusive", "服务端解析的模型选择同时包含逻辑模型与渠道模型")
	case a.LogicalModelID != "":
		return nil
	case a.ChannelID == "" && a.ChannelModelKey == "":
		return cloudAgentModelQueryRequired("selectionId", "缺少模型选择：请先调用 model_list 获取 selectionId")
	case a.ChannelID == "" || a.ChannelModelKey == "":
		return cloudAgentFieldError("selectionId", "invalid_value", "服务端解析的渠道模型选择不完整")
	default:
		return nil
	}
}

func validateCloudAgentModelSelectionFields(raw string) error {
	err := logicalmodel.ValidateSelectionFields(raw)
	if err == nil {
		return nil
	}
	var issue *logicalmodel.SelectionFieldIssue
	if errors.As(err, &issue) {
		return cloudAgentFieldError(issue.Field, issue.Reason, issue.Message)
	}
	return cloudAgentJSONArgumentError(err)
}

func firstCloudAgentLegacySelectionField(raw string) string {
	return logicalmodel.FirstLegacySelectionField(raw)
}

func cloudAgentModelSelectionProvided(raw string) bool {
	return logicalmodel.SelectionProvided(raw)
}

func (r *Runtime) ProjectDefault(run Run, raw string, args Args) (Args, bool, error) {
	if r == nil {
		return args, false, ErrUnavailable
	}
	used, err := r.projectDefault(run, raw, &args)
	return args, used, err
}
func (r *Runtime) ModelName(args Args) (string, error) {
	if r == nil {
		return "", ErrUnavailable
	}
	return r.modelName(args)
}
func (r *Runtime) ValidateSelection(userID, raw string, args Args, serverDefault bool) (Args, error) {
	if serverDefault {
		if err := validateCloudAgentModelSelectionFields(raw); err != nil {
			return args, err
		}
		return args, validateCloudAgentResolvedSelection(&args)
	}
	if err := validateCloudAgentModelSelectionInput(raw, &args); err != nil {
		return args, err
	}
	if r == nil {
		return args, ErrUnavailable
	}
	selection, err := r.resolveCloudAgentSelectionID(userID, args.SelectionID)
	if err != nil {
		return args, err
	}
	args.LogicalModelID, args.ChannelID, args.ChannelModelKey = selection.LogicalModelID, selection.ChannelID, selection.ChannelModelKey
	args.ChannelModelID = selection.ChannelModelID
	return args, nil
}
func ValidateResolvedSelection(args Args) error { return validateCloudAgentResolvedSelection(&args) }

func (r *Runtime) BindSelection(userID string, args Args) (Args, error) {
	if r == nil {
		return args, ErrUnavailable
	}
	err := r.bindSelection(userID, &args)
	return args, err
}
