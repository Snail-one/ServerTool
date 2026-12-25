package ssl

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	dnsTokenRE  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	dnsSecretRE = regexp.MustCompile(`^[A-Za-z0-9_+/=.~:@-]+$`)
	dnsDigitsRE = regexp.MustCompile(`^[0-9]+$`)
	dnsZoneIDRE = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
)

// DNSField describes one credential field required by an acme.sh DNS plugin.
type DNSField struct {
	Env      string
	Label    string
	Hint     string
	Secret   bool
	Optional bool
	validate func(string) error
}

// Validate checks a value for this field according to its provider rules.
func (f DNSField) Validate(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		if f.Optional {
			return nil
		}
		return fmt.Errorf("%s 不能为空", f.Label)
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("%s 包含非法字符", f.Label)
	}
	if f.validate != nil {
		if err := f.validate(value); err != nil {
			return fmt.Errorf("%s %s", f.Label, err)
		}
	}
	return nil
}

func validatePattern(re *regexp.Regexp, message string) func(string) error {
	return func(value string) error {
		if !re.MatchString(value) {
			return fmt.Errorf("%s", message)
		}
		return nil
	}
}

// DNSWikiURL is the acme.sh DNS API documentation page. The per-provider
// documentation anchor is appended as #<script-name>.
const DNSWikiURL = "https://github.com/acmesh-official/acme.sh/wiki/dnsapi"

// DNSDocsURL returns the documentation URL for an acme.sh DNS plugin.
func DNSDocsURL(script string) string {
	script = strings.TrimSpace(script)
	if script == "" {
		return DNSWikiURL
	}
	return DNSWikiURL + "#" + script
}

// DNSProvider describes an acme.sh DNS API plugin and its credential fields.
type DNSProvider struct {
	Script   string
	Label    string
	Hint     string
	Docs     string
	DNSSleep int // optional extra --dnssleep seconds for slow DNS providers
	Fields   []DNSField
}

// Env builds the environment variables for acme.sh after validating values.
func (p DNSProvider) Env(values map[string]string) ([]string, error) {
	var env []string
	for _, field := range p.Fields {
		value := strings.TrimSpace(values[field.Env])
		if err := field.Validate(value); err != nil {
			return nil, err
		}
		if value != "" {
			env = append(env, field.Env+"="+value)
		}
	}
	return env, nil
}

var dnsProviders = []DNSProvider{
	{
		Script: "dns_cf",
		Label:  "Cloudflare",
		Hint:   "使用 API Token；建议具备 Zone:Read 和 DNS:Edit 权限",
		Fields: []DNSField{
			{Env: "CF_Zone_ID", Label: "Cloudflare Zone ID", Hint: "32 位十六进制字符", validate: validatePattern(dnsZoneIDRE, "应为 32 位十六进制字符")},
			{Env: "CF_Token", Label: "Cloudflare API Token", Hint: "DNS 编辑 API Token", Secret: true, validate: validatePattern(dnsTokenRE, "格式无效")},
		},
	},
	{
		Script:   "dns_namesilo",
		Label:    "NameSilo",
		Hint:     "需要 NameSilo API Key；DNS 生效较慢，将等待约 15 分钟",
		DNSSleep: 900,
		Fields: []DNSField{
			{Env: "Namesilo_Key", Label: "NameSilo API Key", Hint: "在 NameSilo API Manager 生成", Secret: true, validate: validatePattern(dnsSecretRE, "格式无效")},
		},
	},
	{
		Script: "dns_ali",
		Label:  "阿里云 DNS",
		Hint:   "使用阿里云 RAM AccessKey，需具备 DNS 管理权限",
		Fields: []DNSField{
			{Env: "Ali_Key", Label: "阿里云 AccessKey ID", validate: validatePattern(dnsTokenRE, "格式无效")},
			{Env: "Ali_Secret", Label: "阿里云 AccessKey Secret", Secret: true, validate: validatePattern(dnsSecretRE, "格式无效")},
		},
	},
	{
		Script: "dns_dp",
		Label:  "腾讯云 DNSPod",
		Hint:   "使用 DNSPod API Token 的 ID 与 Token",
		Fields: []DNSField{
			{Env: "DP_Id", Label: "DNSPod Token ID", validate: validatePattern(dnsDigitsRE, "应为数字")},
			{Env: "DP_Key", Label: "DNSPod Token", Secret: true, validate: validatePattern(dnsTokenRE, "格式无效")},
		},
	},
	{
		Script: "dns_aws",
		Label:  "AWS Route 53",
		Hint:   "使用具备 Route 53 权限的 IAM 密钥；在 EC2/ECS 上使用实例角色时可留空",
		Fields: []DNSField{
			{Env: "AWS_ACCESS_KEY_ID", Label: "AWS Access Key ID", Optional: true, validate: validatePattern(dnsTokenRE, "格式无效")},
			{Env: "AWS_SECRET_ACCESS_KEY", Label: "AWS Secret Access Key", Secret: true, Optional: true, validate: validatePattern(dnsSecretRE, "格式无效")},
			{Env: "AWS_SESSION_TOKEN", Label: "AWS Session Token", Hint: "可选", Secret: true, Optional: true, validate: validatePattern(dnsSecretRE, "格式无效")},
		},
	},
}

// DNSProviders returns the supported DNS providers in display order.
func DNSProviders() []DNSProvider {
	out := make([]DNSProvider, len(dnsProviders))
	copy(out, dnsProviders)
	for i := range out {
		if out[i].Docs == "" {
			out[i].Docs = DNSDocsURL(out[i].Script)
		}
	}
	return out
}

// ResolveDNSProvider finds a DNS provider by acme.sh script name.
func ResolveDNSProvider(script string) (DNSProvider, error) {
	script = strings.TrimSpace(script)
	if script == "" || script == "cloudflare" {
		script = "dns_cf"
	}
	for _, provider := range dnsProviders {
		if strings.EqualFold(provider.Script, script) || strings.EqualFold(provider.Label, script) {
			if provider.Docs == "" {
				provider.Docs = DNSDocsURL(provider.Script)
			}
			return provider, nil
		}
	}
	return DNSProvider{}, fmt.Errorf("不支持的 DNS 提供商：%s", script)
}
