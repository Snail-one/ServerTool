package swap

import (
	"slices"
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
