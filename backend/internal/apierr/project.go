package apierr

import (
	"errors"
	"net/http"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/retrypolicy"
)

// Projection 是三种 surface 共用的传输投影，retryable 只由 RetryDisposition 派生。
type Projection struct {
	Status           int
	Code             int
	Surface          Surface
	Reason           string
	Message          string
	Retryable        bool
	RetryDisposition retrypolicy.Disposition
	RetryAfter       time.Duration
	Details          map[string]any
	Cause            error
}

// Project 投影领域错误；未分类错误一律 500/internal/terminal，且不泄露 Cause。
func Project(err error) Projection {
	return project(err, nil)
}

// ProjectWithDetails 只用于显式详情传递，不通过反射读取领域错误字段。
func ProjectWithDetails(err error, details map[string]any) Projection {
	return project(err, details)
}

// ProjectWithDecision 允许提交/任务链路传入已判定的重试结论。
func ProjectWithDecision(err error, decision retrypolicy.Decision) Projection {
	out := project(err, nil)
	return applyDecision(out, decision)
}

// HTTPProjection 供 handler 的通用失败分支使用，不改变既有状态/code/reason 来源。
func HTTPProjection(status, code int, reason, message string, details map[string]any, decision retrypolicy.Decision) Projection {
	if !validStatus(status) {
		status = http.StatusInternalServerError
	}
	if code == 0 {
		code = status
	}
	out := Projection{
		Status: status, Code: code, Surface: SurfaceHTTP, Reason: reason,
		Message: message, Details: cloneDetails(details),
		RetryDisposition: retrypolicy.Terminal,
	}
	return applyDecision(out, decision)
}

// CanvasProjection 供 canvas 桥接层把命令错误显式投影为 HTTP 结果。
func CanvasProjection(status, code int, reason, message string, details map[string]any, decision retrypolicy.Decision) Projection {
	if !validStatus(status) {
		status = http.StatusInternalServerError
	}
	if code == 0 {
		code = status
	}
	out := Projection{
		Status: status, Code: code, Surface: SurfaceCanvas, Reason: reason,
		Message: message, Details: cloneDetails(details),
		RetryDisposition: retrypolicy.Terminal,
	}
	return applyDecision(out, decision)
}

// AgentProjection 供 Agent HTTP/事件桥接使用；Agent 内部 reason 仍由 Agent 域拥有。
func AgentProjection(reason, message string, decision retrypolicy.Decision, details map[string]any) Projection {
	out := Projection{
		Status: http.StatusConflict, Code: http.StatusConflict, Surface: SurfaceAgent,
		Reason: reason, Message: message, Details: cloneDetails(details),
		RetryDisposition: retrypolicy.Terminal,
	}
	return applyDecision(out, decision)
}

func project(err error, details map[string]any) Projection {
	if platformErr, ok := cp.AsError(err); ok {
		out := Projection{
			Status: platformErr.HTTPStatus(), Code: platformErr.HTTPStatus(), Surface: SurfaceHTTP,
			Reason: string(platformErr.Code), Message: platformErr.Message,
			Details: cloneDetails(details),
		}
		if platformErr.TaskID != "" {
			out.Details = withDetail(out.Details, "taskId", platformErr.TaskID)
		}
		if platformErr.RequestID != "" {
			out.Details = withDetail(out.Details, "requestId", platformErr.RequestID)
		}
		if platformErr.Retryable {
			return applyDecision(out, retrypolicy.Decision{
				Disposition: retrypolicy.Retryable, Retryable: true, Source: "creationplatform",
			})
		}
		return applyDecision(out, retrypolicy.Decision{Disposition: retrypolicy.Terminal, Source: "creationplatform"})
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		status := appErr.Status
		if !validStatus(status) {
			status = http.StatusInternalServerError
		}
		code := appErr.Code
		if code == 0 {
			code = status
		}
		reason := string(appErr.Reason)
		if reason == "" {
			reason = string(kernel.ReasonForStatus(status))
		}
		merged := cloneDetails(appErr.Details)
		for key, value := range details {
			merged = withDetail(merged, key, value)
		}
		out := Projection{
			Status: status, Code: code, Surface: SurfaceHTTP, Reason: reason,
			Message: appErr.Message, Details: merged, Cause: appErr.Cause,
		}
		disposition := retrypolicy.Terminal
		if appErr.Retryable {
			disposition = retrypolicy.Retryable
		}
		return applyDecision(out, retrypolicy.Decision{Disposition: disposition, Retryable: appErr.Retryable, Source: "apperror"})
	}
	return Projection{
		Status: http.StatusInternalServerError, Code: http.StatusInternalServerError, Surface: SurfaceHTTP,
		Reason: string(kernel.ReasonInternal), Message: "",
		Details: cloneDetails(details), Cause: err, RetryDisposition: retrypolicy.Terminal,
	}
}

func applyDecision(out Projection, decision retrypolicy.Decision) Projection {
	if decision.Disposition == "" {
		decision.Disposition = retrypolicy.Terminal
	}
	out.RetryDisposition = decision.Disposition
	out.Retryable = decision.Disposition == retrypolicy.NotSubmitted || decision.Disposition == retrypolicy.Retryable
	if decision.RetryAfter > 0 {
		out.RetryAfter = decision.RetryAfter
	}
	return out
}

func validStatus(status int) bool {
	return status >= http.StatusBadRequest && status <= 599
}

func cloneDetails(details map[string]any) map[string]any {
	if len(details) == 0 {
		return nil
	}
	out := make(map[string]any, len(details))
	for key, value := range details {
		out[key] = value
	}
	return out
}

func withDetail(details map[string]any, key string, value any) map[string]any {
	if details == nil {
		details = map[string]any{}
	}
	details[key] = value
	return details
}
