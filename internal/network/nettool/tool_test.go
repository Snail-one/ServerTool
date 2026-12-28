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
			{Name: "eth0", IPv4: []string{"192.168.1.10/24"}},
			{Name: "lo", IPv4: []string{"127.0.0.1/8"}, IPv6: []string{"::1/128"}},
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
		return []networkInterface{{Name: "eth0", IPv4: []string{"192.168.1.10/24"}}}, nil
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

func TestCaptureInterfaceOptionsShowAddressesAndOrderDockerLater(t *testing.T) {
	found := []networkInterface{
		{Name: "veth1"},
		{Name: "lo", IPv4: []string{"127.0.0.1/8"}, IPv6: []string{"::1/128"}},
		{Name: "docker0", IPv4: []string{"172.17.0.1/16"}},
		{Name: "br-49fea33458ca", IPv4: []string{"172.18.0.1/16"}, IPv6: []string{"fe80::1/64"}},
		{Name: "ens33", IPv4: []string{"192.168.213.129/24"}, IPv6: []string{"fe80::2/64"}},
	}
	options := captureInterfaceOptions(testTool, found)
	want := []interfaceOption{
		{Name: "any", Any: true},
		{Name: "ens33", IPv4: []string{"192.168.213.129/24"}, IPv6: []string{"fe80::2/64"}},
		{Name: "lo", IPv4: []string{"127.0.0.1/8"}, IPv6: []string{"::1/128"}},
		{Name: "br-49fea33458ca", IPv4: []string{"172.18.0.1/16"}, IPv6: []string{"fe80::1/64"}},
		{Name: "docker0", IPv4: []string{"172.17.0.1/16"}},
		{Name: "veth1"},
	}
	if !reflect.DeepEqual(options, want) {
		t.Fatalf("options = %+v, want %+v", options, want)
	}
	withoutAny := testTool
	withoutAny.AllowAny = false
	options = captureInterfaceOptions(withoutAny, found)
	if len(options) != 5 || options[0].Name != "ens33" {
		t.Fatalf("options without any = %+v", options)
	}
}

func testInterfaceOptions() []interfaceOption {
	return []interfaceOption{
		{Name: "any", Any: true},
		{Name: "ens33", IPv4: []string{"192.168.213.129/24"}, IPv6: []string{"fe80::2/64"}},
		{Name: "lo", IPv4: []string{"127.0.0.1/8"}, IPv6: []string{"::1/128"}},
		{Name: "br-49fea33458ca", IPv4: []string{"172.18.0.1/16"}, IPv6: []string{"fe80::1/64"}},
		{Name: "docker0", IPv4: []string{"172.17.0.1/16"}},
		{Name: "veth99a83db", IPv6: []string{"fe80::3/64"}},
		{Name: "veth99a83dc"},
	}
}

func TestAskInterfacePaginatesAndShowsAddresses(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var (
		selected string
		err      error
	)
	output := captureStdout(t, func() {
		selected, err = askInterface(newUIWithInput(t, "n\n2\n"), testTool, testInterfaceOptions())
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected != "veth99a83dc" {
		t.Fatalf("selected = %q", selected)
	}
	for _, want := range []string{
		"可用接口（第 1/2 页，共 7 个）",
		"全部网络接口（默认）",
		"IPv4：192.168.213.129/24",
		"IPv6：fe80::2/64",
		"IPv6：无",
		"快捷操作",
		"下一页",
		"可用接口（第 2/2 页，共 7 个）",
		"上一页",
		"IPv4：无",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in output:\n%s", want, output)
		}
	}
}

func TestAskInterfaceAcceptsNameOutsideCurrentPage(t *testing.T) {
	selected, err := askInterface(newUIWithInput(t, "veth99a83db\n"), testTool, testInterfaceOptions())
	if err != nil {
		t.Fatal(err)
	}
	if selected != "veth99a83db" {
		t.Fatalf("selected = %q", selected)
	}
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = previous }()
	run()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDrawSeparatesNumericAndShortcutActions(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	output := captureStdout(t, func() {
		draw(testTool, Status{
			Installed: true,
			Path:      "/usr/bin/demo",
			Version:   "demo 1.0",
			Manager:   "apt-get",
			Packages:  []string{"demo-pkg"},
		})
	})
	toolIndex := strings.Index(output, "工具操作")
	shortcutIndex := strings.Index(output, "快捷操作")
	if toolIndex < 0 || shortcutIndex < 0 || shortcutIndex < toolIndex {
		t.Fatalf("menu sections missing or misordered:\n%s", output)
	}
	toolSection := output[toolIndex:shortcutIndex]
	shortcutSection := output[shortcutIndex:]
	if !strings.Contains(toolSection, "开始抓包") || strings.Contains(toolSection, "重新检测") {
		t.Fatalf("numeric actions should only contain 开始抓包:\n%s", output)
	}
	if strings.Contains(toolSection, "刷新状态") || !strings.Contains(shortcutSection, "刷新状态") {
		t.Fatalf("refresh shortcut should be in 快捷操作:\n%s", output)
	}
}

func TestRunRefreshesStatusWithShortcut(t *testing.T) {
	restoreDependencies(t)
	commandExists = func(name string) bool { return name == "demo" || name == "apt-get" }
	versionCalls := 0
	programOutput = func(name string, args ...string) (string, error) {
		if name == "demo" && reflect.DeepEqual(args, []string{"--version"}) {
			versionCalls++
			return "demo version 1.2.3\n", nil
		}
		return "", nil
	}
	view := newUIWithInput(t, "r\nq\n")
	if err := Run(view, testTool); !errors.Is(err, ui.ErrReturnToMenu) {
		t.Fatalf("Run() error = %v", err)
	}
	if versionCalls != 2 {
		t.Fatalf("version calls = %d, want 2", versionCalls)
	}
}
