package config

import "testing"

func TestDecodeRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	var value struct {
		Name string `json:"name"`
	}
	if err := Decode([]byte(`{"name":"ok","unknown":true}`), &value); err == nil {
		t.Fatal("expected unknown field to fail")
	}
	if err := Decode([]byte(`{"name":"ok"} {}`), &value); err == nil {
		t.Fatal("expected trailing JSON value to fail")
	}
}
