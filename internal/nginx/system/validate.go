package system

import (
	"regexp"

	"snail_tool/internal/nginx/common"
)

var pathRE = regexp.MustCompile(`^/[a-zA-Z0-9_./@+-]+$`)

func domain(s string) bool                 { return common.Domain(s) }
func pathOK(s string) bool                 { return common.PathOK(s) }
func port(n int) bool                      { return common.Port(n) }
func normalize(raw string) (string, error) { return common.Normalize(raw) }
func split(s string) []string              { return common.Split(s) }
func expiry(path string) string            { return common.Expiry(path) }
