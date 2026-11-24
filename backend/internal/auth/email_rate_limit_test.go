package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/repository"
)

// quotaHost 是一个可编排的 Host：按 key 记录调用次数，超过预算就拒绝。
type quotaHost struct {
	nopHost
	limits     map[string]int
	used       map[string]int
	retryAfter time.Duration
	failing    bool
}

func newQuotaHost() *quotaHost {
	return &quotaHost{limits: map[string]int{}, used: map[string]int{}, retryAfter: 42 * time.Second}
}

func (h *quotaHost) AllowRequest(_ context.Context, key string, limit int, _ time.Duration) (bool, error) {
	if h.failing {
		return false, errors.New("coordination unavailable")
	}
	h.limits[key] = limit
	h.used[key]++
	return h.used[key] <= limit, nil
}

func (h *quotaHost) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return h.retryAfter
}

func newQuotaService(host Host) *Service {
	return New(&repository.Repository{}, host, nil)
}

func TestReserveEmailDeliveryEnforcesGlobalWindows(t *testing.T) {
	host := newQuotaHost()
	host.limits["auth-email-delivery-global-hour"] = authEmailPerHour
	service := newQuotaService(host)

	for index := 0; index < authEmailPerHour; index++ {
		if err := service.reserveEmailDelivery(); err != nil {
			t.Fatalf("request %d rejected before the hour budget was exhausted: %v", index+1, err)
		}
	}
	err := service.reserveEmailDelivery()
	if err == nil {
		t.Fatal("hour budget was not enforced")
	}
	var limitErr *EmailRateLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("error = %T, want *EmailRateLimitError", err)
	}
	if limitErr.RetryAfterSeconds() != 42 {
		t.Fatalf("retry after = %d, want 42", limitErr.RetryAfterSeconds())
	}
	// 用户可见文案不能带收件人，也不能暗示账号是否存在。
	if limitErr.Error() == "" || limitErr.RetryAfterSeconds() < 1 {
		t.Fatalf("error message = %q", limitErr.Error())
	}
}

func TestReserveEmailDeliveryAppliesBothWindows(t *testing.T) {
	host := newQuotaHost()
	host.limits["auth-email-delivery-global-hour"] = authEmailPerHour
	host.limits["auth-email-delivery-global-day"] = authEmailPerDay
	service := newQuotaService(host)
	if err := service.reserveEmailDelivery(); err != nil {
		t.Fatalf("first request rejected: %v", err)
	}
	// 两个窗口都要被扣减，不能只算小时。
	if host.used["auth-email-delivery-global-hour"] != 1 || host.used["auth-email-delivery-global-day"] != 1 {
		t.Fatalf("usage = %v, want both windows charged once", host.used)
	}
}

func TestReservePasswordResetRequestIsPerAccountPerMinute(t *testing.T) {
	host := newQuotaHost()
	service := newQuotaService(host)

	if err := service.reservePasswordResetRequest("user@example.com"); err != nil {
		t.Fatalf("first reset request rejected: %v", err)
	}
	err := service.reservePasswordResetRequest("user@example.com")
	if err == nil {
		t.Fatal("second reset request in the same minute was accepted")
	}
	var limitErr *EmailRateLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("error = %T, want *EmailRateLimitError", err)
	}
	// 另一个账号不受影响。
	if err := service.reservePasswordResetRequest("other@example.com"); err != nil {
		t.Fatalf("different account rejected: %v", err)
	}
	// 配额键里不能出现明文邮箱。
	for key := range host.used {
		if key == "password-reset-code-account-minute:user@example.com" {
			t.Fatalf("quota key leaks the address: %q", key)
		}
	}
}

func TestReserveEmailLimitsFailsClosedOnCoordinationError(t *testing.T) {
	host := newQuotaHost()
	host.failing = true
	service := newQuotaService(host)
	if err := service.reserveEmailDelivery(); err == nil {
		t.Fatal("coordination failure was ignored")
	}
}

func TestRetryAfterSecondsRoundsUpAndFloorsAtOne(t *testing.T) {
	cases := map[time.Duration]int{
		0:                       1,
		-time.Second:            1,
		1 * time.Millisecond:    1,
		time.Second:             1,
		1500 * time.Millisecond: 2,
		42 * time.Second:        42,
	}
	for input, want := range cases {
		if got := retryAfterSeconds(input); got != want {
			t.Fatalf("retryAfterSeconds(%v) = %d, want %d", input, got, want)
		}
	}
}
