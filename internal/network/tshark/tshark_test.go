package tshark

import (
	"reflect"
	"testing"

	"snail_tool/internal/network/nettool"
)

func TestBuildCaptureArgs(t *testing.T) {
	args, err := buildCaptureArgs(nettool.CaptureOptions{
		Interface: "eth0",
		Filter:    "tcp port 443",
		Count:     10,
		Output:    "/var/lib/snailtool/captures/test.pcapng",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-i", "eth0", "-c", "10", "-w", "/var/lib/snailtool/captures/test.pcapng", "-f", "tcp port 443"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
}

func TestToolPackageMappings(t *testing.T) {
	for _, manager := range []string{"apt-get", "apt", "apk"} {
		if got := tool.PackagesByManager[manager]; !reflect.DeepEqual(got, []string{"tshark"}) {
			t.Fatalf("%s packages = %v", manager, got)
		}
	}
	for _, manager := range []string{"dnf", "yum", "pacman", "zypper"} {
		if got := tool.PackagesByManager[manager]; !reflect.DeepEqual(got, []string{"wireshark-cli"}) {
			t.Fatalf("%s packages = %v", manager, got)
		}
	}
	if tool.OutputExt != ".pcapng" || tool.AllowAny {
		t.Fatalf("unexpected tshark tool config: %+v", tool)
	}
}
