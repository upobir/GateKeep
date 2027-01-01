package util

import (
	"encoding/json"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	const text = `{"id":1234567890123456789,"list":[9007199254740993,1.10]}`
	value, err := DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil || string(raw) != text {
		t.Fatalf("got %s, %v", raw, err)
	}
	for _, bad := range []string{``, `{`, `{} {}`} {
		if _, err := DecodeJSON([]byte(bad)); err == nil {
			t.Fatalf("expected %q to fail", bad)
		}
	}
}
