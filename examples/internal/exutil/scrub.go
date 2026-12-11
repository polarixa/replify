package exutil

import (
	"encoding/json"
	"fmt"
)

// DebugJSON returns the "debug" part of a response as compact JSON, the way a client receives it.
// It takes anything with a Respond method, such as the wrapper returned by replify.New.
func DebugJSON(w interface{ Respond() map[string]any }) (string, error) {
	b, err := json.Marshal(w.Respond()["debug"])
	if err != nil {
		return "", fmt.Errorf("marshal debug: %w", err)
	}
	return string(b), nil
}

// Envelope decodes the JSON of a response into a generic map, so an example can read one field.
func Envelope(raw string) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return m, nil
}
