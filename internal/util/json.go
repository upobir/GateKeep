// Package util holds small helpers shared across GateKeep.
package util

import (
	"bytes"
	"encoding/json"
	"errors"
)

// DecodeJSON reads one JSON value and keeps its numbers as written. Plain
// json.Unmarshal uses float64, which rounds integers above 2^53.
func DecodeJSON(raw []byte) (any, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out any
	err := decoder.Decode(&out)
	return out, err
}
