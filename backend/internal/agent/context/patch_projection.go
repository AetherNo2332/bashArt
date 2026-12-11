package context

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"yingce/backend/internal/agent/checkpointpatch"
)

// ApplyChanges copies state, projects the changed top-level JSON fields, and
// returns the updated value. It is the only struct-level compatibility
// projection; field tags and zero-value deletion follow the existing
// checkpointpatch semantics. Process-local untagged fields are the caller's
// responsibility and are not touched.
func ApplyChanges[T any](state T, updated json.RawMessage, changes []checkpointpatch.Change) (T, error) {
	var zero T
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(updated, &fields); err != nil {
		return zero, err
	}
	next := state
	value := reflect.ValueOf(&next).Elem()
	if value.Kind() != reflect.Struct {
		return zero, errors.New("Agent checkpoint patch target must be a struct")
	}
	touched := make(map[string]bool)
	for _, change := range changes {
		touched[change.Path[0]] = true
	}
	for index := 0; index < value.NumField(); index++ {
		field := value.Type().Field(index)
		key := strings.Split(field.Tag.Get("json"), ",")[0]
		if key == "" || key == "-" || !touched[key] || !value.Field(index).CanSet() {
			continue
		}
		delete(touched, key)
		item := fields[key]
		if item == nil {
			value.Field(index).SetZero()
			continue
		}
		decoded := reflect.New(field.Type)
		if err := json.Unmarshal(item, decoded.Interface()); err != nil {
			return zero, err
		}
		value.Field(index).Set(decoded.Elem())
	}
	if len(touched) != 0 {
		return zero, errors.New("Agent checkpoint patch contains an unsupported field")
	}
	return next, nil
}
