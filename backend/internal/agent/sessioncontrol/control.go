// Package sessioncontrol owns permission changes and user interjections. The
// host serializes queue admission and commits patches/events in one row CAS.
package sessioncontrol

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/agent/interjection"
	"yingce/backend/internal/kernel"
)

var ErrUnavailable = errors.New("Agent session control port is not configured")

type PermissionChange struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	At        time.Time `json:"at"`
	RequestID string    `json:"requestId"`
}

type PermissionResult struct {
	PermissionMode string `json:"permissionMode"`
	Changed        bool   `json:"changed"`
}

type Event struct {
	Kind    string
	Payload json.RawMessage
}

type Decision struct {
	Changes    []checkpointpatch.Change
	Events     []Event
	Permission PermissionResult
	Pending    int
}

type Run struct {
	Status     string
	Checkpoint json.RawMessage
	// PermissionAllowed reflects frozen definition permission, never user input.
	PermissionAllowed     bool
	AutoPermissionAllowed bool
}

type Operation struct {
	Kind           string
	PermissionMode string
}

// CheckPolicy must precede registered-run authorization, including retries.
func CheckPolicy(run Run, operation Operation) error {
	if operation.Kind == "permission" && (!run.PermissionAllowed || (operation.PermissionMode == "auto" && !run.AutoPermissionAllowed)) {
		return kernel.Forbidden("该 Agent 配置仅允许只读运行")
	}
	return nil
}

type Mutation func(Run) (Decision, error)

type Store interface {
	// Control must authorize owner/run before CAS, reload on conflict, enforce
	// frozen registered-run authorization for permission changes, and commit
	// patch + event + canonical state atomically. Interject additionally locks
	// the latest conversation/queue and rejects pending questions/stale parents.
	Control(userID, runID string, operation Operation, mutate Mutation) (Decision, error)
}

func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

type controlView struct {
	Request struct {
		PermissionMode string `json:"permissionMode"`
	} `json:"request"`
	StartPermissionMode  string              `json:"startPermissionMode"`
	PermissionChanges    []PermissionChange  `json:"permissionChanges"`
	PendingInterjections []interjection.Item `json:"pendingInterjections"`
	InterjectionIDs      []string            `json:"interjectionIds"`
}

func read(raw json.RawMessage) (controlView, error) {
	var view controlView
	if err := json.Unmarshal(raw, &view); err != nil {
		return view, err
	}
	return view, nil
}

func change(raw json.RawMessage, path []string, value any) (checkpointpatch.Change, error) {
	var before json.RawMessage = raw
	for _, key := range path {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(before, &fields); err != nil {
			return checkpointpatch.Change{}, err
		}
		before = fields[key]
	}
	after, err := json.Marshal(value)
	return checkpointpatch.Change{Path: path, Before: before, After: after}, err
}

func conflict(reason kernel.ErrorReason, message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Reason: reason, Message: message, Retryable: reason == kernel.ReasonAgentRunStateBusy}
}

func Interject(store Store, userID, runID, messageID, text string) (int, error) {
	validated, err := interjection.ValidateText(text)
	if err != nil {
		switch {
		case errors.Is(err, interjection.ErrEmptyText):
			return 0, kernel.BadAuthRequest("插话内容不能为空")
		case errors.Is(err, interjection.ErrTextTooLong):
			return 0, kernel.BadAuthRequest("插话内容过长")
		default:
			return 0, kernel.BadAuthRequest("插话内容包含无效字符")
		}
	}
	if interjection.ValidateID(messageID) != nil {
		return 0, kernel.BadAuthRequest("插话标识无效")
	}
	if missing(store) {
		return 0, ErrUnavailable
	}
	result, err := store.Control(userID, runID, Operation{Kind: "interject"}, func(run Run) (Decision, error) {
		view, err := read(run.Checkpoint)
		if err != nil {
			return Decision{}, err
		}
		if interjection.Seen(view.PendingInterjections, view.InterjectionIDs, messageID) {
			return Decision{Pending: len(view.PendingInterjections)}, nil
		}
		if !interjection.Accepting(run.Status) {
			return Decision{}, conflict(kernel.ReasonAgentInterjectionRunFinished, "本轮已经结束，这条消息会作为下一轮发送")
		}
		pending := append(view.PendingInterjections, interjection.Item{ID: messageID, Text: validated, CreatedAt: time.Now()})
		patch, err := change(run.Checkpoint, []string{"pendingInterjections"}, pending)
		if err != nil {
			return Decision{}, err
		}
		payload, err := json.Marshal(struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
		}{messageID, validated})
		if err != nil {
			return Decision{}, err
		}
		return Decision{Pending: len(pending), Changes: []checkpointpatch.Change{patch}, Events: []Event{{Kind: "user_interjection", Payload: payload}}}, nil
	})
	return result.Pending, err
}

