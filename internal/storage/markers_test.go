package storage

import "testing"

func TestConfigMarkerMigration(t *testing.T) {
	m := ConfigMarker("BASH", "BASH ALIASES")
	old := CommentMarker("#", "BASH ALIASES")
	if m.Begin != "# ===== BEGIN SNAIL BASH CONFIG =====" || m.End != "# ===== END SNAIL BASH CONFIG =====" {
		t.Fatal(m)
	}
	legacy := "before\n  " + old.Begin + "\nbody\n  " + old.End + "\nafter\n"
	current := "before\n  " + m.Begin + "\nbody\n  " + m.End + "\nafter\n"
	for _, text := range []string{legacy, current} {
		if got, err := m.Normalize(text); err != nil || got != current {
			t.Fatalf("normalize: %q %v", got, err)
		}
		if got, err := m.Remove(text); err != nil || got != "before\nafter\n" {
			t.Fatalf("remove: %q %v", got, err)
		}
	}
	for _, text := range []string{legacy + current, legacy + legacy, current + current, old.Begin, old.End, old.Begin + "\n" + m.End, old.End + "\n" + old.Begin, "echo " + old.Begin + "\n" + old.End} {
		if _, err := m.Remove(text); err == nil {
			t.Errorf("accepted damaged markers %q", text)
		}
	}
}
