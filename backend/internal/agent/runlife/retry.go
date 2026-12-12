package runlife

// RetryConflict bounds a CAS decision loop. A nil result ends the loop; only a
// conflict retries, and exhaustion returns the caller's conflict error.
func RetryConflict(attempts int, run func() error, conflict func(error) bool, exhausted error) error {
	if attempts <= 0 || run == nil || conflict == nil || exhausted == nil {
		return ErrUnavailable
	}
	for attempt := 0; attempt < attempts; attempt++ {
		err := run()
		if !conflict(err) {
			return err
		}
	}
	return exhausted
}