func ChangePermission(store Store, userID, runID, mode, requestID string) (*PermissionResult, error) {
	if mode != "request_approval" && mode != "auto" {
		return nil, kernel.BadAuthRequest("无效的 Agent 执行权限")
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" || !utf8.ValidString(requestID) || utf8.RuneCountInString(requestID) > 160 || strings.ContainsRune(requestID, 0) {
		return nil, kernel.BadAuthRequest("权限切换请求标识无效")
	}
	if missing(store) {
		return nil, ErrUnavailable
	}
	result, err := store.Control(userID, runID, Operation{Kind: "permission", PermissionMode: mode}, func(run Run) (Decision, error) {
		return permissionDecision(run, mode, requestID)
	})
	if err != nil {
		return nil, err
	}
	return &result.Permission, nil
}

func permissionDecision(run Run, mode, requestID string) (Decision, error) {
	view, err := read(run.Checkpoint)
	if err != nil {
		return Decision{}, err
	}
	if !run.PermissionAllowed || (mode == "auto" && !run.AutoPermissionAllowed) {
		return Decision{}, kernel.Forbidden("该 Agent 配置仅允许只读运行")
	}
	for _, previous := range view.PermissionChanges {
		if previous.RequestID == requestID {
			return Decision{Permission: PermissionResult{PermissionMode: view.Request.PermissionMode, Changed: true}}, nil
		}
	}
	if !interjection.Accepting(run.Status) {
		return Decision{}, conflict(kernel.ReasonAgentRunFinished, "本轮已经结束，权限将用于下一轮")
	}
	from := view.Request.PermissionMode
	if from == mode {
		return Decision{Permission: PermissionResult{PermissionMode: mode}}, nil
	}
	changes := append(view.PermissionChanges, PermissionChange{From: from, To: mode, At: time.Now().UTC(), RequestID: requestID})
	if len(changes) > 32 {
		changes = changes[len(changes)-32:]
	}
	pending := queueNotice(view.PendingInterjections, from, mode, requestID)
	start := view.StartPermissionMode
	if start == "" {
		start = from
	}
	var patches []checkpointpatch.Change
	values := []struct {
		path  []string
		value any
	}{
		{[]string{"startPermissionMode"}, start}, {[]string{"request", "permissionMode"}, mode},
		{[]string{"permissionChanges"}, changes}, {[]string{"pendingInterjections"}, pending},
	}
	for _, value := range values {
		patch, err := change(run.Checkpoint, value.path, value.value)
		if err != nil {
			return Decision{}, err
		}
		patches = append(patches, patch)
	}
	payload, err := json.Marshal(struct {
		From      string `json:"from"`
		To        string `json:"to"`
		RequestID string `json:"requestId"`
	}{from, mode, requestID})
	if err != nil {
		return Decision{}, err
	}
	return Decision{Permission: PermissionResult{PermissionMode: mode, Changed: true}, Changes: patches, Events: []Event{{Kind: "permission_changed", Payload: payload}}}, nil
}

func queueNotice(pending []interjection.Item, from, to, requestID string) []interjection.Item {
	known := from
	kept := make([]interjection.Item, 0, len(pending)+1)
	for _, item := range pending {
		if item.Source == "permission" {
			if item.PermissionFrom != "" {
				known = item.PermissionFrom
			}
			continue
		}
		kept = append(kept, item)
	}
	if known != to {
		kept = append(kept, interjection.Item{ID: "permission:" + requestID, Text: NoticeText(known, to), Source: "permission", PermissionFrom: known, CreatedAt: time.Now()})
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

func permissionLabel(mode string) string {
	if mode == "request_approval" {
		return "请求审批"
	}
	return "自动执行"
}

func NoticeText(from, to string) string {
	prefix := "[系统通知] 用户已把执行权限从「" + permissionLabel(from) + "」改为「" + permissionLabel(to) + "」"
	if to == "request_approval" {
		return prefix + "：本轮已获准的写入和生成仍需用户审批；新增工具须开启新一轮。这不是新的任务要求。"
	}
	return prefix + "：本轮已获准的写入可自动执行（生成仍受审批与积分预算限制）；新增工具须开启新一轮。这不是新的任务要求。"
}
