package common

import (
	"strings"
	"testing"
)

func TestFallbackTemplateDigest(t *testing.T) {
	if got := FallbackTemplateDigest(FallbackConfig); got == "" {
		t.Fatal("current fallback has no digest marker")
	}
	if got := FallbackTemplateDigest("# custom\n"); got != "" {
		t.Fatalf("unmarked fallback digest = %q", got)
	}
	body := FallbackTemplateBody(FallbackConfig)
	if body == "" || strings.HasPrefix(body, fallbackMarkerPrefix) {
		t.Fatal("fallback body still contains marker")
	}
	if FallbackTemplateBody("# custom\n") != "# custom\n" {
		t.Fatal("unmarked fallback body changed")
	}
	old := MarkFallbackTemplate(strings.Replace(body, "return 444;", "return 403;", 1))
	if !IsOutdatedFallback(old, FallbackConfig) {
		t.Fatal("older fallback template was not detected")
	}
	if IsOutdatedFallback(FallbackConfig, FallbackConfig) {
		t.Fatal("current fallback template treated as outdated")
	}
	if IsOutdatedFallback("# custom\n", FallbackConfig) {
		t.Fatal("custom fallback treated as outdated template")
	}
	edited := strings.Replace(FallbackConfig, "return 444;", "return 403;", 1)
	if IsOutdatedFallback(edited, FallbackConfig) {
		t.Fatal("user-edited fallback treated as outdated template")
	}
	upgraded := MarkFallbackTemplate(strings.Replace(body, "server_tokens off;", "server_tokens on;", 1))
	if !IsOutdatedFallback(FallbackConfig, upgraded) {
		t.Fatal("forgotten manual version bump prevented outdated detection")
	}
}
