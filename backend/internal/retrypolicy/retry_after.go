package retrypolicy

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ParseRetryAfter 解析 HTTP Retry-After。只接受正整数秒或未来 HTTP 日期；
// 空、非法、过去时间、负值一律返回 0，由调用方决定是否继续等待。
func ParseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}
