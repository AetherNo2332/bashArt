package auth

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"

	"yingce/backend/internal/kernel"
)

// 全站认证邮件配额：小时与 24 小时双窗口，所有认证邮件共用。
const (
	authEmailPerHour = 100
	authEmailPerDay  = 1000
)

// EmailRateLimitError 表示触发了认证邮件配额。
//
// 它显式带上重试秒数，由 handler 转成 429 + Retry-After；message 里不出现收件人，
// 也不区分账号是否存在——否则配额本身就成了账号枚举的信道。
type EmailRateLimitError struct {
	appError *kernel.AppError
	seconds  int
}

func (e *EmailRateLimitError) Error() string { return e.appError.Message }
func (e *EmailRateLimitError) Unwrap() error { return e.appError }

// RetryAfterSeconds 是 Handler 用来写 Retry-After 头的秒数，最少 1。
func (e *EmailRateLimitError) RetryAfterSeconds() int { return e.seconds }

type emailRateLimit struct {
	key    string
	limit  int
	window time.Duration
}

// reserveEmailDelivery 在真正投递前扣减配额。
//
// 先扣后发：投递失败也保留这次扣减，避免上游故障时被无限重试放大。
func (s *Service) reserveEmailDelivery() error {
	return s.reserveEmailLimits([]emailRateLimit{
		{key: "auth-email-delivery-global-hour", limit: authEmailPerHour, window: time.Hour},
		{key: "auth-email-delivery-global-day", limit: authEmailPerDay, window: 24 * time.Hour},
	})
}

// reservePasswordResetRequest 额外限制同一账号的重置邮件频率。
//
// 收件人先做散列再进 key：配额存储里不出现明文邮箱。未知地址与已知地址消耗同样的预算，
// 所以「有没有这个账号」不会从配额响应里漏出去。
func (s *Service) reservePasswordResetRequest(email string) error {
	subject := fmt.Sprintf("%x", sha256.Sum256([]byte(email)))
	return s.reserveEmailLimits([]emailRateLimit{
		{key: "password-reset-code-account-minute:" + subject, limit: 1, window: time.Minute},
		{key: "password-reset-code-global-hour", limit: authEmailPerHour, window: time.Hour},
		{key: "password-reset-code-global-day", limit: authEmailPerDay, window: 24 * time.Hour},
	})
}

func (s *Service) reserveEmailLimits(limits []emailRateLimit) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, limit := range limits {
		allowed, err := s.host.AllowRequest(ctx, limit.key, limit.limit, limit.window)
		if err != nil {
			return kernel.NewAppError(503, "请求协调服务暂时不可用，请稍后重试")
		}
		if allowed {
			continue
		}
		seconds := retryAfterSeconds(s.host.RequestRetryAfter(ctx, limit.key, limit.window))
		// 只记录全站配额键，绝不记录收件人或其散列。
		if limit.limit > 1 {
			slog.Warn("auth email budget exhausted", "budget", limit.key, "retry_after_seconds", seconds)
		}
		return &EmailRateLimitError{
			appError: kernel.RateLimited(fmt.Sprintf("请求次数已达上限，请在 %d 秒后重试", seconds)),
			seconds:  seconds,
		}
	}
	return nil
}

func retryAfterSeconds(remaining time.Duration) int {
	if remaining <= 0 {
		return 1
	}
	seconds := int((remaining + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	return seconds
}
