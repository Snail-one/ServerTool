package common

import (
	_ "embed"
	"strings"
)

// FallbackConfig is shared by system and container Nginx installations.
//
//go:embed default.conf
var FallbackConfig string

const fallbackMarkerPrefix = "# ServerTool default fallback v"

// FallbackTemplateVersion returns the marker version of a default fallback file.
func FallbackTemplateVersion(content string) string {
	first, _, _ := strings.Cut(content, "\n")
	first = strings.TrimSpace(first)
	if !strings.HasPrefix(first, fallbackMarkerPrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(first, fallbackMarkerPrefix))
}

// IsOutdatedFallback reports whether content is a marked older fallback template.
func IsOutdatedFallback(content, current string) bool {
	version, currentVersion := FallbackTemplateVersion(content), FallbackTemplateVersion(current)
	return version != "" && currentVersion != "" && version != currentVersion
}
