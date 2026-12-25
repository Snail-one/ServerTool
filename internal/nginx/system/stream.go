package system

import (
	"path/filepath"
	"strings"

	platform "snail_tool/internal/system"
)

// streamModuleCheck is replaceable in tests.
var streamModuleCheck = nginxStreamModuleAvailable

func nginxStreamModuleAvailable() bool {
	version, _ := output("nginx", "-V")
	return streamModuleAvailableFrom(version, platform.FileExists)
}

func streamModuleAvailableFrom(version string, moduleExists func(string) bool) bool {
	modulesPath := ""
	for _, raw := range strings.Fields(version) {
		field := strings.Trim(raw, `"'`)
		switch {
		case field == "--with-stream":
			return true
		case strings.HasPrefix(field, "--modules-path="):
			modulesPath = strings.TrimPrefix(field, "--modules-path=")
		}
	}
	candidates := []string{
		"/usr/lib/nginx/modules/ngx_stream_module.so",
		"/usr/lib64/nginx/modules/ngx_stream_module.so",
		"/usr/share/nginx/modules/ngx_stream_module.so",
	}
	if modulesPath != "" {
		candidates = append([]string{filepath.Join(modulesPath, "ngx_stream_module.so")}, candidates...)
	}
	seen := map[string]bool{}
	for _, path := range candidates {
		if seen[path] {
			continue
		}
		seen[path] = true
		if moduleExists(path) {
			return true
		}
	}
	return false
}
