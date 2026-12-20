package storage

import (
	"fmt"
	"strings"
)

// ConfigMarker names a managed block. legacy is its previous name after SNAIL.
func ConfigMarker(module, legacy string) BlockMarker {
	m := ConfigMarkerWithComment("#", module)
	m.legacy = legacy
	return m
}

func ConfigMarkerWithComment(comment, module string) BlockMarker {
	return CommentMarker(comment, module+" CONFIG")
}

func CommentMarker(comment, name string) BlockMarker {
	return BlockMarker{Begin: comment + " ===== BEGIN SNAIL " + name + " =====", End: comment + " ===== END SNAIL " + name + " ====="}
}

func (m BlockMarker) Pair() (string, string) { return m.Begin, m.End }

// MigrationLabels describes the two names shared by a block's BEGIN and END lines.
func (m BlockMarker) MigrationLabels() (string, string) {
	if m.legacy == "" {
		return "", ""
	}
	current := strings.TrimSuffix(strings.TrimPrefix(m.Begin, "# ===== BEGIN "), " =====")
	return "SNAIL " + m.legacy, current
}

func (m BlockMarker) Present(content string) bool {
	return m.present(content) || (m.legacy != "" && CommentMarker("#", m.legacy).present(content))
}

func (m BlockMarker) present(content string) bool {
	return strings.Contains(content, m.Begin) || strings.Contains(content, m.End)
}

// Normalize only rewrites an unambiguous, complete legacy pair in memory.
// Keep original bytes for snapshot checks and backups.
func (m BlockMarker) Normalize(content string) (string, error) {
	if m.legacy != "" {
		old := CommentMarker("#", m.legacy)
		if old.present(content) {
			if m.present(content) {
				return "", fmt.Errorf("同一配置存在新旧托管标记，未修改：%s", m.Begin)
			}
			if err := validateManagedBlock(content, old.Begin, old.End); err != nil {
				return "", err
			}
			content = strings.Replace(content, old.Begin, m.Begin, 1)
			return strings.Replace(content, old.End, m.End, 1), nil
		}
	}
	if err := validateManagedBlock(content, m.Begin, m.End); err != nil {
		return "", err
	}
	return content, nil
}

func (m BlockMarker) Remove(content string) (string, error) {
	normalized, err := m.Normalize(content)
	if err != nil {
		return "", err
	}
	at := strings.Index(normalized, m.Begin)
	if at < 0 {
		return content, nil
	}
	// Remove complete marker lines, retaining the newline before the block.
	start := strings.LastIndex(normalized[:at], "\n") + 1
	end := strings.Index(normalized, m.End) + len(m.End)
	_, after, _ := strings.Cut(normalized[end:], "\n")
	return normalized[:start] + after, nil
}
