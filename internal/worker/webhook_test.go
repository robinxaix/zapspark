package worker

import (
	"testing"
)

func TestExtractWebhookConfig_NestedObject(t *testing.T) {
	payload := map[string]interface{}{
		"webhook": map[string]interface{}{
			"url": "https://hooks.example.com/callback",
			"headers": map[string]interface{}{
				"X-Signature": "abc123",
			},
			"events": []interface{}{"completed", "failed"},
			"metadata": map[string]interface{}{
				"source": "zapspark",
			},
		},
	}

	url, headers, events, metadata := extractWebhookConfig(payload)

	if url != "https://hooks.example.com/callback" {
		t.Errorf("url = %q, want %q", url, "https://hooks.example.com/callback")
	}
	if v, ok := headers["X-Signature"]; !ok || v != "abc123" {
		t.Errorf("headers[%q] = %q, want %q", "X-Signature", headers["X-Signature"], "abc123")
	}
	if len(events) != 2 || events[0] != "completed" || events[1] != "failed" {
		t.Errorf("events = %v, want [completed failed]", events)
	}
	if v, ok := metadata["source"]; !ok || v != "zapspark" {
		t.Errorf("metadata[source] = %q, want %q", metadata["source"], "zapspark")
	}
}

func TestExtractWebhookConfig_FlatKeys(t *testing.T) {
	payload := map[string]interface{}{
		"webhook_url":     "https://hooks.example.com/notify",
		"webhook_headers": map[string]interface{}{"Authorization": "Bearer tok"},
		"webhook_events":  []interface{}{"completed"},
	}

	url, headers, events, _ := extractWebhookConfig(payload)

	if url != "https://hooks.example.com/notify" {
		t.Errorf("url = %q", url)
	}
	if v, ok := headers["Authorization"]; !ok || v != "Bearer tok" {
		t.Errorf("headers[Authorization] = %q", v)
	}
	if len(events) != 1 || events[0] != "completed" {
		t.Errorf("events = %v", events)
	}
}

func TestExtractWebhookConfig_PrefersNestedOverFlat(t *testing.T) {
	payload := map[string]interface{}{
		"webhook": map[string]interface{}{
			"url":    "https://nested.example.com",
			"events": []interface{}{"completed"},
		},
		"webhook_url":    "https://flat.example.com",
		"webhook_events": []interface{}{"failed"},
	}

	url, _, events, _ := extractWebhookConfig(payload)

	if url != "https://nested.example.com" {
		t.Errorf("expected nested URL to win, got %q", url)
	}
	if len(events) != 1 || events[0] != "completed" {
		t.Errorf("expected nested events to win, got %v", events)
	}
}

func TestExtractWebhookConfig_EmptyPayload(t *testing.T) {
	url, headers, events, metadata := extractWebhookConfig(nil)
	if url != "" {
		t.Errorf("url = %q, want empty", url)
	}
	if headers != nil {
		t.Errorf("headers = %v, want nil", headers)
	}
	if events != nil {
		t.Errorf("events = %v, want nil", events)
	}
	if metadata != nil {
		t.Errorf("metadata = %v, want nil", metadata)
	}
}

func TestExtractWebhookConfig_NoWebhook(t *testing.T) {
	payload := map[string]interface{}{
		"url":     "https://example.com",
		"timeout": 30,
	}

	url, headers, events, metadata := extractWebhookConfig(payload)
	if url != "" {
		t.Errorf("url = %q, want empty", url)
	}
	if headers != nil {
		t.Errorf("headers = %v, want nil", headers)
	}
	if events != nil {
		t.Errorf("events = %v, want nil", events)
	}
	if metadata != nil {
		t.Errorf("metadata = %v, want nil", metadata)
	}
}

func TestStringMap(t *testing.T) {
	m := stringMap(map[string]interface{}{"a": "1", "b": "2"})
	if len(m) != 2 || m["a"] != "1" || m["b"] != "2" {
		t.Errorf("stringMap = %v", m)
	}

	// typed map
	m2 := stringMap(map[string]string{"x": "y"})
	if len(m2) != 1 || m2["x"] != "y" {
		t.Errorf("stringMap = %v", m2)
	}

	// nil
	if stringMap(nil) != nil {
		t.Error("stringMap(nil) should return nil")
	}
}

func TestStringSlice(t *testing.T) {
	s := stringSlice([]interface{}{"a", "b", "c"})
	if len(s) != 3 || s[0] != "a" || s[1] != "b" || s[2] != "c" {
		t.Errorf("stringSlice = %v", s)
	}

	// typed slice
	s2 := stringSlice([]string{"x", "y"})
	if len(s2) != 2 || s2[0] != "x" || s2[1] != "y" {
		t.Errorf("stringSlice = %v", s2)
	}

	// nil
	if stringSlice(nil) != nil {
		t.Error("stringSlice(nil) should return nil")
	}
}