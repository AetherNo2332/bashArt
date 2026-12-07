package retrypolicy

import "time"

// Disposition 是一次失败对调用方的重试结论。
type Disposition string

const (
	NotSubmitted       Disposition = "not_submitted"
	Retryable          Disposition = "retryable"
	RetryableUncertain Disposition = "retryable_uncertain"
	Terminal           Disposition = "terminal"
)

// Operation 描述失败发生在什么类型的请求上，决定“已写出请求”是否能安全重放。
type Operation string

const (
	OperationRead            Operation = "read"
	OperationIdempotentWrite Operation = "idempotent_write"
	OperationSubmit          Operation = "submit"
)

// Facts 只承载域内已经确认的传输事实，不包含 provider 状态机或业务规则。
type Facts struct {
	StatusCode              int
	RequestWritten          bool
	ResponseReceived        bool
	TransportFailure        bool
	Timeout                 bool
	UpstreamRejected        bool
	UpstreamMayHaveAccepted bool
	IdempotencyKey          bool
	RetryAfter              time.Duration
	Source                  string
}

// Decision 是可被 HTTP/canvas/Agent 投影共用的重试结果。
type Decision struct {
	Disposition Disposition
	Retryable   bool
	RetryAfter  time.Duration
	Source      string
}

// Decide 把传输事实收敛成四种结论。未知错误一律 terminal，不能默认重试。
func Decide(operation Operation, facts Facts) Decision {
	retryAfter := facts.RetryAfter
	if retryAfter < 0 {
		retryAfter = 0
	}
	decision := Decision{Disposition: Terminal, RetryAfter: retryAfter, Source: facts.Source}
	if facts.UpstreamMayHaveAccepted {
		decision.Disposition = RetryableUncertain
		return decision
	}
	if operation == OperationSubmit {
		if facts.RequestWritten && !facts.ResponseReceived {
			decision.Disposition = RetryableUncertain
			return decision
		}
		if !facts.RequestWritten && (facts.TransportFailure || facts.Timeout) {
			decision.Disposition = NotSubmitted
			decision.Retryable = true
			return decision
		}
	}
	if facts.UpstreamRejected {
		return decision
	}
	if retryableFacts(operation, facts) {
		decision.Disposition = Retryable
		decision.Retryable = true
	}
	return decision
}

func retryableFacts(operation Operation, facts Facts) bool {
	if facts.Timeout || facts.TransportFailure {
		if operation == OperationSubmit && facts.RequestWritten {
			return false
		}
		return true
	}
	switch facts.StatusCode {
	case 408, 425, 429:
		return operation != OperationSubmit || facts.IdempotencyKey
	}
	if facts.StatusCode >= 500 && facts.StatusCode <= 599 {
		return operation != OperationSubmit || facts.IdempotencyKey
	}
	return false
}
