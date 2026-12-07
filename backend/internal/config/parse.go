package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type ValidationError struct {
	Key    string
	Reason string
	Cause  error
}

func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return e.Key + ": " + e.Reason
	}
	return e.Key + ": invalid value"
}

func (e *ValidationError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func invalid(key, reason string) error {
	return &ValidationError{Key: key, Reason: reason}
}

func ParseBool(key, raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, invalid(key, "must be one of 1/0, true/false, yes/no, on/off")
	}
}

func ParseDuration(key, raw string) (time.Duration, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, invalid(key, "duration must not be empty")
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, &ValidationError{Key: key, Reason: "must be a valid duration such as 10m", Cause: err}
	}
	if parsed < 0 {
		return 0, invalid(key, "duration must not be negative")
	}
	return parsed, nil
}

func parseInt(key, raw string, minValue, maxValue int) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, invalid(key, "must be an integer")
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, &ValidationError{Key: key, Reason: "must be an integer", Cause: err}
	}
	if parsed < minValue || parsed > maxValue {
		return 0, invalid(key, fmt.Sprintf("must be between %d and %d", minValue, maxValue))
	}
	return parsed, nil
}
