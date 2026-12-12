package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/apierr"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/redact"
	"yingce/backend/internal/retrypolicy"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
)

const internalErrorMessage = "系统处理失败，请稍后重试"

func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": service.CodeOK, "data": data, "msg": "ok"})
}

// fail 只接受调用方已经确认可公开的错误；service 返回值统一交给 failService 投影。
func fail(c *gin.Context, status int, err error) {
	message := http.StatusText(status)
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = err.Error()
	}
	projection := apierr.HTTPProjection(status, status, string(service.ReasonForStatus(status)), message, nil, statusDecision(status))
	writeProjection(c, projection)
}

// statusDecision 让已确认可公开的通用失败按冻结的重试事实分类：
// 408/425/429/5xx 视为可重试读，其余 4xx 终止。未分类错误仍由 failInternal 固定 terminal。
func statusDecision(status int) retrypolicy.Decision {
	return retrypolicy.Decide(retrypolicy.OperationRead, retrypolicy.Facts{StatusCode: status, Source: "handler_status"})
}

func failService(c *gin.Context, err error) {
	if _, isPlatform := cp.AsError(err); isPlatform {
		failPlatform(c, err)
		return
	}
	var cooldown *service.EmailCodeCooldownError
	if errors.As(err, &cooldown) {
		c.Header("Retry-After", strconv.Itoa(cooldown.Seconds))
		projection := apierr.HTTPProjection(http.StatusTooManyRequests, service.CodeRateLimited, string(service.ReasonRateLimited), cooldown.Error(), nil, retrypolicy.Decision{
			Disposition: retrypolicy.Retryable,
			Retryable:   true,
			RetryAfter:  time.Duration(cooldown.Seconds) * time.Second,
			Source:      "email_code_cooldown",
		})
		writeProjection(c, projection)
		return
	}
	var modelErr *service.ModelError
	if errors.As(err, &modelErr) && modelErr.AppError != nil && validErrorStatus(modelErr.Status) {
		writeProjection(c, apierr.ProjectWithDetails(modelErr.AppError, modelErr.Details))
		return
	}
	var appErr *service.AppError
	if errors.As(err, &appErr) && validErrorStatus(appErr.Status) {
		writeProjection(c, apierr.Project(appErr))
		return
	}
	failInternal(c, http.StatusInternalServerError, err)
}

// failInternal 保留真实 HTTP 状态，但绝不把未分类错误原文写入响应。
func failInternal(c *gin.Context, status int, err error) {
	if !validErrorStatus(status) {
		status = http.StatusInternalServerError
	}
	logHandlerError(c, status, err)
	projection := apierr.HTTPProjection(status, status, string(service.ReasonForStatus(status)), safeInternalErrorMessage(status), nil, retrypolicy.Decision{Disposition: retrypolicy.Terminal, Source: "unclassified"})
	writeProjection(c, projection)
}

func writeProjection(c *gin.Context, projection apierr.Projection) {
	message := strings.TrimSpace(projection.Message)
	if message == "" {
		message = safeInternalErrorMessage(projection.Status)
	}
	if projection.Status >= http.StatusInternalServerError {
		diagnosticErr := projection.Cause
		if diagnosticErr == nil {
			diagnosticErr = errors.New(message)
		}
		logHandlerError(c, projection.Status, diagnosticErr)
	}
	body := gin.H{
		"code":             projection.Code,
		"data":             nil,
		"msg":              message,
		"reasonSurface":    string(projection.Surface),
		"retryDisposition": string(projection.RetryDisposition),
		"retryable":        projection.Retryable,
	}
	if projection.Reason != "" {
		body["reason"] = projection.Reason
	}
	if projection.RetryAfter > 0 {
		body["retryAfterMs"] = projection.RetryAfter.Milliseconds()
	}
	if len(projection.Details) > 0 {
		body["details"] = projection.Details
	}
	c.JSON(projection.Status, body)
}

func validErrorStatus(status int) bool {
	return status >= http.StatusBadRequest && status <= 599
}

func safeInternalErrorMessage(status int) string {
	switch status {
	case http.StatusBadGateway:
		return "上游服务暂时不可用，请稍后重试"
	case http.StatusServiceUnavailable:
		return "服务暂时不可用，请稍后重试"
	case http.StatusGatewayTimeout:
		return "上游服务响应超时，请稍后重试"
	default:
		return internalErrorMessage
	}
}

// handlerErrorDiagnostic is only populated for tests; production logging stays
// limited to the error type so request payloads and DSNs never reach logs.
type handlerErrorDiagnostic struct {
	Method      string
	Route       string
	Path        string
	Error       string
	TypeChain   []string
	SQLState    string
	ContextErr  error
	DeadlineSet bool
	RunID       string
}

var testHandlerErrorHook func(handlerErrorDiagnostic)

func logHandlerError(c *gin.Context, status int, err error) {
	if err == nil {
		return
	}
	method := ""
	route := ""
	if c != nil && c.Request != nil {
		method = c.Request.Method
		route = c.FullPath()
		if route == "" {
			route = "<unmatched>"
		}
	}
	if testHandlerErrorHook != nil {
		diagnostic := handlerErrorDiagnostic{Method: method, Route: route, Error: redactHandlerError(err), RunID: c.Param("runId")}
		if c.Request != nil {
			diagnostic.Path = c.Request.URL.Path
			diagnostic.ContextErr = c.Request.Context().Err()
			_, diagnostic.DeadlineSet = c.Request.Context().Deadline()
		}
		for chainErr := err; chainErr != nil; chainErr = errors.Unwrap(chainErr) {
			diagnostic.TypeChain = append(diagnostic.TypeChain, fmt.Sprintf("%T", chainErr))
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			diagnostic.SQLState = pgErr.Code
		}
		testHandlerErrorHook(diagnostic)
	}
	// 普通访问日志会输出 Gin error；这里只记录错误类型，避免密钥或上游响应体进入日志。
	log.Printf("handler request failed: method=%s route=%s status=%d error_type=%T", method, route, status, err)
}

func redactHandlerError(err error) string {
	return redact.Text(err.Error())
}
