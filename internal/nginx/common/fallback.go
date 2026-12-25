package common

import _ "embed"

// FallbackConfig is shared by system and container Nginx installations.
//
//go:embed default.conf
var FallbackConfig string
