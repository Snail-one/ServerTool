package tcpdump

import (
	"reflect"
	"testing"

	"snail_tool/internal/network/nettool"
)

func TestBuildCaptureArgs(t *testing.T) {
	args, err := buildCaptureArgs(nettool.CaptureOptions{
		Interface: "eth0",
		Filter:    `tcp port 80 and host "example.com"`,
		Count:     5,
		Output:    "/var/lib/snailtool/captures/test.pcap",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-i", "eth0", "-nn", "-c", "5", "-w", "/var/lib/snailtool/captures/test.pcap", "tcp", "port", "80", "and", "host", "example.com"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
}

func TestSplitFilterRejectsMalformedExpression(t *testing.T) {
	if _, err := splitFilter(`tcp port "80`); err == nil {
		t.Fatal("unclosed quote should fail")
	}
	if _, err := splitFilter(`tcp port \`); err == nil {
		t.Fatal("trailing escape should fail")
	}
}

func TestToolPackagesAndDefaults(t *testing.T) {
	if tool.DefaultPackage != "tcpdump" || !tool.AllowAny || tool.OutputExt != ".pcap" {
		t.Fatalf("unexpected tcpdump tool config: %+v", tool)
	}
}
