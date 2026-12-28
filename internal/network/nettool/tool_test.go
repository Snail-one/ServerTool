package nettool

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func restoreDependencies(t *testing.T) {
	t.Helper()
	previousExists, previousOutput, previousPackageRun, previousCaptureRun := commandExists, programOutput, packageRun, captureRun
	previousRoot, previousInterfaces, previousCapturesDir := isRoot, interfaces, capturesDir
	t.Cleanup(func() {
		commandExists, programOutput, packageRun, captureRun = previousExists, previousOutput, previousPackageRun, previousCaptureRun
		isRoot, interfaces, capturesDir = previousRoot, previousInterfaces, previousCapturesDir
	})
}

var testTool = Tool{
	Label:          "demo",
	Binary:         "demo",
	Description:    "测试抓包",
	PermissionHint: "抓包需要 root",
	DefaultPackage: "demo-pkg",
	VersionArgs:    []string{"--version"},
	FilterHint:     "例如 tcp port 80",
	OutputExt:      ".pcap",
	AllowAny:       true,
	BuildCaptureArgs: func(options CaptureOptions) ([]string, error) {
		args := []string{"-i", options.Interface}
		if options.Count > 0 {
			args = append(args, "-c", strconv.Itoa(options.Count))
		}
		if options.Output != "" {
			args = append(args, "-w", options.Output)
		}
		if options.Filter != "" {
			args = append(args, strings.Fields(options.Filter)...)
		}
		return args, nil
	},
}

func newUIWithInput(t *testing.T, input string) *ui.UI {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	previousStdin := os.Stdin
	os.Stdin = reader
	view := ui.New()
	os.Stdin = previousStdin
	t.Cleanup(func() { _ = reader.Close() })
	return view
}

func TestRunInstallsToolAndRefreshesState(t *testing.T) {
	restoreDependencies(t)
	installed := false
	commandExists = func(name string) bool {
		return name == "apt-get" || installed && name == "demo"
	}
	programOutput = func(string, ...string) (string, error) {
		return "demo version 1.2.3\n", nil
	}
	isRoot = func() bool { return true }
	var calls [][]string
	packageRun = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "install" {
			installed = true
		}
		return nil
	}
	view := newUIWithInput(t, "1\ny\n\nq\n")
	if err := Run(view, testTool); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	want := [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "demo-pkg"}}
	if !reflect.DeepEqual(calls, want) || !installed {
		t.Fatalf("calls = %v, installed=%v", calls, installed)
	}
}

func TestRunCapturesWithOptions(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "apt-get" || name == "demo" }
	programOutput = func(string, ...string) (string, error) { return "demo version 1.0\n", nil }
	isRoot = func() bool { return true }
	interfaces = func() ([]networkInterface, error) {
		return []networkInterface{
			{Name: "eth0", IPs: []string{"192.168.1.10/24"}},
			{Name: "lo", IPs: []string{"127.0.0.1/8", "::1/128"}},
		}, nil
	}
	capturesDir = t.TempDir()
	var capturedName string
	var capturedArgs []string
	captureRun = func(name string, args ...string) error {
		capturedName = name
		capturedArgs = append([]string{}, args...)
		return nil
	}
	view := newUIWithInput(t, "1\n\ntcp port 80\n3\ncapture1\ny\n\nq\n")
	if err := Run(view, testTool); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	outputPath := filepath.Join(capturesDir, "capture1.pcap")
	wantArgs := []string{"-i", "any", "-c", "3", "-w", outputPath, "tcp", "port", "80"}
	if capturedName != "demo" || !reflect.DeepEqual(capturedArgs, wantArgs) {
		t.Fatalf("capture = %q %v, want demo %v", capturedName, capturedArgs, wantArgs)
	}
}

func TestCaptureRequiresRoot(t *testing.T) {
	restoreDependencies(t)
	isRoot = func() bool { return false }
	captureRun = func(string, ...string) error {
		t.Fatal("non-root capture should not execute command")
		return nil
	}
	err := capture(newUIWithInput(t, ""), testTool)
	if err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("capture() error = %v", err)
	}
}

func TestCaptureRejectsExistingOutputFile(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "apt-get" || name == "demo" }
	programOutput = func(string, ...string) (string, error) { return "demo version 1.0\n", nil }
	isRoot = func() bool { return true }
	interfaces = func() ([]networkInterface, error) {
		return []networkInterface{{Name: "eth0", IPs: []string{"192.168.1.10/24"}}}, nil
	}
	capturesDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(capturesDir, "existing.pcap"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	captureRun = func(string, ...string) error {
		t.Fatal("existing output should not be overwritten")
		return nil
	}
	// Provide invalid path/name retries then succeed with empty output.
	view := newUIWithInput(t, "\n\n\n../escape\nexisting\n\nn\n")
	if err := capture(view, testTool); !errors.Is(err, ui.ErrCancelAction) {
		t.Fatalf("capture() error = %v", err)
	}
}

func TestCaptureInterfaceFieldsShowsAddresses(t *testing.T) {
	found := []networkInterface{
		{Name: "docker0", IPs: []string{"172.17.0.1/16"}},
		{Name: "eth0", IPs: []string{"192.168.1.10/24", "fe80::1/64"}},
		{Name: "veth1"},
	}
	options, fields := captureInterfaceFields(testTool, found)
	wantOptions := []string{"any", "docker0", "eth0", "veth1"}
	if !reflect.DeepEqual(options, wantOptions) {
		t.Fatalf("options = %v, want %v", options, wantOptions)
	}
	want := []ui.CardField{
		{Label: "any", Value: "全部接口"},
		{Label: "docker0", Value: "172.17.0.1/16"},
		{Label: "eth0", Value: "192.168.1.10/24、fe80::1/64"},
		{Label: "veth1", Value: "未分配 IP"},
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields = %+v, want %+v", fields, want)
	}
}
