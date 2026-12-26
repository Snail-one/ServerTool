package nodejs

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const distURL = "https://nodejs.org/dist/"

type release struct {
	Version string
	Files   []string
	LTS     any // The index uses false or the LTS codename.
}

var fullVersion = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func compareVersion(a, b string) int {
	parts := func(v string) []int {
		var numbers []int
		for _, part := range strings.Split(v[1:], ".") {
			n, _ := strconv.Atoi(part)
			numbers = append(numbers, n)
		}
		return numbers
	}
	return slices.Compare(parts(a), parts(b))
}

func platform(arch string) (string, error) {
	switch arch {
	case "amd64":
		return "linux-x64", nil
	case "arm64":
		return "linux-arm64", nil
	}
	return "", fmt.Errorf("不支持的架构 %s", arch)
}

func chooseRelease(items []release, target, query string) (string, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	best := ""
	for _, r := range items {
		if !fullVersion.MatchString(r.Version) || !slices.Contains(r.Files, target) {
			continue
		}
		switch query {
		case "latest":
		case "lts":
			if name, _ := r.LTS.(string); name == "" {
				continue
			}
		default:
			prefix := "v" + strings.TrimPrefix(query, "v")
			if !strings.HasPrefix(r.Version+".", prefix+".") {
				continue
			}
		}
		if best == "" || compareVersion(r.Version, best) > 0 {
			best = r.Version
		}
	}
	if best == "" {
		return "", fmt.Errorf("未找到匹配 %q 的 %s 正式版本", query, target)
	}
	return best, nil
}

func get(url string, timeout time.Duration) (*http.Response, error) {
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s 返回 HTTP %d", url, resp.StatusCode)
	}
	return resp, nil
}

func resolve(base, target, query string) (string, error) {
	resp, err := get(base+"index.json", 30*time.Second)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var items []release
	if err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&items); err != nil {
		return "", err
	}
	return chooseRelease(items, target, query)
}
