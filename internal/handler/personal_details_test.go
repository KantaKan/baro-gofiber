package handler

import "testing"

func TestPersonalDetailsUpdateOnlyTouchesSentFields(t *testing.T) {
	update, msg := personalDetailsUpdate([]byte(`{"selected_palette":"Ocean"}`))
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	if len(update) != 1 || update["selected_palette"] != "Ocean" {
		t.Fatalf("palette-only request must only set selected_palette, got %v", update)
	}

	update, _ = personalDetailsUpdate([]byte(`{"pinned_badge_ids":["665f1b2c3d4e5f6a7b8c9d0e","bad"]}`))
	if _, ok := update["bio"]; ok || len(update) != 1 {
		t.Fatalf("pin-only request must not touch bio, got %v", update)
	}

	update, _ = personalDetailsUpdate([]byte(`{"bio":"hi","social_links":{"github":"https://github.com/x"}}`))
	if _, ok := update["pinned_badge_ids"]; ok {
		t.Fatalf("profile save must not wipe pins, got %v", update)
	}

	if _, msg = personalDetailsUpdate([]byte(`{"selected_palette":"nope"}`)); msg == "" {
		t.Fatal("unknown palette must be rejected")
	}
	if _, msg = personalDetailsUpdate([]byte(`{"selected_palette":""}`)); msg != "" {
		t.Fatal("empty palette clears it and must be allowed")
	}
}
