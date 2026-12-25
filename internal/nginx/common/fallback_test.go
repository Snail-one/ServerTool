package common

import "testing"

func TestFallbackTemplateVersion(t *testing.T) {
	if got := FallbackTemplateVersion(FallbackConfig); got != "1" {
		t.Fatalf("current fallback version = %q", got)
	}
	if got := FallbackTemplateVersion("# custom\n"); got != "" {
		t.Fatalf("unmarked fallback version = %q", got)
	}
	old := "# ServerTool default fallback v0\nserver {}\n"
	if !IsOutdatedFallback(old, FallbackConfig) {
		t.Fatal("older fallback template was not detected")
	}
	if IsOutdatedFallback(FallbackConfig, FallbackConfig) {
		t.Fatal("current fallback template treated as outdated")
	}
	if IsOutdatedFallback("# custom\n", FallbackConfig) {
		t.Fatal("custom fallback treated as outdated template")
	}
}
