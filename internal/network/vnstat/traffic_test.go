package vnstat

import (
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestParseTrafficOutput(t *testing.T) {
	output := `                      rx      /      tx      /     total    /   estimated
 br-49fea33458ca:
       2026-12         168 B  /       800 B  /       968 B  /     --
     yesterday           0 B  /         0 B  /         0 B
         today          84 B  /       580 B  /       664 B  /       1 KiB

 ens33:
       2026-12     73.33 MiB  /    2.09 MiB  /   75.43 MiB  /  229.13 MiB
     yesterday    956.82 KiB  /   57.71 KiB  /    0.99 MiB
         today    227.61 KiB  /  222.70 KiB  /  450.31 KiB  /    1.32 MiB

 veth4d51d3c [disabled]:
       2026-12           0 B  /       210 B  /       210 B  /     --
     2026-12-26          0 B  /       210 B  /       210 B  /     --
`
	got, err := parseTrafficOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("interfaces = %+v", got)
	}
	if got[0].Name != "br-49fea33458ca" || got[0].Disabled || len(got[0].Rows) != 3 {
		t.Fatalf("interface 0 = %+v", got[0])
	}
	if got[0].Rows[0] != (trafficRow{Period: "2026-12", RX: "168 B", TX: "800 B", Total: "968 B", Estimate: "--"}) {
		t.Fatalf("row 0 = %+v", got[0].Rows[0])
	}
	if got[0].Rows[1].Estimate != "" || got[0].Rows[2].Period != "today" {
		t.Fatalf("rows = %+v", got[0].Rows)
	}
	if got[1].Name != "ens33" || got[1].Rows[1].RX != "956.82 KiB" || got[1].Rows[1].Total != "0.99 MiB" {
		t.Fatalf("interface 1 = %+v", got[1])
	}
	if got[2].Name != "veth4d51d3c" || !got[2].Disabled || got[2].Rows[1].Period != "2026-12-26" {
		t.Fatalf("interface 2 = %+v", got[2])
	}
}

func TestParseTrafficOutputWithoutEstimateColumn(t *testing.T) {
	output := `                 rx      /      tx      /     total
 ens33:
       2026-12     73.33 MiB  /    2.09 MiB  /   75.43 MiB
`
	got, err := parseTrafficOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Rows) != 1 || got[0].Rows[0].Estimate != "" {
		t.Fatalf("parsed = %+v", got)
	}
}

func TestParseTrafficOutputRejectsUnexpectedLines(t *testing.T) {
	outputs := []string{
		"unexpected output\n",
		" ens33:\n    2026-12  broken line\n",
		" :\n",
	}
	for _, output := range outputs {
		if _, err := parseTrafficOutput(output); err == nil {
			t.Fatalf("parseTrafficOutput(%q) should fail", output)
		}
	}
}

