package swap

import "testing"

func TestParseSwapSize(t *testing.T) {
	for _, tt := range []struct {
		input string
		bytes int64
	}{
		{"4096", 4096 * mib},
		{"4g", 4096 * mib},
		{"8G", 8192 * mib},
		{"16G", 16384 * mib},
		{"0G", 0},
		{"-2G", 0},
		{"1.5G", 0},
		{"4GG", 0},
		{"8796093022208", 0},
		{"8589934592G", 0},
	} {
		got, ok := parseSwapSize(tt.input)
		if got != tt.bytes || ok != (tt.bytes != 0) {
			t.Errorf("parseSwapSize(%q) = %d, %t, want %d, %t", tt.input, got, ok, tt.bytes, tt.bytes != 0)
		}
	}
}
