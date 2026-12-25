package common

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"strings"
)

// FallbackConfig is shared by system and container Nginx installations.
// The first line carries a digest of the template body, generated from the
// embedded template so template changes never require a manual marker bump.
var FallbackConfig = MarkFallbackTemplate(fallbackTemplateBody)

//go:embed default.conf
var fallbackTemplateBody string

const (
	fallbackMarkerPrefix = "# ServerTool default fallback sha256:"
	fallbackDigestLength = 16
)

func fallbackDigest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])[:fallbackDigestLength]
}

// MarkFallbackTemplate prefixes a template body with its content digest.
func MarkFallbackTemplate(body string) string {
	return fallbackMarkerPrefix + fallbackDigest(body) + "\n" + body
}

// FallbackTemplateDigest returns the digest recorded in a marked template.
func FallbackTemplateDigest(content string) string {
	first, _, ok := strings.Cut(content, "\n")
	if !ok {
		return ""
	}
	first = strings.TrimSpace(first)
	if !strings.HasPrefix(first, fallbackMarkerPrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(first, fallbackMarkerPrefix))
}

// FallbackTemplateBody strips the generated marker line, returning unmarked
// content unchanged.
func FallbackTemplateBody(content string) string {
	if FallbackTemplateDigest(content) == "" {
		return content
	}
	_, body, _ := strings.Cut(content, "\n")
	return body
}

// IsOutdatedFallback reports whether content is an unmodified, marked older
// fallback template. A marked file whose body no longer matches its recorded
// digest is treated as a user-edited custom file instead.
func IsOutdatedFallback(content, current string) bool {
	if content == current {
		return false
	}
	recorded := FallbackTemplateDigest(content)
	if recorded == "" {
		return false
	}
	if recorded != fallbackDigest(FallbackTemplateBody(content)) {
		return false
	}
	return recorded != fallbackDigest(FallbackTemplateBody(current))
}
