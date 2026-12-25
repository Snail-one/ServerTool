package common

import (
	"strings"

	"snail_tool/internal/nginx/config"
)

// Listen describes one listen directive.
type Listen struct {
	Addr          string
	Port          int
	SSL           bool
	UDP           bool
	DefaultServer bool
	Flags         []string
	Directive     *config.Directive
}

// Header describes a proxy_set_header directive.
type Header struct {
	Name      string
	Value     string
	Directive *config.Directive
}

// Route describes an additional proxy location.
type Route struct {
	Path      string
	Target    string
	Dynamic   bool
	Directive *config.Directive
}

// OverrideSettings records explicitly set override values and their raw text.
type OverrideSettings struct {
	SizeText    string
	SizeSet     bool
	TimeoutText string
	TimeoutSet  bool
	BufferText  string
	BufferSet   bool
}

// Location describes a location block.
type Location struct {
	Path        string
	Modifier    string
	Directive   *config.Directive
	ProxyPass   *config.Directive
	Target      string
	Dynamic     bool
	Overrides   OverrideSettings
	Headers     []Header
	Allow       []string
	Auth        string
	Rate        int
	Cache       int
	Return      *config.Directive
	ReturnValue string
	IsRedirect  bool
}

// ServerInfo describes one server block.
type ServerInfo struct {
	Directive *config.Directive
	Names     []string
	Listens   []Listen
	Locations []Location
	Cert      string
	Key       string
	Redirect  bool
	Includes  []string
	Overrides OverrideSettings
	ProxyPass *config.Directive
	Target    string
	Dynamic   bool
	Headers   []Header
	Allow     []string
	Auth      string
	Rate      int
	Cache     int
	Socket    bool
	Host      bool
}

// Site is the runtime model extracted from a native nginx configuration.
// Nothing in this model is persisted; it is always rebuilt from the file.
type Site struct {
	Path           string
	Group          string
	Enabled        bool
	Name           string
	Kind           string // proxy, static, spa, index, tcp, udp, unknown
	Port           int
	TLSPort        int
	Target         string
	Dynamic        bool
	Cert           string
	Key            string
	Redirect       bool
	Socket         bool
	Host           bool
	SizeMB         int
	Timeout        int
	Buffer         bool
	Rate           int
	Cache          int
	SizeText       string
	TimeoutText    string
	BufferText     string
	Source         string
	SourceDetail   string
	Overrides      OverrideSettings
	Includes       []string
	CustomIncludes []string
	Servers        []ServerInfo
	MainServer     *ServerInfo
	MainLocation   *Location
	Routes         []Route
	Headers        []Header
	Allow          []string
	Auth           string
	UpstreamRef    string
	Upstreams      map[string][]string
	Config         *config.Config
	Err            error
}

// ConfigSource constants used by the UI.
const (
	SourceShared      = "公共配置"
	SourcePartial     = "部分独立"
	SourceIndependent = "独立配置"
	SourceCustom      = "自定义配置"
	SourceUnknown     = "待核对"
)

func (s *Site) Stream() bool { return s.Group == "stream" || s.Kind == "tcp" || s.Kind == "udp" }

// IsProxy reports whether the site proxies to a backend.
func (s *Site) IsProxy() bool { return s.Kind == "proxy" || s.Stream() }

// IsDynamic reports whether the primary proxy_pass uses a variable or upstream
// expression that should not be replaced automatically.
func (s *Site) IsDynamic() bool { return s.Dynamic || strings.Contains(s.Target, "$") }

// ShortTarget formats a normalized loopback target back to its port shorthand
// for display and form prefill.
func ShortTarget(raw string) string {
	if strings.HasPrefix(raw, "http://127.0.0.1:") {
		rest := strings.TrimPrefix(raw, "http://127.0.0.1:")
		if rest != "" && strings.Trim(rest, "0123456789") == "" {
			return rest
		}
	}
	return raw
}

// PrimaryServer returns the main server block.
func (s *Site) PrimaryServer() *config.Directive {
	if s.MainServer != nil {
		return s.MainServer.Directive
	}
	if s.Config != nil {
		if servers := s.Config.Servers(); len(servers) > 0 {
			return servers[0]
		}
	}
	return nil
}

// PrimaryLocation returns the main location block, if any.
func (s *Site) PrimaryLocation() *config.Directive {
	if s.MainLocation != nil {
		return s.MainLocation.Directive
	}
	return nil
}
