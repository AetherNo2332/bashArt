package api

import (
	"errors"
	"fmt"
)

// Reason 是机器可读的失败分类。消费方按 reason 分支，不解析错误字符串。
type Reason string

const (
	// ReasonInvalidCommand 命令形状或字段校验不通过（未声明的字段、面不可写、枚举 / 类型不合规、
	// 同一命令内重复写同字段等）。整条命令不落库，不裁剪、不忽略。
	ReasonInvalidCommand Reason = "invalid_command"
	// ReasonOperationIDReused 同 op_id 但命令体不同。不静默当成功。
	ReasonOperationIDReused Reason = "operation_id_reused"
	// ReasonRevisionMismatch 结构操作（creates / deletes）的基线失效。
	// 字段写入永不因基线不符返回它（字段级并发按 LWW 覆盖）。
	ReasonRevisionMismatch Reason = "revision_mismatch"
	// ReasonConflict 结构性不变量冲突（scopeId 归属移动、运行态指针 CAS）。
	ReasonConflict Reason = "conflict"
	// ReasonEntityDeleted 目标不存在或已软删（读面越权也统一用它，避免存在性侧信道）。
	ReasonEntityDeleted Reason = "entity_deleted"
	// ReasonUnauthorized 写面越权。
	ReasonUnauthorized Reason = "unauthorized"
	// ReasonNotSupported 请求了本阶段未支持的形状（例如未接线的槽位、未声明的节点类型）。
	ReasonNotSupported Reason = "not_supported"
)

// Error 是 canvas 唯一的跨层失败形状：分类 reason + 可选冲突明细 + 底层原因。
type Error struct {
	Reason    Reason
	Conflicts []Conflict
	msg       string
	cause     error
}

// NewError 构造一条分类错误。
func NewError(r Reason, format string, args ...any) *Error {
	return &Error{Reason: r, msg: fmt.Sprintf(format, args...)}
}

// Wrap 把底层原因挂到分类错误上，保留 errors.Is / errors.As 链。
func (e *Error) Wrap(cause error) *Error {
	c := *e
	c.cause = cause
	return &c
}

// WithConflicts 附带结构性冲突明细。
func (e *Error) WithConflicts(cs []Conflict) *Error {
	c := *e
	c.Conflicts = cs
	return &c
}

func (e *Error) Error() string {
	if e.cause == nil {
		return fmt.Sprintf("canvas/%s: %s", e.Reason, e.msg)
	}
	return fmt.Sprintf("canvas/%s: %s: %v", e.Reason, e.msg, e.cause)
}

// Unwrap 暴露底层原因。
func (e *Error) Unwrap() error { return e.cause }

// Is 让 errors.Is(err, api.ErrInvalidCommand) 这类判定按 reason 成立。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Reason == e.Reason
}

// 哨兵错误：只用于 errors.Is 判定，不带消息与原因。
var (
	ErrInvalidCommand    = &Error{Reason: ReasonInvalidCommand}
	ErrOperationIDReused = &Error{Reason: ReasonOperationIDReused}
	ErrRevisionMismatch  = &Error{Reason: ReasonRevisionMismatch}
	ErrConflict          = &Error{Reason: ReasonConflict}
	ErrEntityDeleted     = &Error{Reason: ReasonEntityDeleted}
	ErrUnauthorized      = &Error{Reason: ReasonUnauthorized}
	ErrNotSupported      = &Error{Reason: ReasonNotSupported}
)

// ReasonOf 取出错误链上的分类 reason；非 canvas 分类错误返回空串。
func ReasonOf(err error) Reason {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return ""
}

// ConflictsOf 取出错误上附带的冲突明细。
func ConflictsOf(err error) []Conflict {
	var e *Error
	if errors.As(err, &e) {
		return e.Conflicts
	}
	return nil
}
