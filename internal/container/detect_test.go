package container

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnsureAbsent(t *testing.T) {
	tests := []struct {
		name       string
		docker     bool
		podman     bool
		wantError  bool
		wantDetail string
	}{
		{name: "none installed"},
		{name: "docker installed", docker: true, wantError: true, wantDetail: "Docker"},
		{name: "podman installed", podman: true, wantError: true, wantDetail: "Podman"},
		{name: "both installed", docker: true, podman: true, wantError: true, wantDetail: "Docker、Podman"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ensureAbsent(func(name string) bool {
				switch name {
				case "docker":
					return tt.docker
				case "podman":
					return tt.podman
				default:
					return false
				}
			}, func(string, ...string) (string, error) { return "Docker version test", nil })
			if (err != nil) != tt.wantError {
				t.Fatalf("error = %v, wantError %v", err, tt.wantError)
			}
			if err != nil && !strings.Contains(err.Error(), tt.wantDetail) {
				t.Fatalf("error = %q, want detail %q", err, tt.wantDetail)
			}
		})
	}
}

func TestProbeScenarios(t *testing.T) {
	tests := []struct {
		name       string
		docker     bool
		podman     bool
		version    string
		versionErr error
		wantNames  []string
		wantDetail string
	}{
		{name: "none installed"},
		{name: "podman only", podman: true, wantNames: []string{"podman"}},
		{name: "docker engine", docker: true, version: "Docker version 29", wantNames: []string{"docker"}},
		{name: "podman compatibility", docker: true, version: "podman version 5", wantNames: []string{"podman"}},
		{name: "CLI abnormal", docker: true, version: "Docker version 29", versionErr: errors.New("CLI failed"), wantNames: []string{"docker"}, wantDetail: "CLI 异常"},
		{name: "both", docker: true, podman: true, version: "Docker version 29", wantNames: []string{"docker", "podman"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := probe(func(name string) bool {
				return name == "docker" && tt.docker || name == "podman" && tt.podman
			}, func(_ string, args ...string) (string, error) {
				if args[0] != "--version" {
					t.Fatalf("unexpected command: %v", args)
				}
				return tt.version, tt.versionErr
			}, nil)
			if len(got) != len(tt.wantNames) {
				t.Fatalf("runtimes = %v, want names %v", got, tt.wantNames)
			}
			for i, name := range tt.wantNames {
				if got[i].Name != name {
					t.Fatalf("runtime[%d] = %v, want %s", i, got[i], name)
				}
			}
			if tt.wantDetail != "" && !strings.Contains(got[0].Display, tt.wantDetail) {
				t.Fatalf("display = %q, want %q", got[0].Display, tt.wantDetail)
			}
		})
	}
}

func TestProbeReportsDockerCommandBeforeRunningIt(t *testing.T) {
	currentStep := ""
	got := probe(func(name string) bool {
		return name == "docker"
	}, func(_ string, args ...string) (string, error) {
		switch args[0] {
		case "--version":
			if currentStep != "Docker 版本（docker --version）" {
				t.Fatalf("version command started with step %q", currentStep)
			}
			return "Docker version 29", nil
		default:
			t.Fatalf("unexpected Docker arguments: %v", args)
			return "", nil
		}
	}, func(label string, detect func()) {
		currentStep = label
		detect()
		currentStep = ""
	})
	if len(got) != 1 || got[0].Name != "docker" || got[0].Display != "Docker" {
		t.Fatalf("unexpected installed runtime: %v", got)
	}
}

func TestDockerInfoOnlyOncePerManagementVisit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	calls := filepath.Join(dir, "calls")
	t.Setenv("CALLS", calls)
	script := `#!/bin/sh
case "$1" in
 --version) echo "${VERSION:-Docker version 29}" ;;
 info) echo info >> "$CALLS"
       echo "Cannot connect to daemon" >&2
       exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	check := func(got []Runtime, want string) {
		t.Helper()
		if RuntimeSummary(got) != want {
			t.Fatalf("got %v, want %s", got, want)
		}
	}
	check(DetectAllWithProgress(nil), "Docker")
	detect := newManagementDetector()
	const failure = "Docker（服务异常：Cannot connect to daemon）"
	check(detect(), failure)
	check(detect(), failure)
	check(DetectAllWithProgress(nil), "Docker")
	check(newManagementDetector()(), failure)
	t.Setenv("VERSION", "podman version 5")
	check(detect(), "Podman")
	t.Setenv("VERSION", "Docker version 29")
	check(detect(), failure)
	if data, err := os.ReadFile(calls); err != nil || string(data) != "info\ninfo\ninfo\n" {
		t.Fatalf("unexpected docker info calls %q: %v", data, err)
	}
}

func TestDockerServiceTimeout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nexec /bin/sleep 3\n"), 0755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if got := dockerServiceDisplay(50 * time.Millisecond); got != "Docker（服务检测超时）" || time.Since(start) > time.Second {
		t.Fatalf("got %s after %v", got, time.Since(start))
	}
}