func TestFormatTraffic(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	interfaces := []trafficInterface{
		{
			Name: "ens33",
			Rows: []trafficRow{
				{Period: "2026-12", RX: "1.00 KiB", TX: "2.00 KiB", Total: "3.00 KiB", Estimate: "4.00 KiB"},
				{Period: "yesterday", RX: "5.00 KiB", TX: "6.00 KiB", Total: "7.00 KiB", Estimate: "8.00 KiB"},
				{Period: "today", RX: "9.00 KiB", TX: "0.00 KiB", Total: "1.00 KiB", Estimate: "2.00 KiB"},
			},
		},
		{
			Name:     "veth4d51d3c",
			Disabled: true,
			Rows: []trafficRow{
				{Period: "2026-12-26", RX: "0 B", TX: "210 B", Total: "210 B", Estimate: "--"},
			},
		},
	}
	got := formatTraffic(interfaces)
	want := `  ens33
    周期         接收      发送      合计      预计
    2026-12  1.00 KiB  2.00 KiB  3.00 KiB  4.00 KiB
    昨日     5.00 KiB  6.00 KiB  7.00 KiB  8.00 KiB
    今日     9.00 KiB  0.00 KiB  1.00 KiB  2.00 KiB

  veth4d51d3c（已停用）
    周期        接收   发送   合计  预计
    2026-12-26   0 B  210 B  210 B    --
`
	if got != want {
		t.Fatalf("formatTraffic() =\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "yesterday") || strings.Contains(got, "today") {
		t.Fatalf("period labels should be translated:\n%s", got)
	}
}

func TestFormatTrafficHandlesEmptyEstimateAndNoRows(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	interfaces := []trafficInterface{
		{
			Name: "ens33",
			Rows: []trafficRow{
				{Period: "yesterday", RX: "0 B", TX: "0 B", Total: "0 B"},
				{Period: "today", RX: "84 B", TX: "580 B", Total: "664 B", Estimate: "1 KiB"},
			},
		},
		{Name: "br-49fea33458ca"},
	}
	got := formatTraffic(interfaces)
	if !strings.Contains(got, "    昨日   0 B    0 B    0 B\n") {
		t.Fatalf("missing estimate row should be trimmed:\n%s", got)
	}
	if !strings.Contains(got, "  br-49fea33458ca\n    暂无流量数据\n") {
		t.Fatalf("empty interface should show placeholder:\n%s", got)
	}
	if got := formatTraffic(nil); got != "  暂无流量数据\n" {
		t.Fatalf("formatTraffic(nil) = %q", got)
	}
}

func TestFormatTrafficAlignedWithDisplayWidth(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	got := formatTraffic([]trafficInterface{{
		Name: "ens33",
		Rows: []trafficRow{
			{Period: "2026-12", RX: "168 B", TX: "800 B", Total: "968 B", Estimate: "--"},
			{Period: "today", RX: "227.61 KiB", TX: "222.70 KiB", Total: "450.31 KiB", Estimate: "1.32 MiB"},
		},
	}})
	lines := strings.Split(got, "\n")
	if len(lines) < 4 {
		t.Fatalf("unexpected output:\n%s", got)
	}
	headerWidth := ui.DisplayWidth(lines[1])
	for _, line := range lines[1:4] {
		if ui.DisplayWidth(line) != headerWidth {
			t.Fatalf("column widths are not aligned:\n%s", got)
		}
	}
}

func TestReadTrafficQueriesEachInterface(t *testing.T) {
	restoreDependencies(t)
	programOutput = func(name string, args ...string) (string, error) {
		if name != "vnstat" {
			t.Fatalf("unexpected command: %s %v", name, args)
		}
		switch {
		case len(args) == 2 && args[0] == "--dbiflist" && args[1] == "1":
			return "br0\neth0\n", nil
		case len(args) == 7 && args[6] == "br0":
			return "                      rx      /      tx      /     total    /   estimated\n br0:\n       2026-12         168 B  /       800 B  /       968 B  /     --\n", nil
		case len(args) == 7 && args[6] == "eth0":
			return "                      rx      /      tx      /     total    /   estimated\n eth0:\n       2026-12     73.33 MiB  /    2.09 MiB  /   75.43 MiB  /  229.13 MiB\n", nil
		default:
			t.Fatalf("unexpected vnstat arguments: %v", args)
			return "", nil
		}
	}
	interfaces, raw, err := readTraffic()
	if err != nil {
		t.Fatal(err)
	}
	if raw != "" || len(interfaces) != 2 || interfaces[0].Name != "br0" || interfaces[1].Name != "eth0" {
		t.Fatalf("readTraffic() = %+v, raw = %q", interfaces, raw)
	}
}

func TestReadTrafficFallsBackToRawOutput(t *testing.T) {
	restoreDependencies(t)
	const output = " eth0:\n    2026-12  unexpected format\n"
	programOutput = func(name string, args ...string) (string, error) {
		if len(args) == 2 && args[0] == "--dbiflist" {
			return "eth0\n", nil
		}
		return output, nil
	}
	interfaces, raw, err := readTraffic()
	if err != nil {
		t.Fatal(err)
	}
	if len(interfaces) != 0 || raw != output {
		t.Fatalf("readTraffic() = %+v, raw = %q", interfaces, raw)
	}
}

func TestReadTrafficWithoutInterfaces(t *testing.T) {
	restoreDependencies(t)
	programOutput = func(string, ...string) (string, error) { return "", nil }
	interfaces, raw, err := readTraffic()
	if err != nil || len(interfaces) != 0 || raw != "" {
		t.Fatalf("readTraffic() = %+v, raw = %q, err = %v", interfaces, raw, err)
	}
}
