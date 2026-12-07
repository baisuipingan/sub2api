package service

import (
	"strings"
	"testing"
)

func TestPublicMediaBarPayload(t *testing.T) {
	raw := `[
		{"id":"a","icon":"telegram","label":"TG","url":"https://web.telegram.org/a/#group","sort_order":1},
		{"id":"b","icon":"qq","label":"","url":"","sort_order":0},
		{"id":"c","icon":"nope","label":"X","url":"https://x.com/haha","sort_order":2},
		{"id":"d","icon":"rss","label":"Blog","url":"javascript:alert(1)","sort_order":3}
	]`

	enabled, items := PublicMediaBarPayload(false, raw)
	if enabled || string(items) != "[]" {
		t.Fatalf("disabled rail published payload: %v %s", enabled, items)
	}

	enabled, items = PublicMediaBarPayload(true, raw)
	if !enabled {
		t.Fatal("expected a displayable item to keep the rail on")
	}
	if !strings.Contains(string(items), `"url":"https://web.telegram.org/a/#group"`) || strings.Contains(string(items), `"qq"`) || strings.Contains(string(items), "javascript") {
		t.Fatalf("filtered payload = %s", items)
	}

	enabled, items = PublicMediaBarPayload(true, `[]`)
	if enabled || string(items) != "[]" {
		t.Fatalf("empty list should hide the rail: %v %s", enabled, items)
	}
}
