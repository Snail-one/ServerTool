package timezone

import (
	"sort"
	"strings"
)

func Match(zones []string, query string) []string {
	tokens := timezoneQueryTokens(query)
	if len(tokens) == 0 {
		return nil
	}
	type hit struct {
		zone  string
		score int
		exact bool
	}
	hits := make([]hit, 0, len(zones))
	for _, zone := range zones {
		score, ok := scoreTimezone(zone, tokens)
		if ok {
			hits = append(hits, hit{zone: zone, score: score, exact: strings.EqualFold(zone, strings.TrimSpace(query))})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].exact != hits[j].exact {
			return hits[i].exact
		}
		return hits[i].score > hits[j].score
	})
	matched := make([]string, len(hits))
	for index, item := range hits {
		matched[index] = item.zone
	}
	return matched
}

func timezoneQueryTokens(query string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.TrimSpace(query)), func(char rune) bool {
		return char == ' ' || char == '/' || char == '_' || char == '-' || char == ','
	})
}

func scoreTimezone(zone string, tokens []string) (int, bool) {
	if len(tokens) == 0 {
		return 0, false
	}
	lower := strings.ToLower(zone)
	segments := strings.FieldsFunc(lower, func(char rune) bool {
		return char == '/' || char == '_' || char == '-'
	})
	compact := strings.NewReplacer("/", "", "_", "", "-", "").Replace(lower)
	total := 0
	for _, token := range tokens {
		score, ok := scoreTimezoneToken(lower, compact, segments, token)
		if !ok {
			return 0, false
		}
		total += score
	}
	if shorter := 40 - len(zone); shorter > 0 {
		total += shorter
	}
	return total, true
}

func scoreTimezoneToken(lower, compact string, segments []string, token string) (int, bool) {
	if token == "" {
		return 0, false
	}
	if token == lower {
		return 1000, true
	}
	for _, segment := range segments {
		if segment == token {
			return 800, true
		}
	}
	for _, segment := range segments {
		if strings.HasPrefix(segment, token) {
			return 600, true
		}
	}
	if strings.Contains(lower, token) || strings.Contains(compact, token) {
		return 400, true
	}
	if len(token) >= 2 && subsequence(compact, token) {
		return 200, true
	}
	return 0, false
}

func subsequence(text, token string) bool {
	if token == "" || len(token) > len(text) {
		return false
	}
	from := 0
	for index := 0; index < len(token); index++ {
		next := strings.IndexByte(text[from:], token[index])
		if next < 0 {
			return false
		}
		from += next + 1
	}
	return true
}
