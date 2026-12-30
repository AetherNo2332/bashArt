package api

import (
	"errors"
	"fmt"

	"bashart/backend/foundation/errclass"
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
	// ReasonCapabilityUnavailable 切模型或写设定时目标模型的 A 类能力不可解析
	// （目录不可用 / 模型未登记 / 规格损坏）。整条命令失败，不保留未判定的草稿值（08 D2）。
	ReasonCapabilityUnavailable Reason = "capability_unavailable"
	// ReasonUnsupportedValue 显式写入或切模型后保留的 A 类设定值不在当前模型能力支持集内。
	// 整条命令失败，不静默回退或覆盖（unique source = logicalmodel 发布能力）。
	ReasonUnsupportedValue Reason = "unsupported_value"
)

// 机器可读子码：进一步区分同一 reason 下的具体失败面（出网为 "subcode" 字段）。
// 只声明有明确消费方的子码，不预造。
const (
	// SubcodeMentionUnresolved 提示词里的 @ 别名引用无法解析到本节点槽位（invalid_command）。
	SubcodeMentionUnresolved = "mention_unresolved"
	// SubcodeInvalidReference 槽位 / 引用本身不合形（未知槽位 Kind、literal 不可解析等，invalid_command）。
	SubcodeInvalidReference = "invalid_reference"
	// SubcodeStaleBinding 引用源已删 / 源节点没有可解析的当前产出 / 资产源未接通（conflict）。
	SubcodeStaleBinding = "stale_binding"
	// SubcodeNotSubmittable 目标节点不承载生成提交（非 image / video / audio，invalid_command）。
	SubcodeNotSubmittable = "not_submittable"
	// SubcodeCursorInvalid 订阅游标不可解析或超前 head（invalid_command）。
	SubcodeCursorInvalid = "cursor_invalid"
	// SubcodeModelMissing 提交装配时目标节点没有选出模型（invalid_command）。
	SubcodeModelMissing = "model_missing"
)

// Error 是 canvas 唯一的跨层失败形状：分类 reason + 可选子码 + 可选冲突明细 + 底层原因。
// seam: canvas/error / 域内分类错误形状（经 Unwrap 投影 errclass），不出 wire
type Error struct {
	Reason    Reason
	Subcode   string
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

// WithSubcode 附带机器可读子码。
func (e *Error) WithSubcode(code string) *Error {
	c := *e
	c.Subcode = code
	return &c
}

func (e *Error) Error() string {
	if e.cause == nil {
		return fmt.Sprintf("canvas/%s: %s", e.Reason, e.msg)
	}
	return fmt.Sprintf("canvas/%s: %s: %v", e.Reason, e.msg, e.cause)
}

// Unwrap 把 canvas 分类错误投影成 errclass 形状，并把底层原因挂在其后：
// errors.As(err, *errclass.ClassifiedError) 因此能取到统一的 class/code，
// errors.Is(err, cause) 仍沿 ClassifiedError.Unwrap 命中底层原因。
func (e *Error) Unwrap() error {
	return errclass.Wrap(reasonClass(e.Reason), "canvas."+string(e.Reason), e.msg, e.cause)
}

// Is 让 errors.Is(err, api.ErrInvalidCommand) 这类判定按 reason 成立。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Reason == e.Reason
}

// reasonClass 把 canvas 的 reason 映射到 errclass 的统一分类。这样 surface
// 用 ClassOf 读取分类来源，而不再维护第二套 reason→status 开关。
func reasonClass(r Reason) errclass.Class {
	switch r {
	case ReasonInvalidCommand, ReasonCapabilityUnavailable, ReasonUnsupportedValue:
		return errclass.ClassInvalid // 400：参照 invalid_command 的客户端错误分类
	case ReasonOperationIDReused, ReasonRevisionMismatch, ReasonConflict:
		return errclass.ClassConflict
	case ReasonEntityDeleted:
		return errclass.ClassNotFound
	case ReasonUnauthorized:
		return errclass.ClassDenied
	case ReasonNotSupported:
		return errclass.ClassInternal // canvas 用 501，属于 transport 例外
	default:
		return errclass.ClassInternal
	}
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

// SubcodeOf 取出错误链上的子码；没有则返回空串。
func SubcodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Subcode
	}
	return ""
}
