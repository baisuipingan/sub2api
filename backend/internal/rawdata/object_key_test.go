package rawdata

import (
	"strings"
	"testing"
	"time"
)

func TestObjectKeyPrefixAndParse(t *testing.T) {
	created := time.Date(2026, 12, 11, 4, 5, 6, 0, time.UTC)
	for _, model := range []string{"gpt-6.2-astra", "openai:gpt-x", "vendor/model@v1", strings.Repeat("m:", 90)} {
		_, key := jsonlNames(model, "2026-12-11", created, "id")
		if !strings.HasPrefix(key, ObjectPrefix("2026-12-11", model)) || !strings.HasPrefix(key, ObjectPrefix("2026-12-11", "")) {
			t.Fatalf("key %q is not under the prefixes of %q", key, model)
		}
		day, parsed := ParseObjectKey(key)
		if day != "2026-12-11" {
			t.Fatalf("day of %q = %q", key, day)
		}
		if len(model) < 100 && parsed != model {
			t.Fatalf("model of %q = %q, want %q", key, parsed, model)
		}
	}
	if day, model := ParseObjectKey("legacy-batch.zip"); day != "" || model != "" {
		t.Fatalf("legacy key parsed as %q %q", day, model)
	}
}
