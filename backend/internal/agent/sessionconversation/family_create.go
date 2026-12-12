package sessionconversation

import (
	"strings"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (f Family) Create(run *model.CloudAgentExecution, parent runtime.CloudAgentRequest, arguments string) (Created, error) {
	if run == nil || nilPort(f.Store) || f.Host.Create == nil {
		return Created{}, ErrUnavailable
	}
	args, name, prompt, err := createArguments(arguments)
	if err != nil {
		return Created{}, err
	}
	existing, err := f.FindByName(run.UserID, parent.CanvasID, name)
	if err != nil {
		return Created{}, err
	}
	if existing != nil {
		expectedID := runtime.ExecutionID(run.UserID, conversation.CreateIdempotencyKey(run.ID, name))
		if existing.ID != expectedID {
			return Created{}, kernel.BadAuthRequest("会话 name「" + name + "」在本画布已存在；换一个更具体的名字（例如补上场次或环节）后重试")
		}
		id, _ := f.Identity(existing)
		return Created{Creation: Creation{ConversationID: id, Name: name, RunID: existing.ID, PromptSummary: kernel.TruncateRunes(prompt, conversation.SummaryRunes)}}, nil
	}
	req, err := CreateRequest(f.Focus, run.UserID, run.ID, parent, args, name, prompt)
	if err != nil {
		return Created{}, err
	}
	id, parentName := f.Identity(run)
	child, err := f.Host.Create(req, Facts{Name: name, ParentID: id, ParentName: parentName})
	if err != nil {
		return Created{}, err
	}
	if child.ConversationID == "" {
		child.ConversationID = child.RunID
	}
	child.Name, child.PromptSummary = name, kernel.TruncateRunes(prompt, conversation.SummaryRunes)
	return Created{Creation: child, Fresh: true}, nil
}
func createArguments(arguments string) (CreateArgs, string, string, error) {
	var args CreateArgs
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return args, "", "", runtime.JSONArgumentError(err)
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return args, "", "", kernel.BadAuthRequest("conversation_create 必须提供 name：语义化短名（≤24 字符，例：第一场分镜处理），不接受随机字符串")
	}
	if err := conversation.ValidateName(name); err != nil {
		return args, "", "", kernel.BadAuthRequest("会话 name 无效：" + err.Error())
	}
	if err := ValidatePrompt(args.Prompt, 16000); err != nil {
		return args, "", "", err
	}
	return args, name, strings.TrimSpace(args.Prompt), nil
}
func ValidatePrompt(value string, maxRunes int) error { return runtime.ValidatePrompt(value, maxRunes) }
