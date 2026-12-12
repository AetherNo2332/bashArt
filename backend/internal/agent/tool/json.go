package tool

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

var ErrJSONSingleObject = errors.New("参数必须是单个 JSON 对象")

// DecodeJSONObject rejects non-objects, unknown fields and trailing JSON at the
// model tool argument boundary. Callers retain their concrete argument types.
func DecodeJSONObject[T any](raw string, target *T) error {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || data[0] != '{' {
		return ErrJSONSingleObject
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return ErrJSONSingleObject
		}
		return err
	}
	return nil
}
