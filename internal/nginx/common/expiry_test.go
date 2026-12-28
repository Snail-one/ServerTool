package common

import (
	"strings"
	"testing"
	"time"
)

func TestExpiryThresholds(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		hours int
		want  string
	}{
		{-1, "已过期"}, {0, "已过期"}, {1, "不足 1 天"}, {7 * 24, "紧急"}, {14 * 24, "需要关注"}, {30 * 24, "即将到期"}, {30*24 + 1, "正常"},
	} {
		if got := ExpiryLabel(now.Add(time.Duration(tc.hours)*time.Hour), now); !strings.Contains(got, tc.want) {
			t.Fatal(got, tc.want)
		}
	}
}
