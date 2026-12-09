package drama

// A paid output is durable while host post-processing continues asynchronously.
type dramaPendingTail struct{ resourceID string }

func (e *dramaPendingTail) Error() string { return "尾帧抽取中：" + e.resourceID }
