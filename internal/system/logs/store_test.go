package logs

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDecode(t *testing.T) {
	row, err := decode([]byte(`{"time":"2026-11-28T09:15:00.123+05:30","level":"WARN","msg":"nats disconnected",` +
		`"service":"marketd","version":"v1.2.3","component":"nats-client","err":"EOF"}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := time.Date(2026, 11, 28, 3, 45, 0, 123e6, time.UTC)
	if !row.LoggedAt.Equal(want) || row.Service != "marketd" || row.Level != "WARN" || row.Msg != "nats disconnected" {
		t.Errorf("row = %+v, want time %v, marketd, WARN, nats disconnected", row, want)
	}
	var attrs map[string]any
	if err := json.Unmarshal(row.Attrs, &attrs); err != nil {
		t.Fatalf("attrs %s: %v", row.Attrs, err)
	}
	if len(attrs) != 3 || attrs["version"] != "v1.2.3" || attrs["component"] != "nats-client" || attrs["err"] != "EOF" {
		t.Errorf("attrs = %s, want only version, component and err", row.Attrs)
	}
}

func TestDecodeRejects(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":     `time=... level=INFO`,
		"not object":   `["x"]`,
		"no service":   `{"time":"2026-11-28T09:15:00+05:30","level":"INFO","msg":"x"}`,
		"no time":      `{"level":"INFO","msg":"x","service":"trader"}`,
		"bad time":     `{"time":"today","level":"INFO","msg":"x","service":"trader"}`,
		"msg a number": `{"time":"2026-11-28T09:15:00+05:30","level":"INFO","msg":1,"service":"trader"}`,
	} {
		if _, err := decode([]byte(data)); err == nil {
			t.Errorf("%s: decode(%s) succeeded, want an error", name, data)
		}
	}
}
