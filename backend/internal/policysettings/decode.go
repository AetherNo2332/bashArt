package policysettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Decode merges raw into a fresh default value with strict decoding:
// unknown fields, empty payloads, `null`, type errors and trailing data all
// fail closed. A nil raw means "not configured" and returns the default.
func (d Definition[T]) Decode(ctx context.Context, raw []byte) (T, error) {
	value := d.Default()
	if raw == nil {
		if err := d.applyHooks(ctx, &value); err != nil {
			return value, err
		}
		return value, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return value, &ErrInvalidSetting{Key: d.Key, Cause: errors.New("value must not be empty or null")}
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, &ErrInvalidSetting{Key: d.Key, Field: decodeField(err), Cause: err}
	}
	if err := ensureEOF(decoder); err != nil {
		return value, &ErrInvalidSetting{Key: d.Key, Cause: err}
	}
	if err := d.applyHooks(ctx, &value); err != nil {
		return value, err
	}
	return value, nil
}

func (d Definition[T]) applyHooks(ctx context.Context, value *T) error {
	if d.Normalize != nil {
		d.Normalize(value)
	}
	if d.Validate == nil {
		return nil
	}
	if err := d.Validate(ctx, *value); err != nil {
		var invalid *ErrInvalidSetting
		if errors.As(err, &invalid) {
			return err
		}
		return &ErrInvalidSetting{Key: d.Key, Cause: err}
	}
	return nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("value must contain a single JSON object")
		}
		return err
	}
	return nil
}

func decodeField(err error) string {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return typeErr.Field
	}
	message := err.Error()
	const prefix = "json: unknown field "
	if strings.HasPrefix(message, prefix) {
		return strings.Trim(strings.TrimPrefix(message, prefix), `"`)
	}
	return ""
}
