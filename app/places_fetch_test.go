package main

import "testing"

// Город, сменённый во время загрузки, тоже должен загрузиться — и ровно один раз.
func TestFirstNew(t *testing.T) {
	done := map[string]bool{"uzh": true}
	if got := firstNew([]string{"uzh", "lviv"}, done); got != "lviv" {
		t.Fatalf("новый город пропущен: %q", got)
	}
	done["lviv"] = true
	if got := firstNew([]string{"uzh", "lviv"}, done); got != "" {
		t.Fatalf("город грузится повторно: %q", got)
	}
}
