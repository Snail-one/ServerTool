package swap

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestParseActiveSwaps(t *testing.T) {
	const header = "Filename\t\tType\t\tSize\tUsed\tPriority\n"
	data := header + `/swap\040dir/swapfile` + "    file\t1048572\t262144\t-2\n" +
		"/dev/zram0    partition\t524284\t0\t100\n"
	got, err := parseActiveSwaps(data)
	want := []swapEntry{
		{path: "/swap dir/swapfile", kind: "file", totalKiB: 1048572, usedKiB: 262144, priority: -2},
		{path: "/dev/zram0", kind: "partition", totalKiB: 524284, priority: 100},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parseActiveSwaps = %+v, %v, want %+v", got, err, want)
	}
	empty, err := parseActiveSwaps(header)
	if err != nil || len(empty) != 0 {
		t.Fatalf("header-only parse = %+v, %v", empty, err)
	}
	if _, err := parseActiveSwaps(header + "/swapfile file 1024 2048 -2\n"); err == nil {
		t.Fatal("accepted a record with used capacity larger than total capacity")
	}
}

func TestPrintSwapInfoListsEachFileAndDevice(t *testing.T) {
	const data = "Filename Type Size Used Priority\n" +
		"/swapfile file 1048576 524288 -2\n" +
		"/dev/sda2 partition 2097152 0 -3\n" +
		"/dev/zram0 partition 1048576 524288 100\n"
	entries, err := parseActiveSwaps(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NO_COLOR", "1")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	stdout := os.Stdout
	defer func() { os.Stdout = stdout }()
	os.Stdout = writer
	printSwapInfo(entries)
	os.Stdout = stdout
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"已启用数量：3",
		"Swap 文件：1",
		"Swap 分区或块设备：2",
		"总容量：4.00 GiB",
		"使用率：25.0%",
		"/swapfile：Swap 文件 · 优先级 -2",
		"/dev/sda2：Swap 分区或块设备 · 优先级 -3",
		"/dev/zram0：Swap 分区或块设备 · 优先级 100",
	} {
		if !strings.Contains(string(output), want) {
			t.Errorf("output is missing %q:\n%s", want, output)
		}
	}
}
