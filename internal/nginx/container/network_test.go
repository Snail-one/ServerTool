package container

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestNetworkModeLabelsAndMappingDisplay(t *testing.T) {
	n, err := parseNetwork(`nginx_default {"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"60000"},{"HostIp":"::","HostPort":"60000"}],"443/tcp":[{"HostIp":"0.0.0.0","HostPort":"60001"},{"HostIp":"::","HostPort":"60001"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := n.modeLabel(); got != "端口映射" {
		t.Fatalf("modeLabel() = %q", got)
	}
	if got := n.modeDisplay(); got != "端口映射（nginx_default）" {
		t.Fatalf("modeDisplay() = %q", got)
	}
	wantItems := []string{"60000 → 80", "60001 → 443"}
	if got := n.mappingItems(); !reflect.DeepEqual(got, wantItems) {
		t.Fatalf("mappingItems() = %q, want %q", got, wantItems)
	}
	if got, want := n.describe(), "端口映射（nginx_default） 60000 → 80、60001 → 443"; got != want {
		t.Fatalf("describe() = %q, want %q", got, want)
	}
	if got := n.listenAddresses(); got != "所有接口" {
		t.Fatalf("listenAddresses() = %q, want 所有接口", got)
	}

	host, err := parseNetwork("host null")
	if err != nil {
		t.Fatal(err)
	}
	if host.modeLabel() != "Host 网络" || host.modeDisplay() != "Host 网络" || host.describe() != "Host 网络（直接监听宿主机）" || len(host.mappingItems()) != 0 {
		t.Fatalf("unexpected host display: mode=%q display=%q describe=%q items=%q", host.modeLabel(), host.modeDisplay(), host.describe(), host.mappingItems())
	}

	scoped, err := parseNetwork(`bridge {"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := scoped.mappingItems(); !reflect.DeepEqual(got, []string{"127.0.0.1:8080 → 80"}) {
		t.Fatalf("scoped mappingItems() = %q", got)
	}
	if got := scoped.listenAddresses(); got != "127.0.0.1" {
		t.Fatalf("scoped listenAddresses() = %q", got)
	}
}

func TestContainerPortMappingItemsUseHostToContainerDirection(t *testing.T) {
	items, scope := containerPortMappingItems("80/tcp -> 127.0.0.1:8080\n443/tcp -> 0.0.0.0:8443\n")
	want := []string{
		"宿主机 127.0.0.1:8080 → 容器 80/tcp",
		"宿主机 8443 → 容器 443/tcp",
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("port mapping items = %q, want %q", items, want)
	}
	if scope != "所有接口及 127.0.0.1" {
		t.Fatalf("port mapping scope = %q", scope)
	}
}

func TestPrintNetworkOverview(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	output := captureContainerTestOutput(t, func() {
		printNetworkOverview(networkInfo{
			mode: "nginx_default",
			bindings: []binding{
				{ip: "0.0.0.0", host: 60000, inner: 80},
				{ip: "::", host: 60000, inner: 80},
				{ip: "0.0.0.0", host: 60001, inner: 443},
			},
		})
		printNetworkOverview(networkInfo{mode: "host"})
	})
	for _, want := range []string{
		"当前模式：端口映射",
		"网络：nginx_default",
		"端口映射：2 项",
		"├─ 60000 → 80",
		"└─ 60001 → 443",
		"监听地址：所有接口",
		"当前模式：Host 网络",
		"网络：host",
		"端口映射：不使用",
		"容器直接使用宿主机网络",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("network overview missing %q in:\n%s", want, output)
		}
	}
}

func captureContainerTestOutput(t *testing.T, run func()) string {
	t.Helper()
	output, err := os.CreateTemp(t.TempDir(), "container-output")
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	previous := os.Stdout
	os.Stdout = output
	run()
	os.Stdout = previous
	data, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
