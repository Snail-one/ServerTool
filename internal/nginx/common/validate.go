package common

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	domainRE = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)*[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	pathRE   = regexp.MustCompile(`^/[a-zA-Z0-9_./@+-]+$`)
)

func Domain(s string) bool { return len(s) <= 200 && domainRE.MatchString(s) }

func PathOK(s string) bool {
	return pathRE.MatchString(s) && filepath.Clean(s) == s && s != "/"
}

func Port(n int) bool { return n > 0 && n <= 65535 }

func Normalize(raw string) (string, error) {
	if n, e := strconv.Atoi(raw); e == nil {
		if !Port(n) {
			return "", fmt.Errorf("代理端口无效：%s", raw)
		}
		raw = fmt.Sprintf("127.0.0.1:%d", n)
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || raw != u.Scheme+"://"+u.Host || (!Domain(u.Hostname()) && net.ParseIP(u.Hostname()) == nil) || strings.HasSuffix(raw, ":") {
		return "", fmt.Errorf("代理目标无效，请使用主机和端口：%q", raw)
	}
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		if !Port(n) {
			return "", fmt.Errorf("端口无效：%s", p)
		}
	}
	return raw, nil
}

func Split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func certExpiry(path string) (time.Time, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return time.Time{}, e
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return time.Time{}, fmt.Errorf("PEM 无效")
	}
	cert, e := x509.ParseCertificate(p.Bytes)
	if e != nil {
		return time.Time{}, e
	}
	return cert.NotAfter, nil
}

func Expiry(path string) string {
	end, e := certExpiry(path)
	if e != nil {
		return e.Error()
	}
	return expiryLabel(end, time.Now())
}

func expiryLabel(end, now time.Time) string {
	left := end.Sub(now)
	date := end.Local().Format("2006-01-02 15:04")
	const day = 24 * time.Hour
	state := "正常"
	switch {
	case left <= 0:
		return "已过期  " + date
	case left <= 7*day:
		state = "紧急"
	case left <= 14*day:
		state = "需要关注"
	case left <= 30*day:
		state = "即将到期"
	}
	if left < day {
		return fmt.Sprintf("%s  %s  不足 1 天", state, date)
	}
	return fmt.Sprintf("%s  %s  剩余 %d 天", state, date, left/day)
}

func ValidateCertData(name string, certPEM, keyPEM []byte) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	return leaf.VerifyHostname(strings.Replace(name, "*.", "snail-check.", 1))
}
