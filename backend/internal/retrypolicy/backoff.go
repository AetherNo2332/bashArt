package retrypolicy

import (
	"math"
	"time"
)

// CappedExponentialDelay 返回 base * 2^attempt 的指数退避，先按 cap 截断，
// 再按 jitter 比例抖动。attempt 是“此前已尝试次数”，0 表示第一次重试。
func CappedExponentialDelay(attempt int, base, cap time.Duration, jitter float64, randFloat func() float64) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	if base < 0 {
		base = 0
	}
	if cap <= 0 {
		cap = base
	}
	if cap < 0 {
		cap = 0
	}
	delay := cappedDelay(attempt, base, cap)
	if jitter <= 0 || randFloat == nil {
		return delay
	}
	if jitter > 1 {
		jitter = 1
	}
	factor := 1 - jitter + 2*jitter*clampUnit(randFloat())
	delay = time.Duration(float64(delay) * factor)
	return clampDelay(delay, cap)
}

// EffectiveDelay 返回退避与服务端要求中更长的等待；不得缩短 Retry-After。
func EffectiveDelay(backoff, retryAfter time.Duration) time.Duration {
	if backoff < 0 {
		backoff = 0
	}
	if retryAfter < 0 {
		retryAfter = 0
	}
	if retryAfter > backoff {
		return retryAfter
	}
	return backoff
}

func cappedDelay(attempt int, base, cap time.Duration) time.Duration {
	if base == 0 {
		return 0
	}
	if attempt >= 63 {
		return clampDelay(cap, cap)
	}
	delay := time.Duration(float64(base) * math.Pow(2, float64(attempt)))
	if delay <= 0 {
		return clampDelay(cap, cap)
	}
	return clampDelay(delay, cap)
}

func clampDelay(delay, cap time.Duration) time.Duration {
	if delay < 0 {
		return 0
	}
	if cap > 0 && delay > cap {
		return cap
	}
	return delay
}

func clampUnit(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
