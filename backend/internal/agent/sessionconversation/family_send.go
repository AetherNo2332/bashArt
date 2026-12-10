package sessionconversation

import (
	"strings"
	"yingce/backend/internal/agent/conversation"
	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type SendResult struct {
	ConversationName string `json:"conversationName"`
	Delivered        string `json:"delivered"`
	MessageID        string `json:"messageId"`
}
type sendArgs struct {
	To           string `json:"to"`
	ToParent     bool   `json:"toParent"`
	Text         string `json:"text"`
	ContinueTurn *bool  `json:"continueTurn"`
}

func (f Family) Send(run *model.CloudAgentExecution, parent runtime.CloudAgentRequest, pending []FamilyEvent, facts *Facts, callID, arguments string) (SendResult, error) {
	if run == nil || nilPort(f.Store) {
		return SendResult{}, ErrUnavailable
	}
	var args sendArgs
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return SendResult{}, runtime.JSONArgumentError(err)
	}
	text, err := conversation.MessageText(args.Text)
	if err != nil {
		return SendResult{}, kernel.BadAuthRequest(err.Error())
	}
	targetID, targetName, err := f.sendDestination(run, pending, facts, args)
	if err != nil {
		return SendResult{}, err
	}
	ownID, ownName := f.Identity(run)
	if ownName != "" && targetName == ownName {
		return SendResult{}, kernel.BadAuthRequest("不能给自己发消息")
	}
	latest, err := f.Target(run.UserID, parent.CanvasID, targetID, targetName)
	if err != nil {
		return SendResult{}, err
	}
	resolvedID, resolvedName := f.Identity(latest)
	if targetID == "" {
		targetID = resolvedID
	}
	if targetName == "" {
		targetName = resolvedName
	}
	if targetID == ownID {
		return SendResult{}, kernel.BadAuthRequest("不能给自己发消息")
	}
	input := message.AgentConversationMessageRequest{Mode: "interject", ExpectedRunID: latest.ID, InheritRunConfiguration: true, Request: runtime.CloudAgentRequest{CanvasID: parent.CanvasID, AgentDefinitionID: latest.AgentDefinitionID, Prompt: "【会话 name：" + ownName + "】" + text, IdempotencyKey: conversation.MessageID(run.ID, callID)}, DeferUntilNextTurn: args.ContinueTurn != nil && !*args.ContinueTurn}
	receipt, err := f.ReplaySend(run.UserID, targetID, input)
	if err != nil {
		return SendResult{}, err
	}
	delivery := "queued"
	if receipt.Delivery == "started" {
		delivery = "new_turn"
	}
	return SendResult{ConversationName: targetName, Delivered: delivery, MessageID: receipt.MessageID}, nil
}
func (f Family) sendDestination(run *model.CloudAgentExecution, pending []FamilyEvent, facts *Facts, args sendArgs) (id, name string, err error) {
	name = strings.TrimSpace(args.To)
	if name != "" && args.ToParent {
		return "", "", kernel.BadAuthRequest("to 与 toParent 只能给一个")
	}
	if args.ToParent {
		id = f.ParentID(run, pending, facts)
		if id == "" {
			return "", "", kernel.BadAuthRequest("本会话不是由其他会话创建的，没有父会话可发送；请改用 to 指定目标会话 name")
		}
	}
	if id == "" && name == "" {
		return "", "", kernel.BadAuthRequest("需要 to（目标会话 name）或 toParent: true")
	}
	return
}
func (f Family) Target(userID, canvasID, id, name string) (*model.CloudAgentExecution, error) {
	if nilPort(f.Store) {
		return nil, ErrUnavailable
	}
	var latest *model.CloudAgentExecution
	var err error
	if id != "" {
		latest, err = f.Store.Latest(userID, id)
	} else {
		latest, err = f.FindByName(userID, canvasID, name)
	}
	if f.Store.Missing(err) {
		latest, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if latest == nil {
		if name != "" {
			return nil, kernel.BadAuthRequest("本画布内不存在会话 name「" + name + "」")
		}
		return nil, kernel.BadAuthRequest("本画布内不存在目标会话")
	}
	if latest.UserID != userID || latest.CanvasID != canvasID {
		return nil, kernel.Forbidden("不能跨画布或跨用户发送消息")
	}
	return latest, nil
}
func (f Family) ReplaySend(userID, conversationID string, input message.AgentConversationMessageRequest) (*message.AgentMessageReceipt, error) {
	if nilPort(f.Store) || f.Host.Send == nil || f.Host.Receipt == nil {
		return nil, ErrUnavailable
	}
	prior, err := f.Store.MessageByKey(userID, input.Request.IdempotencyKey)
	if err == nil {
		if prior == nil {
			return nil, ErrUnavailable
		}
		if prior.ConversationID != conversationID {
			return nil, &kernel.AppError{Status: 409, Code: 409, Message: "会话消息调用已用于其他目标"}
		}
		return f.Host.Receipt(userID, conversationID, prior.ID)
	}
	if !f.Store.Missing(err) {
		return nil, err
	}
	return f.Host.Send(userID, conversationID, input)
}

type ChildView struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func (f Family) Status(run *model.CloudAgentExecution, pending []FamilyEvent) ([]ChildView, error) {
	if run == nil || nilPort(f.Store) {
		return nil, ErrUnavailable
	}
	events, err := f.Events(run, pending, "conversation_created")
	if err != nil {
		return nil, err
	}
	children := Children(events)
	items := make([]ChildView, 0, len(children))
	for _, child := range children {
		id := child.ID
		if id == "" {
			id = child.RunID
		}
		latest, err := f.Store.Latest(run.UserID, id)
		if err != nil && !f.Store.Missing(err) {
			return nil, err
		}
		status := ""
		if latest != nil && err == nil {
			status = latest.Status
		}
		items = append(items, ChildView{Name: child.Name, State: conversation.ChildState(status)})
	}
	return items, nil
}
