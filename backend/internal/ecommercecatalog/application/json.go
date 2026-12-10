package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// decodeCatalogJSON keeps arbitrary strategy integers exact and accepts one
// complete JSON value. Decode errors retain their original error identity.
func decodeCatalogJSON(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("电商 JSON 包含多个值")
	}
	return nil
}
