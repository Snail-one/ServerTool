package container

import (
	"os"
	"snail_tool/internal/nginx/common"
	"strings"
	"testing"
)

func TestContainerRegenerate(t *testing.T) {
	for _, engine := range []string{"docker", "podman"} {
		t.Run(engine, func(t *testing.T) {
			target := fallbackFixture(t, engine)
			s := containerSite{Domain: "app.example.com", CertDomain: "example.com", Target: "8080", Independent: true}
			want, err := s.render()
			if err != nil {
				t.Fatal(err)
			}
			path := containerConfPath(s.Domain)
			before := strings.Replace(want, "proxy_read_timeout 300s;", "proxy_read_timeout 911s;", 1)
			if before == want {
				t.Fatal("missing timeout")
			}
			s.Independent = false
			other, err := s.render()
			if err != nil {
				t.Fatal(err)
			}
			shared := containerConfPath("other.example.com")
			if err = os.WriteFile(shared, []byte(other), 0644); err != nil {
				t.Fatal(err)
			}
			for _, script := range []string{"r\na\ny\n\nq\n", "1\n5\ny\n\nq\nq\n"} {
				if err = os.WriteFile(path, []byte(before), 0644); err != nil {
					t.Fatal(err)
				}
				captureContainerSitesOutput(t, target, script)
				for name, expected := range map[string]string{path: want, shared: other} {
					got, err := os.ReadFile(name)
					if err != nil || string(got) != expected {
						t.Fatalf("%s changed unexpectedly: %v", name, err)
					}
				}
				if _, err = os.Stat(sharedDir()); !os.IsNotExist(err) {
					t.Fatal("created shared files")
				}
			}
			if _, err := common.RegenerateProxy(other); err == nil {
				t.Fatal("shared accepted")
			}
		})
	}
}
